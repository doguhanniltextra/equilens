// Copyright 2026 doguhanniltextra
// SPDX-License-Identifier: Apache-2.0

package valuation

import (
	"fmt"
	"math"

	"github.com/equilens/equilens/internal/config"
	"github.com/equilens/equilens/internal/fin"
	"github.com/equilens/equilens/internal/mathx/stats"
)

// FinancialMetrics contains currency-denominated statement amounts for one
// trailing or forward period. Revenue, EBITDA, EBIT, NetIncome and BookValue
// are totals, not per-share or scaled values.
type FinancialMetrics struct{ Revenue, EBITDA, EBIT, NetIncome, BookValue float64 }

// PeerValuationData is an observed peer market capitalization and financial
// set. Enterprise value is derived as market cap + debt + minority interest +
// preferred equity - cash. Growth and EBITMargin are decimal rates used only
// for optional regression-based multiple estimation.
type PeerValuationData struct {
	Ticker           string
	Currency         fin.Currency
	InflationBasis   fin.InflationBasis
	Price            float64
	Shares           float64
	Debt             float64
	Cash             float64
	MinorityInterest float64
	PreferredEquity  float64
	Trailing         FinancialMetrics
	Forward          FinancialMetrics
	Growth           float64
	EBITMargin       float64
}

// RelativeInputs supplies target metrics and observed peers. No implicit FX
// conversion is performed; peers with a different currency are excluded.
type RelativeInputs struct {
	Currency               fin.Currency
	InflationBasis         fin.InflationBasis
	Target                 FinancialMetrics
	TargetForward          FinancialMetrics
	TargetShares           float64
	TargetDebt             float64
	TargetCash             float64
	TargetMinorityInterest float64
	TargetPreferredEquity  float64
	TargetGrowth           float64
	TargetEBITMargin       float64
	Forward                bool
	Peers                  []PeerValuationData
	Multiples              []config.MultipleType
	Statistic              config.PeerStatistic
	WinsorizeProportion    float64
	RegressionDriver       string
}

// PeerExclusion records why one peer did not contribute a multiple.
type PeerExclusion struct {
	Ticker string `json:"ticker"`
	Reason string `json:"reason"`
}

// RelativeMultipleResult contains peer statistics and implied target prices
// for a single multiple. Percentile pointers remain nil when the method has
// too few valid peers or the target denominator is not meaningful.
type RelativeMultipleResult struct {
	Type             config.MultipleType `json:"type"`
	Status           string              `json:"status"`
	Reason           string              `json:"reason,omitempty"`
	PeerCount        int                 `json:"peer_count"`
	Excluded         []PeerExclusion     `json:"excluded,omitempty"`
	PeerValues       []float64           `json:"peer_values,omitempty"`
	Winsorized       bool                `json:"winsorized"`
	SelectedMultiple *float64            `json:"selected_multiple,omitempty"`
	P25              *float64            `json:"p25_per_share,omitempty"`
	P50              *float64            `json:"p50_per_share,omitempty"`
	P75              *float64            `json:"p75_per_share,omitempty"`
	Regression       *RegressionEstimate `json:"regression,omitempty"`
}

// RegressionEstimate reports a simple OLS multiple-versus-growth-or-margin fit.
type RegressionEstimate struct {
	Driver            string  `json:"driver"`
	Intercept         float64 `json:"intercept"`
	Slope             float64 `json:"slope"`
	R2                float64 `json:"r_squared"`
	PredictedMultiple float64 `json:"predicted_multiple"`
	PredictedPerShare float64 `json:"predicted_per_share"`
}

// RelativeResult contains a separate comparable output for every requested
// valuation multiple; results are kept in the caller's requested order.
type RelativeResult struct {
	Currency       fin.Currency             `json:"currency"`
	InflationBasis fin.InflationBasis       `json:"inflation_basis,omitempty"`
	Results        []RelativeMultipleResult `json:"results"`
	Warnings       []fin.Warning            `json:"warnings,omitempty"`
}

