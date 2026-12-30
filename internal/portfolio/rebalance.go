// Copyright 2026 doguhanniltextra
// SPDX-License-Identifier: Apache-2.0

package portfolio

import (
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/equilens/equilens/internal/fin"
	"github.com/equilens/equilens/internal/risk"
)

// RebalanceSchedule configures rebalancing dates, drift bands, and transaction costs.
type RebalanceSchedule struct {
	// RebalanceDates are the dates on which drifted weights are reset to target
	// weights at end-of-day after applying that day's asset returns.
	RebalanceDates []fin.Date `json:"rebalance_dates" yaml:"rebalance_dates"`
	// DriftBand is an optional absolute weight-drift threshold (> 0). When set,
	// a rebalance is also triggered whenever max_i |w_i - target_i| > DriftBand.
	DriftBand float64 `json:"drift_band,omitempty" yaml:"drift_band,omitempty"`
	// TransactionCostBps is the proportional cost in basis points (1 bp = 0.0001)
	// applied to total absolute traded notional sum_i |w_target_i - w_before_i| * equity.
	TransactionCostBps float64 `json:"transaction_cost_bps" yaml:"transaction_cost_bps"`
	// InitialValue is the starting portfolio equity (> 0). Defaults to 1.0 if 0.
	InitialValue float64 `json:"initial_value" yaml:"initial_value"`
}

// GenerateRebalanceDates returns the last date observed in each calendar period
// (monthly, quarterly, or annual) from an ascending slice of dates.
func GenerateRebalanceDates(dates []fin.Date, freq string) ([]fin.Date, error) {
	normFreq := strings.ToLower(strings.TrimSpace(freq))
	switch normFreq {
	case "monthly", "quarterly", "annual":
	default:
		return nil, fmt.Errorf("%w: unsupported rebalance frequency %q (want monthly, quarterly, or annual)", ErrInvalidPortfolio, freq)
	}
	if len(dates) == 0 {
		return nil, nil
	}

	bucket := func(d fin.Date) (int, error) {
		if err := d.Validate(); err != nil {
			return 0, fmt.Errorf("%w: %v", ErrInvalidPortfolio, err)
		}
		t, err := time.Parse("2006-01-02", string(d))
		if err != nil {
			return 0, fmt.Errorf("%w: %v", ErrInvalidPortfolio, err)
		}
		switch normFreq {
		case "monthly":
			return t.Year()*12 + int(t.Month()), nil
		case "quarterly":
			return t.Year()*4 + (int(t.Month())-1)/3, nil
		default: // annual
			return t.Year(), nil
		}
	}

	var out []fin.Date
	prevKey, err := bucket(dates[0])
	if err != nil {
		return nil, err
	}
	for i := 1; i < len(dates); i++ {
		key, err := bucket(dates[i])
		if err != nil {
			return nil, err
		}
		if key != prevKey {
			out = append(out, dates[i-1])
			prevKey = key
		}
	}
	out = append(out, dates[len(dates)-1])
	return out, nil
}

// RebalanceEvent records one executed rebalance with pre/post weights, turnover, and cost.
type RebalanceEvent struct {
	Date          fin.Date  `json:"date" yaml:"date"`
	Turnover      float64   `json:"turnover" yaml:"turnover"` // one-way: 0.5 * sum |w_target - w_before|
	CostAmount    float64   `json:"cost_amount" yaml:"cost_amount"`
	CostFraction  float64   `json:"cost_fraction" yaml:"cost_fraction"`
	WeightsBefore []float64 `json:"weights_before" yaml:"weights_before"`
	WeightsAfter  []float64 `json:"weights_after" yaml:"weights_after"`
	EquityBefore  float64   `json:"equity_before" yaml:"equity_before"`
	EquityAfter   float64   `json:"equity_after" yaml:"equity_after"`
}

// RebalanceResult holds the full post-cost equity curve, return series, and event log.
type RebalanceResult struct {
	Tickers       []string          `json:"tickers" yaml:"tickers"`
	Dates         []fin.Date        `json:"dates" yaml:"dates"`
	EquityCurve   []float64         `json:"equity_curve" yaml:"equity_curve"`
	Returns       risk.ReturnSeries `json:"returns" yaml:"returns"`
	Events        []RebalanceEvent  `json:"events" yaml:"events"`
	TotalTurnover float64           `json:"total_turnover" yaml:"total_turnover"`
	TotalCost     float64           `json:"total_cost" yaml:"total_cost"`
	FinalEquity   float64           `json:"final_equity" yaml:"final_equity"`
	Warnings      []fin.Warning     `json:"warnings,omitempty" yaml:"warnings,omitempty"`
}

