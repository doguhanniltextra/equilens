// Copyright 2026 doguhanniltextra
// SPDX-License-Identifier: Apache-2.0

package portfolio

import (
	"errors"
	"math"
	"testing"

	"github.com/equilens/equilens/internal/fin"
	"github.com/equilens/equilens/internal/mathx/linalg"
	"github.com/equilens/equilens/internal/risk"
)

func TestAnalyzeConcentrationHHI(t *testing.T) {
	// Equal-weight 4-asset portfolio: HHI = 4 * 0.25^2 = 0.25, EffectivePositions = 4.
	res, err := AnalyzeConcentration([]ConcentrationPosition{
		{Ticker: "A", Weight: 0.25},
		{Ticker: "B", Weight: 0.25},
		{Ticker: "C", Weight: 0.25},
		{Ticker: "D", Weight: 0.25},
	})
	if err != nil {
		t.Fatalf("AnalyzeConcentration err: %v", err)
	}
	if math.Abs(res.HHI-0.25) > 1e-12 {
		t.Fatalf("HHI = %g, want 0.25", res.HHI)
	}
	if math.Abs(res.EffectivePositions-4.0) > 1e-12 {
		t.Fatalf("EffectivePositions = %g, want 4", res.EffectivePositions)
	}

	// Single-asset: HHI = 1.0, EffectivePositions = 1.0.
	single, err := AnalyzeConcentration([]ConcentrationPosition{{Ticker: "ONLY", Weight: 10}})
	if err != nil {
		t.Fatalf("single err: %v", err)
	}
	if math.Abs(single.HHI-1.0) > 1e-12 || math.Abs(single.EffectivePositions-1.0) > 1e-12 {
		t.Fatalf("single HHI=%g eff=%g, want 1, 1", single.HHI, single.EffectivePositions)
	}
}

func TestDiversificationRatio(t *testing.T) {
	// Two uncorrelated assets with equal variance 0.04 (vol 0.20) and equal weights 0.5:
	// weightedVol = 0.20, portVol = sqrt(0.5^2*0.04 + 0.5^2*0.04) = sqrt(0.02) = 0.20/sqrt(2)
	// DR = sqrt(2).
	cov, err := linalg.NewMatrix(2, 2, []float64{0.04, 0, 0, 0.04})
	if err != nil {
		t.Fatalf("NewMatrix err: %v", err)
	}
	dr, err := DiversificationRatio([]float64{0.5, 0.5}, cov)
	if err != nil {
		t.Fatalf("DiversificationRatio err: %v", err)
	}
	if math.Abs(dr-math.Sqrt2) > 1e-12 {
		t.Fatalf("DR = %g, want %g", dr, math.Sqrt2)
	}

	// Perfectly correlated assets -> DR == 1.0.
	corrCov, _ := linalg.NewMatrix(2, 2, []float64{0.04, 0.04, 0.04, 0.04})
	dr1, err := DiversificationRatio([]float64{0.3, 0.7}, corrCov)
	if err != nil {
		t.Fatalf("corr DiversificationRatio err: %v", err)
	}
	if math.Abs(dr1-1.0) > 1e-12 {
		t.Fatalf("perfectly correlated DR = %g, want 1.0", dr1)
	}

	// Zero variance should error.
	zeroCov, _ := linalg.Zeros(2, 2)
	if _, err := DiversificationRatio([]float64{0.5, 0.5}, zeroCov); !errors.Is(err, ErrInvalidPortfolio) {
		t.Fatalf("expected ErrInvalidPortfolio for zero variance, got %v", err)
	}
}

func TestCalculatePnLWithFXAndMetrics(t *testing.T) {
	entries := []PnLLotInput{
		{
			Ticker:       "AAPL",
			Currency:     "USD",
			Quantity:     10,
			BuyPrice:     100,
			Commission:   10,
			CurrentPrice: 50, // underwater: cost=1010, mv=500
		},
		{
			Ticker:       "THYAO",
			Currency:     "TRY",
			Quantity:     10,
			BuyPrice:     100,
			CurrentPrice: 200, // mv=2000 TRY
		},
	}

	// Nil fxRates preserves backwards compatibility (rejects mixed currencies).
	if _, err := CalculatePnL("TRY", entries); !errors.Is(err, ErrMissingFX) {
		t.Fatalf("expected ErrMissingFX when fxRates is nil, got %v", err)
	}

	// With fxRates: 1 USD = 30 TRY.
	res, err := CalculatePnLWithFX("TRY", entries, map[fin.Currency]float64{"USD": 30})
	if err != nil {
		t.Fatalf("CalculatePnLWithFX err: %v", err)
	}
	if len(res.Positions) != 2 {
		t.Fatalf("positions = %d, want 2", len(res.Positions))
	}
	aapl := res.Positions[0]
	thyao := res.Positions[1]

	// AAPL cost in TRY = 1010*30 = 30300, mv = 500*30 = 15000.
	// Breakeven = 3030/share, loss = 15300/30300, recover = loss/(1-loss) = 15300/15000 = 1.02.
	if math.Abs(aapl.TotalCost-30300) > 1e-9 || math.Abs(aapl.MarketValue-15000) > 1e-9 {
		t.Fatalf("AAPL cost=%g mv=%g, want 30300, 15000", aapl.TotalCost, aapl.MarketValue)
	}
	if math.Abs(aapl.BreakevenPrice-3030) > 1e-9 {
		t.Fatalf("AAPL BreakevenPrice=%g, want 3030", aapl.BreakevenPrice)
	}
	if aapl.UnrealizedReturn == nil || math.Abs(*aapl.UnrealizedReturn-(-15300.0/30300.0)) > 1e-12 {
		t.Fatalf("AAPL UnrealizedReturn=%v, want %g", aapl.UnrealizedReturn, -15300.0/30300.0)
	}
	if aapl.GainNeededToRecoverPct == nil || math.Abs(*aapl.GainNeededToRecoverPct-(15300.0/15000.0)) > 1e-12 {
		t.Fatalf("AAPL GainNeededToRecoverPct=%v, want %g", aapl.GainNeededToRecoverPct, 15300.0/15000.0)
	}

	// THYAO is profitable so GainNeededToRecoverPct must be nil.
	if thyao.GainNeededToRecoverPct != nil {
		t.Fatalf("profitable position should have nil GainNeededToRecoverPct, got %v", *thyao.GainNeededToRecoverPct)
	}
	// Weights sum to 1.
	wSum := aapl.PortfolioWeight + thyao.PortfolioWeight
	if math.Abs(wSum-1.0) > 1e-12 {
		t.Fatalf("portfolio weights sum = %g, want 1.0", wSum)
	}
}