// CalculateRelativeValuation computes trailing or forward peer multiples and
// the target's P25/P50/P75 implied per-share values. Median is the default
// peer statistic; winsorization is opt-in. Regression requires at least three
// valid peers and a non-constant selected driver and never falls back silently.
func CalculateRelativeValuation(in RelativeInputs) (RelativeResult, error) {
	if err := in.Currency.Validate(); err != nil {
		return RelativeResult{}, err
	}
	if !finite(in.TargetShares) || in.TargetShares <= 0 {
		return RelativeResult{}, invalidDCF("target diluted shares must be finite and > 0")
	}
	for _, v := range []float64{in.Target.Revenue, in.Target.EBITDA, in.Target.EBIT, in.Target.NetIncome, in.Target.BookValue, in.TargetDebt, in.TargetCash, in.TargetMinorityInterest, in.TargetPreferredEquity, in.TargetGrowth, in.TargetEBITMargin, in.WinsorizeProportion} {
		if !finite(v) {
			return RelativeResult{}, invalidDCF("target metrics and relative settings must be finite")
		}
	}
	if in.TargetDebt < 0 || in.TargetCash < 0 || in.TargetMinorityInterest < 0 || in.TargetPreferredEquity < 0 {
		return RelativeResult{}, invalidDCF("target balance sheet bridge values must be non-negative")
	}
	if in.WinsorizeProportion < 0 || in.WinsorizeProportion >= .5 {
		return RelativeResult{}, invalidDCF("winsorize proportion must be in [0, 0.5)")
	}
	statistic := in.Statistic
	if statistic == "" {
		statistic = config.PeerStatMedian
	}
	if err := statistic.Validate(); err != nil {
		return RelativeResult{}, err
	}
	if in.RegressionDriver != "" && in.RegressionDriver != "growth" && in.RegressionDriver != "margin" {
		return RelativeResult{}, invalidDCF("regression driver must be growth or margin")
	}
	if len(in.Multiples) == 0 {
		return RelativeResult{}, invalidDCF("at least one relative multiple is required")
	}
	if in.InflationBasis != "" {
		if err := in.InflationBasis.Validate(); err != nil {
			return RelativeResult{}, err
		}
	}
	out := RelativeResult{Currency: in.Currency, InflationBasis: in.InflationBasis, Results: make([]RelativeMultipleResult, 0, len(in.Multiples))}
	if in.InflationBasis == "" {
		out.Warnings = append(out.Warnings, warning("inflation_basis_unspecified", "Target statement basis is unspecified; comparability with peer statements cannot be confirmed"))
	}
	peerBases := make(map[fin.InflationBasis]bool)
	for _, peer := range in.Peers {
		if peer.InflationBasis != "" && peer.InflationBasis.Validate() == nil {
			peerBases[peer.InflationBasis] = true
		}
	}
	if len(peerBases) > 1 {
		out.Warnings = append(out.Warnings, warning("peer_inflation_bases_mixed", "Peer statements use different inflation bases; peer multiples may not be comparable"))
	}
	for _, kind := range in.Multiples {
		if err := kind.Validate(); err != nil {
			return RelativeResult{}, err
		}
		result := calculateOneMultiple(in, kind, statistic)
		out.Results = append(out.Results, result)
	}
	return out, nil
}

