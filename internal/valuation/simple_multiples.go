package valuation

import (
	"math"
	"sort"
	"strings"

	"github.com/equilens/equilens/internal/fin"
)

// SimpleMultipleKind identifies the valuation multiple in the quick calculator.
type SimpleMultipleKind string

const (
	SimpleMultiplePE       SimpleMultipleKind = "pe"
	SimpleMultiplePB       SimpleMultipleKind = "pb"
	SimpleMultipleEVEBITDA SimpleMultipleKind = "ev_ebitda"
)

// SimpleMultiplePeerInput represents one peer or sector-average multiple entry.
type SimpleMultiplePeerInput struct {
	Label    string       `json:"label,omitempty"`
	Currency fin.Currency `json:"currency,omitempty"`
	Multiple float64      `json:"multiple"`
}

// SimpleMultiplesInputs supplies target per-share/statement metrics and peer
// multiples for a quick P/E, P/B, and EV/EBITDA comparison.
type SimpleMultiplesInputs struct {
	Currency           fin.Currency              `json:"currency"`
	Ticker             string                    `json:"ticker,omitempty"`
	CurrentPrice       *float64                  `json:"current_price,omitempty"`
	EPS                *float64                  `json:"eps,omitempty"`
	BVPS               *float64                  `json:"bvps,omitempty"`
	EBITDAPerShare     *float64                  `json:"ebitda_per_share,omitempty"`
	NetDebtPerShare    float64                   `json:"net_debt_per_share,omitempty"`
	PEPeers            []SimpleMultiplePeerInput `json:"pe_peers,omitempty"`
	PBPeers            []SimpleMultiplePeerInput `json:"pb_peers,omitempty"`
	EVEBITDAPeers      []SimpleMultiplePeerInput `json:"ev_ebitda_peers,omitempty"`
}

// SimpleMultipleRow is the comparison output for a single valuation multiple.
type SimpleMultipleRow struct {
	Type              SimpleMultipleKind `json:"type"`
	Label             string             `json:"label"`
	Status            string             `json:"status"` // "ok" or "not_applicable"
	Reason            string             `json:"reason,omitempty"`
	TargetMultiple    *float64           `json:"target_multiple,omitempty"`
	PeerMedian        *float64           `json:"peer_median,omitempty"`
	ImpliedPerShare   *float64           `json:"implied_per_share,omitempty"`
	DiffPct           *float64           `json:"diff_pct,omitempty"` // (implied - price) / price
	Assessment        string             `json:"assessment,omitempty"` // "cheaper", "fair", "expensive"
	UsedPeerCount     int                `json:"used_peer_count"`
	ExcludedPeers     []PeerExclusion    `json:"excluded_peers,omitempty"`
}

// SimpleMultiplesResult bundles the quick multiples comparison rows.
type SimpleMultiplesResult struct {
	Currency fin.Currency        `json:"currency"`
	Ticker   string              `json:"ticker,omitempty"`
	Rows     []SimpleMultipleRow `json:"rows"`
}