func TestGenerateRebalanceDates(t *testing.T) {
	dates := []fin.Date{
		"2025-01-15", "2025-01-31",
		"2025-02-10", "2025-02-28",
		"2025-03-05", "2025-03-31",
		"2025-04-10", "2025-04-30",
		"2026-01-15",
	}

	monthly, err := GenerateRebalanceDates(dates, "monthly")
	if err != nil {
		t.Fatalf("monthly err: %v", err)
	}
	wantM := []fin.Date{"2025-01-31", "2025-02-28", "2025-03-31", "2025-04-30", "2026-01-15"}
	if len(monthly) != len(wantM) {
		t.Fatalf("monthly = %v, want %v", monthly, wantM)
	}
	for i := range wantM {
		if monthly[i] != wantM[i] {
			t.Fatalf("monthly[%d] = %s, want %s", i, monthly[i], wantM[i])
		}
	}

	quarterly, err := GenerateRebalanceDates(dates, "quarterly")
	if err != nil {
		t.Fatalf("quarterly err: %v", err)
	}
	wantQ := []fin.Date{"2025-03-31", "2025-04-30", "2026-01-15"}
	if len(quarterly) != len(wantQ) {
		t.Fatalf("quarterly = %v, want %v", quarterly, wantQ)
	}

	annual, err := GenerateRebalanceDates(dates, "annual")
	if err != nil {
		t.Fatalf("annual err: %v", err)
	}
	wantA := []fin.Date{"2025-04-30", "2026-01-15"}
	if len(annual) != len(wantA) {
		t.Fatalf("annual = %v, want %v", annual, wantA)
	}

	if _, err := GenerateRebalanceDates(dates, "weekly"); !errors.Is(err, ErrInvalidPortfolio) {
		t.Fatalf("expected ErrInvalidPortfolio for unsupported freq, got %v", err)
	}
}

func TestSimulateRebalanceDriftBand(t *testing.T) {
	returns := map[string]risk.ReturnSeries{
		"AAA": {
			Kind: risk.ReturnSimple,
			Points: []risk.ReturnPoint{
				{Date: "2025-01-02", Value: 0.50},
				{Date: "2025-01-03", Value: 0.00},
				{Date: "2025-01-04", Value: 0.50},
			},
		},
		"BBB": {
			Kind: risk.ReturnSimple,
			Points: []risk.ReturnPoint{
				{Date: "2025-01-02", Value: 0.00},
				{Date: "2025-01-03", Value: 0.00},
				{Date: "2025-01-04", Value: 0.00},
			},
		},
	}

	res, err := SimulateRebalance([]string{"AAA", "BBB"}, []float64{0.5, 0.5}, returns, RebalanceSchedule{
		DriftBand:          0.05,
		TransactionCostBps: 10,
		InitialValue:       100,
	})
	if err != nil {
		t.Fatalf("SimulateRebalance DriftBand err: %v", err)
	}
	// Day 1: AAA jumps +50% -> weight = 0.75/1.25 = 0.60, drift = 0.10 > 0.05 -> rebalance.
	// Day 2: 0% return -> no drift -> no rebalance.
	// Day 3: AAA jumps +50% -> drift = 0.10 > 0.05 -> rebalance.
	if len(res.Events) != 2 {
		t.Fatalf("events = %d, want 2 (%+v)", len(res.Events), res.Events)
	}
	if res.Events[0].Date != "2025-01-02" || res.Events[1].Date != "2025-01-04" {
		t.Fatalf("unexpected rebalance dates: %s, %s", res.Events[0].Date, res.Events[1].Date)
	}
}