func calculateOneMultiple(in RelativeInputs, kind config.MultipleType, stat config.PeerStatistic) RelativeMultipleResult {
	out := RelativeMultipleResult{Type: kind, Status: "ok", Winsorized: in.WinsorizeProportion > 0}
	peers := make([]float64, 0, len(in.Peers))
	xs := make([]float64, 0, len(in.Peers))
	for _, peer := range in.Peers {
		value, driver, reason := peerMultiple(peer, kind, in.Forward, in.Currency, in.InflationBasis)
		if reason != "" {
			out.Excluded = append(out.Excluded, PeerExclusion{Ticker: peer.Ticker, Reason: reason})
			continue
		}
		peers = append(peers, value)
		if in.RegressionDriver == "growth" {
			xs = append(xs, peer.Growth)
		} else if in.RegressionDriver == "margin" {
			xs = append(xs, peer.EBITMargin)
		}
		_ = driver
	}
	out.PeerCount = len(peers)
	if len(peers) == 0 {
		out.Status = "unavailable"
		out.Reason = "no peers have a defined positive multiple"
		return out
	}
	values := winsorize(peers, in.WinsorizeProportion)
	out.PeerValues = append([]float64(nil), values...)
	p25, _ := stats.Quantile(values, .25)
	p50, _ := stats.Quantile(values, .5)
	p75, _ := stats.Quantile(values, .75)
	target, reason := targetPerShare(in, kind)
	if reason != "" {
		out.Status = "unavailable"
		out.Reason = reason
		return out
	}
	v25 := target(p25)
	v50 := target(p50)
	v75 := target(p75)
	out.P25 = &v25
	out.P50 = &v50
	out.P75 = &v75
	selected, err := selectedStatistic(values, stat)
	if err != nil {
		out.Status = "unavailable"
		out.Reason = err.Error()
		return out
	}
	out.SelectedMultiple = &selected
	if in.RegressionDriver != "" {
		x := xs
		targetX := in.TargetGrowth
		if in.RegressionDriver == "margin" {
			targetX = in.TargetEBITMargin
		}
		estimate, err := fitMultipleRegression(x, values, in.RegressionDriver, targetX, target)
		if err != nil {
			out.Status = "unavailable"
			out.Reason = err.Error()
			out.SelectedMultiple = nil
			out.P25, out.P50, out.P75 = nil, nil, nil
			return out
		}
		out.Regression = &estimate
	}
	return out
}

func peerMultiple(peer PeerValuationData, kind config.MultipleType, forward bool, targetCurrency fin.Currency, targetBasis fin.InflationBasis) (float64, float64, string) {
	if peer.Ticker == "" {
		return 0, 0, "missing ticker"
	}
	if peer.Currency != targetCurrency {
		return 0, 0, "currency mismatch"
	}
	if peer.InflationBasis != "" {
		if err := peer.InflationBasis.Validate(); err != nil {
			return 0, 0, "invalid inflation basis"
		}
	}
	if targetBasis != "" && peer.InflationBasis != targetBasis {
		return 0, 0, "inflation basis mismatch"
	}
	if !finite(peer.Price) || !finite(peer.Shares) || peer.Price <= 0 || peer.Shares <= 0 {
		return 0, 0, "invalid market price or share count"
	}
	for _, v := range []float64{peer.Debt, peer.Cash, peer.MinorityInterest, peer.PreferredEquity, peer.Growth, peer.EBITMargin} {
		if !finite(v) {
			return 0, 0, "non-finite peer input"
		}
	}
	if peer.Debt < 0 || peer.Cash < 0 || peer.MinorityInterest < 0 || peer.PreferredEquity < 0 {
		return 0, 0, "negative balance-sheet bridge input"
	}
	metrics := peer.Trailing
	if forward {
		metrics = peer.Forward
	}
	for _, v := range []float64{metrics.Revenue, metrics.EBITDA, metrics.EBIT, metrics.NetIncome, metrics.BookValue} {
		if !finite(v) {
			return 0, 0, "non-finite financial metric"
		}
	}
	marketCap := peer.Price * peer.Shares
	ev := marketCap + peer.Debt + peer.MinorityInterest + peer.PreferredEquity - peer.Cash
	var denominator, numerator float64
	switch kind {
	case config.MultiplePE:
		denominator = metrics.NetIncome
		numerator = marketCap
	case config.MultiplePB:
		denominator = metrics.BookValue
		numerator = marketCap
	case config.MultipleEVEBITDA:
		denominator = metrics.EBITDA
		numerator = ev
	case config.MultipleEVEBIT:
		denominator = metrics.EBIT
		numerator = ev
	case config.MultipleEVSales:
		denominator = metrics.Revenue
		numerator = ev
	}
	if denominator <= 0 {
		return 0, 0, "non-positive denominator"
	}
	if numerator <= 0 {
		return 0, 0, "non-positive equity/enterprise value"
	}
	m := numerator / denominator
	if !finite(m) || m <= 0 {
		return 0, 0, "undefined multiple"
	}
	x := peer.Growth
	if kind == config.MultipleEVEBITDA || kind == config.MultipleEVEBIT || kind == config.MultipleEVSales {
		x = peer.EBITMargin
	}
	return m, x, ""
}