// CalculateSimpleMultiples computes quick P/E, P/B, and EV/EBITDA comparisons
// against peer/sector multiples using median statistics. Non-positive target
// denominators and invalid or currency-mismatched peers are explicitly excluded.
func CalculateSimpleMultiples(in SimpleMultiplesInputs) (SimpleMultiplesResult, error) {
	if err := in.Currency.Validate(); err != nil {
		return SimpleMultiplesResult{}, err
	}
	if in.CurrentPrice != nil && (!finite(*in.CurrentPrice) || *in.CurrentPrice <= 0) {
		return SimpleMultiplesResult{}, invalidDCF("current price must be finite and > 0")
	}
	if !finite(in.NetDebtPerShare) {
		return SimpleMultiplesResult{}, invalidDCF("net debt per share must be finite")
	}
	rows := make([]SimpleMultipleRow, 0, 3)
	if in.EPS != nil || len(in.PEPeers) > 0 {
		rows = append(rows, evalSimpleMultiple(SimpleMultiplePE, "P/E (F/K)", in.Currency, in.CurrentPrice, in.EPS, 0, in.PEPeers, false))
	}
	if in.BVPS != nil || len(in.PBPeers) > 0 {
		rows = append(rows, evalSimpleMultiple(SimpleMultiplePB, "P/B (PD/DD)", in.Currency, in.CurrentPrice, in.BVPS, 0, in.PBPeers, false))
	}
	if in.EBITDAPerShare != nil || len(in.EVEBITDAPeers) > 0 {
		rows = append(rows, evalSimpleMultiple(SimpleMultipleEVEBITDA, "EV/EBITDA (FD/FAVÖK)", in.Currency, in.CurrentPrice, in.EBITDAPerShare, in.NetDebtPerShare, in.EVEBITDAPeers, true))
	}
	if len(rows) == 0 {
		return SimpleMultiplesResult{}, invalidDCF("at least one multiple metric (eps, bvps, or ebitda_per_share) is required")
	}
	return SimpleMultiplesResult{
		Currency: in.Currency,
		Ticker:   strings.TrimSpace(in.Ticker),
		Rows:     rows,
	}, nil
}

func evalSimpleMultiple(kind SimpleMultipleKind, label string, targetCurrency fin.Currency, currentPrice, metric *float64, netDebtPerShare float64, peers []SimpleMultiplePeerInput, isEV bool) SimpleMultipleRow {
	row := SimpleMultipleRow{Type: kind, Label: label, Status: "not_applicable"}
	if metric == nil || !finite(*metric) {
		row.Reason = "target metric is required"
		return row
	}
	if *metric <= 0 {
		row.Reason = "target metric must be positive (not applicable for zero or negative values)"
		return row
	}

	valid := make([]float64, 0, len(peers))
	for _, p := range peers {
		name := strings.TrimSpace(p.Label)
		if name == "" {
			name = "peer"
		}
		if p.Currency != "" {
			if err := p.Currency.Validate(); err != nil {
				row.ExcludedPeers = append(row.ExcludedPeers, PeerExclusion{Ticker: name, Reason: "invalid currency"})
				continue
			}
			if p.Currency != targetCurrency {
				row.ExcludedPeers = append(row.ExcludedPeers, PeerExclusion{Ticker: name, Reason: "currency mismatch"})
				continue
			}
		}
		if !finite(p.Multiple) || p.Multiple <= 0 {
			row.ExcludedPeers = append(row.ExcludedPeers, PeerExclusion{Ticker: name, Reason: "multiple must be finite and > 0"})
			continue
		}
		valid = append(valid, p.Multiple)
	}
	if len(valid) == 0 {
		row.Reason = "no valid positive peer multiples supplied"
		return row
	}

	sort.Float64s(valid)
	median := valid[len(valid)/2]
	if len(valid)%2 == 0 {
		median = (valid[len(valid)/2-1] + valid[len(valid)/2]) / 2
	}
	implied := median * *metric
	if isEV {
		implied = median**metric - netDebtPerShare
	}
	if !finite(implied) {
		row.Reason = "implied per-share value is not finite"
		return row
	}

	row.Status = "ok"
	row.UsedPeerCount = len(valid)
	row.PeerMedian = &median
	row.ImpliedPerShare = &implied

	if currentPrice != nil {
		var targetMult float64
		if isEV {
			targetMult = (*currentPrice + netDebtPerShare) / *metric
		} else {
			targetMult = *currentPrice / *metric
		}
		if finite(targetMult) {
			row.TargetMultiple = &targetMult
		}
		diff := (implied - *currentPrice) / *currentPrice
		if finite(diff) {
			row.DiffPct = &diff
			switch {
			case math.Abs(diff) <= fairValueTolerance:
				row.Assessment = "fair"
			case diff > fairValueTolerance:
				row.Assessment = "cheaper"
			default:
				row.Assessment = "expensive"
			}
		}
	}
	return row
}