// SimulateRebalance simulates drifting portfolio weights across aligned asset
// return dates, rebalancing back to targetWeights at end-of-day on each date
// in sched.RebalanceDates with proportional transaction costs deducted immediately.
//
// Turnover is reported one-way: 0.5 * sum_i |w_target_i - w_before_i|.
// Transaction cost is applied to two-way traded notional:
// cost = equityBefore * (2 * turnover) * (TransactionCostBps / 10000).
func SimulateRebalance(tickers []string, targetWeights []float64, returns map[string]risk.ReturnSeries, sched RebalanceSchedule) (RebalanceResult, error) {
	if len(tickers) == 0 || len(tickers) != len(targetWeights) {
		return RebalanceResult{}, fmt.Errorf("%w: tickers and targetWeights must be non-empty and equal length", ErrInvalidPortfolio)
	}
	if !isFinite(sched.TransactionCostBps) || sched.TransactionCostBps < 0 {
		return RebalanceResult{}, fmt.Errorf("%w: TransactionCostBps must be finite and non-negative", ErrInvalidPortfolio)
	}
	if !isFinite(sched.DriftBand) || sched.DriftBand < 0 {
		return RebalanceResult{}, fmt.Errorf("%w: DriftBand must be finite and non-negative", ErrInvalidPortfolio)
	}
	initVal := sched.InitialValue
	if initVal == 0 {
		initVal = 1.0
	}
	if !isFinite(initVal) || initVal <= 0 {
		return RebalanceResult{}, fmt.Errorf("%w: InitialValue must be finite and positive", ErrInvalidPortfolio)
	}

	subset := make(map[string]risk.ReturnSeries, len(tickers))
	weightMap := make(map[string]float64, len(tickers))
	sumW := 0.0
	for i, tk := range tickers {
		rs, ok := returns[tk]
		if !ok {
			return RebalanceResult{}, fmt.Errorf("%w: missing return series for %s", ErrMissingPrice, tk)
		}
		subset[tk] = rs
		weightMap[tk] = targetWeights[i]
		sumW += targetWeights[i]
	}
	if math.Abs(sumW-1.0) > DefaultWeightTolerance {
		return RebalanceResult{}, fmt.Errorf("%w: target weights sum to %g", ErrWeightSum, sumW)
	}

	dates, rows, sortedAssets, err := risk.AlignReturnSeries(subset)
	if err != nil {
		return RebalanceResult{}, err
	}
	n := len(sortedAssets)
	sortedTarget := make([]float64, n)
	holdings := make([]float64, n)
	for j, tk := range sortedAssets {
		sortedTarget[j] = weightMap[tk]
		holdings[j] = initVal * sortedTarget[j]
	}

	rebalSet := make(map[fin.Date]bool, len(sched.RebalanceDates))
	for _, d := range sched.RebalanceDates {
		if err := d.Validate(); err != nil {
			return RebalanceResult{}, fmt.Errorf("%w: rebalance date: %v", ErrInvalidPortfolio, err)
		}
		rebalSet[d] = true
	}

	bpsRate := sched.TransactionCostBps / 10000.0
	equityCurve := make([]float64, len(dates))
	retPts := make([]risk.ReturnPoint, len(dates))
	var events []RebalanceEvent
	totalTurnover := 0.0
	totalCost := 0.0
	prevEquity := initVal

	for i, d := range dates {
		// Apply day's simple asset returns (log returns converted via expm1).
		kind := subset[sortedAssets[0]].Kind
		eqBefore := 0.0
		for j := 0; j < n; j++ {
			r := rows[i][j]
			if kind == risk.ReturnLog {
				r = math.Expm1(r)
			}
			holdings[j] *= 1.0 + r
			eqBefore += holdings[j]
		}
		if !isFinite(eqBefore) || eqBefore <= 0 {
			return RebalanceResult{}, fmt.Errorf("%w: portfolio equity became non-positive (%g) on %s", ErrInvalidPortfolio, eqBefore, d)
		}

		eqAfter := eqBefore
		shouldRebalance := rebalSet[d]
		var wBefore []float64
		absDiffSum := 0.0
		if shouldRebalance || sched.DriftBand > 0 {
			wBefore = make([]float64, n)
			maxDrift := 0.0
			for j := 0; j < n; j++ {
				wBefore[j] = holdings[j] / eqBefore
				diff := math.Abs(sortedTarget[j] - wBefore[j])
				absDiffSum += diff
				if diff > maxDrift {
					maxDrift = diff
				}
			}
			if sched.DriftBand > 0 && maxDrift > sched.DriftBand {
				shouldRebalance = true
			}
		}
		if shouldRebalance {
			turnover := 0.5 * absDiffSum
			costFrac := absDiffSum * bpsRate
			costAmt := eqBefore * costFrac
			eqAfter = eqBefore - costAmt
			if eqAfter <= 0 {
				return RebalanceResult{}, fmt.Errorf("%w: transaction cost wiped out equity on %s", ErrInvalidPortfolio, d)
			}
			wAfter := append([]float64(nil), sortedTarget...)
			for j := 0; j < n; j++ {
				holdings[j] = eqAfter * wAfter[j]
			}
			events = append(events, RebalanceEvent{
				Date:          d,
				Turnover:      turnover,
				CostAmount:    costAmt,
				CostFraction:  costFrac,
				WeightsBefore: wBefore,
				WeightsAfter:  wAfter,
				EquityBefore:  eqBefore,
				EquityAfter:   eqAfter,
			})
			totalTurnover += turnover
			totalCost += costAmt
		}

		equityCurve[i] = eqAfter
		retPts[i] = risk.ReturnPoint{Date: d, Value: eqAfter/prevEquity - 1.0}
		prevEquity = eqAfter
	}

	return RebalanceResult{
		Tickers:       sortedAssets,
		Dates:         dates,
		EquityCurve:   equityCurve,
		Returns:       risk.ReturnSeries{Kind: risk.ReturnSimple, Points: retPts},
		Events:        events,
		TotalTurnover: totalTurnover,
		TotalCost:     totalCost,
		FinalEquity:   prevEquity,
	}, nil
}