func targetPerShare(in RelativeInputs, kind config.MultipleType) (func(float64) float64, string) {
	metrics := in.Target
	if in.Forward {
		metrics = in.TargetForward
	}
	var denominator float64
	enterprise := false
	switch kind {
	case config.MultiplePE:
		denominator = metrics.NetIncome
	case config.MultiplePB:
		denominator = metrics.BookValue
	case config.MultipleEVEBITDA:
		denominator = metrics.EBITDA
		enterprise = true
	case config.MultipleEVEBIT:
		denominator = metrics.EBIT
		enterprise = true
	case config.MultipleEVSales:
		denominator = metrics.Revenue
		enterprise = true
	}
	if denominator <= 0 {
		return nil, "target denominator is non-positive"
	}
	shares := in.TargetShares
	if enterprise {
		return func(mult float64) float64 {
			ev := mult * denominator
			return (ev - in.TargetDebt - in.TargetMinorityInterest - in.TargetPreferredEquity + in.TargetCash) / shares
		}, ""
	}
	return func(mult float64) float64 { return mult * denominator / shares }, ""
}

func winsorize(values []float64, p float64) []float64 {
	out := append([]float64(nil), values...)
	if p == 0 || len(out) < 2 {
		return out
	}
	lo, _ := stats.Quantile(out, p)
	hi, _ := stats.Quantile(out, 1-p)
	for i, v := range out {
		if v < lo {
			out[i] = lo
		} else if v > hi {
			out[i] = hi
		}
	}
	return out
}
func selectedStatistic(values []float64, stat config.PeerStatistic) (float64, error) {
	switch stat {
	case config.PeerStatMedian:
		return stats.Median(values)
	case config.PeerStatMean:
		return stats.Mean(values)
	case config.PeerStatTrimmedMean:
		return stats.TrimmedMean(values, .1)
	default:
		return 0, fmt.Errorf("unsupported peer statistic %q", stat)
	}
}
func fitMultipleRegression(x, y []float64, driver string, targetX float64, perShare func(float64) float64) (RegressionEstimate, error) {
	if len(x) != len(y) || len(x) < 3 {
		return RegressionEstimate{}, fmt.Errorf("regression requires at least three valid peers")
	}
	if !finite(targetX) {
		return RegressionEstimate{}, fmt.Errorf("regression target driver must be finite")
	}
	mx, err := stats.Mean(x)
	if err != nil {
		return RegressionEstimate{}, err
	}
	my, err := stats.Mean(y)
	if err != nil {
		return RegressionEstimate{}, err
	}
	cov, variance := 0.0, 0.0
	scale := 0.0
	for i := range x {
		dx := x[i] - mx
		cov += dx * (y[i] - my)
		variance += dx * dx
		if math.Abs(x[i]) > scale {
			scale = math.Abs(x[i])
		}
	}
	if variance <= 1e-12*math.Max(1, float64(len(x))*scale*scale) {
		return RegressionEstimate{}, fmt.Errorf("regression driver is constant or ill-conditioned")
	}
	slope := cov / variance
	intercept := my - slope*mx
	pred := intercept + slope*targetX
	if pred <= 0 {
		return RegressionEstimate{}, fmt.Errorf("regression predicted multiple must be positive")
	}
	ssTot, ssRes := 0.0, 0.0
	for i := range x {
		fit := intercept + slope*x[i]
		ssRes += (y[i] - fit) * (y[i] - fit)
		ssTot += (y[i] - my) * (y[i] - my)
	}
	r2 := 1.0
	if ssTot > 0 {
		r2 = 1 - ssRes/ssTot
	}
	price := perShare(pred)
	if !finite(intercept) || !finite(slope) || !finite(pred) || !finite(price) || !finite(r2) {
		return RegressionEstimate{}, fmt.Errorf("regression produced non-finite output")
	}
	return RegressionEstimate{Driver: driver, Intercept: intercept, Slope: slope, R2: r2, PredictedMultiple: pred, PredictedPerShare: price}, nil
}
