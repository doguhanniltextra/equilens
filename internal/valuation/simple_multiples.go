// Copyright 2026 doguhanniltextra
// SPDX-License-Identifier: Apache-2.0

package valuation

import (
	"math"
	"strings"

	"github.com/equilens/equilens/internal/fin"
	"github.com/equilens/equilens/internal/mathx/stats"
)

// SimpleMultipleKind identifies the valuation multiple in the quick calculator.
type SimpleMultipleKind string

const (
	SimpleMultiplePE       SimpleMultipleKind = "pe"
	SimpleMultiplePB       SimpleMultipleKind = "pb"
	SimpleMultipleEVEBITDA SimpleMultipleKind = "ev_ebitda"
	SimpleMultipleEVEBIT   SimpleMultipleKind = "ev_ebit"
	SimpleMultipleEVSales  SimpleMultipleKind = "ev_sales"
)

// SimpleMultiplePeerInput represents one peer or sector-average multiple entry.
type SimpleMultiplePeerInput struct {
	Label    string       `json:"label,omitempty"`
	Currency fin.Currency `json:"currency,omitempty"`
	Multiple float64      `json:"multiple"`
}

// SimpleMultiplesInputs supplies target per-share/statement metrics and peer
// multiples for a quick P/E, P/B, EV/EBITDA, EV/EBIT, and EV/Sales comparison.
type SimpleMultiplesInputs struct {
	Currency        fin.Currency              `json:"currency"`
	Ticker          string                    `json:"ticker,omitempty"`
	CurrentPrice    *float64                  `json:"current_price,omitempty"`
	EPS             *float64                  `json:"eps,omitempty"`
	BVPS            *float64                  `json:"bvps,omitempty"`
	EBITDAPerShare  *float64                  `json:"ebitda_per_share,omitempty"`
	EBITPerShare    *float64                  `json:"ebit_per_share,omitempty"`
	SalesPerShare   *float64                  `json:"sales_per_share,omitempty"`
	NetDebtPerShare float64                   `json:"net_debt_per_share,omitempty"`
	PEPeers         []SimpleMultiplePeerInput `json:"pe_peers,omitempty"`
	PBPeers         []SimpleMultiplePeerInput `json:"pb_peers,omitempty"`
	EVEBITDAPeers   []SimpleMultiplePeerInput `json:"ev_ebitda_peers,omitempty"`
	EVEBITPeers     []SimpleMultiplePeerInput `json:"ev_ebit_peers,omitempty"`
	EVSalesPeers    []SimpleMultiplePeerInput `json:"ev_sales_peers,omitempty"`
}

// SimpleMultipleRow is the comparison output for a single valuation multiple.
type SimpleMultipleRow struct {
	Type            SimpleMultipleKind `json:"type"`
	Label           string             `json:"label"`
	Status          string             `json:"status"` // "ok" or "not_applicable"
	Reason          string             `json:"reason,omitempty"`
	TargetMultiple  *float64           `json:"target_multiple,omitempty"`
	PeerP25         *float64           `json:"peer_p25,omitempty"`
	PeerMedian      *float64           `json:"peer_median,omitempty"`
	PeerP75         *float64           `json:"peer_p75,omitempty"`
	ImpliedPerShare *float64           `json:"implied_per_share,omitempty"`
	DiffPct         *float64           `json:"diff_pct,omitempty"`   // (implied - price) / price
	Assessment      string             `json:"assessment,omitempty"` // "cheaper", "fair", "expensive"
	UsedPeerCount   int                `json:"used_peer_count"`
	ExcludedPeers   []PeerExclusion    `json:"excluded_peers,omitempty"`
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
	rows := make([]SimpleMultipleRow, 0, 5)
	if in.EPS != nil || len(in.PEPeers) > 0 {
		rows = append(rows, evalSimpleMultiple(SimpleMultiplePE, "P/E (F/K)", in.Currency, in.CurrentPrice, in.EPS, 0, in.PEPeers, false))
	}
	if in.BVPS != nil || len(in.PBPeers) > 0 {
		rows = append(rows, evalSimpleMultiple(SimpleMultiplePB, "P/B (PD/DD)", in.Currency, in.CurrentPrice, in.BVPS, 0, in.PBPeers, false))
	}
	if in.EBITDAPerShare != nil || len(in.EVEBITDAPeers) > 0 {
		rows = append(rows, evalSimpleMultiple(SimpleMultipleEVEBITDA, "EV/EBITDA (FD/FAVÖK)", in.Currency, in.CurrentPrice, in.EBITDAPerShare, in.NetDebtPerShare, in.EVEBITDAPeers, true))
	}
	if in.EBITPerShare != nil || len(in.EVEBITPeers) > 0 {
		rows = append(rows, evalSimpleMultiple(SimpleMultipleEVEBIT, "EV/EBIT (FD/FAV)", in.Currency, in.CurrentPrice, in.EBITPerShare, in.NetDebtPerShare, in.EVEBITPeers, true))
	}
	if in.SalesPerShare != nil || len(in.EVSalesPeers) > 0 {
		rows = append(rows, evalSimpleMultiple(SimpleMultipleEVSales, "EV/Sales (FD/Satış)", in.Currency, in.CurrentPrice, in.SalesPerShare, in.NetDebtPerShare, in.EVSalesPeers, true))
	}
	if len(rows) == 0 {
		return SimpleMultiplesResult{}, invalidDCF("at least one multiple metric (eps, bvps, ebitda_per_share, ebit_per_share, or sales_per_share) is required")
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

	p25, err := stats.Percentile(valid, 25)
	if err != nil {
		row.Reason = err.Error()
		return row
	}
	median, err := stats.Median(valid)
	if err != nil {
		row.Reason = err.Error()
		return row
	}
	p75, err := stats.Percentile(valid, 75)
	if err != nil {
		row.Reason = err.Error()
		return row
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
	row.PeerP25 = &p25
	row.PeerMedian = &median
	row.PeerP75 = &p75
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
