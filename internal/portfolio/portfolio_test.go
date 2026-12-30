// Copyright 2026 doguhanniltextra
// SPDX-License-Identifier: Apache-2.0

package portfolio_test

import (
	"errors"
	"math"
	"testing"

	"github.com/equilens/equilens/internal/config"
	"github.com/equilens/equilens/internal/fin"
	"github.com/equilens/equilens/internal/mathx/linalg"
	"github.com/equilens/equilens/internal/portfolio"
	"github.com/equilens/equilens/internal/risk"
)

func fptr(v float64) *float64 { return &v }

func approxEq(a, b, tol float64) bool {
	return math.Abs(a-b) <= tol
}

func makeRetSeries(kind risk.ReturnKind, pairs []struct {
	d string
	v float64
}) risk.ReturnSeries {
	pts := make([]risk.ReturnPoint, len(pairs))
	for i, p := range pairs {
		pts[i] = risk.ReturnPoint{Date: fin.Date(p.d), Value: p.v}
	}
	return risk.ReturnSeries{Kind: kind, Points: pts}
}

func TestBuildFromWeightsValidationAndOptInNormalize(t *testing.T) {
	// Sum != 1 without opt-in must fail.
	def := portfolio.Definition{
		BaseCurrency: "USD",
		Positions: []portfolio.PositionSpec{
			{Ticker: "BBB", Weight: fptr(0.5)},
			{Ticker: "AAA", Weight: fptr(0.3)},
		},
	}
	if _, err := portfolio.BuildFromWeights(def); !errors.Is(err, portfolio.ErrWeightSum) {
		t.Fatalf("err = %v, want ErrWeightSum", err)
	}

	// With opt-in NormalizeWeights, normalize and emit warning in sorted order.
	def.NormalizeWeights = true
	snap, err := portfolio.BuildFromWeights(def)
	if err != nil {
		t.Fatalf("BuildFromWeights normalize err: %v", err)
	}
	if snap.Tickers[0] != "AAA" || snap.Tickers[1] != "BBB" {
		t.Fatalf("tickers not sorted: %v", snap.Tickers)
	}
	if !approxEq(snap.Weights[0], 0.375, 1e-12) || !approxEq(snap.Weights[1], 0.625, 1e-12) {
		t.Fatalf("weights = %v, want [0.375 0.625]", snap.Weights)
	}
	if len(snap.Warnings) == 0 || snap.Warnings[0].Code != "WEIGHTS_NORMALIZED" {
		t.Fatalf("expected WEIGHTS_NORMALIZED warning, got %+v", snap.Warnings)
	}
}

func TestValueFromSharesFXAndErrors(t *testing.T) {
	def := portfolio.Definition{
		BaseCurrency: "USD",
		Positions: []portfolio.PositionSpec{
			{Ticker: "EURSTK", Quantity: fptr(10), Currency: "EUR"},
			{Ticker: "USDSTK", Quantity: fptr(20), Currency: "USD"},
		},
	}
	prices := map[string]float64{"EURSTK": 100, "USDSTK": 50}
	// Missing FX must fail loudly.
	if _, err := portfolio.ValueFromShares(def, "2025-01-31", prices, nil); !errors.Is(err, portfolio.ErrMissingFX) {
		t.Fatalf("missing FX err = %v, want ErrMissingFX", err)
	}
	// Zero price (delist) must fail loudly.
	badPrices := map[string]float64{"EURSTK": 0, "USDSTK": 50}
	if _, err := portfolio.ValueFromShares(def, "2025-01-31", badPrices, map[fin.Currency]float64{"EUR": 1.1}); !errors.Is(err, portfolio.ErrInvalidPrice) {
		t.Fatalf("zero price err = %v, want ErrInvalidPrice", err)
	}

	// Valid valuation: EURSTK = 10*100*1.5 = 1500 USD, USDSTK = 20*50 = 1000 USD, total = 2500 USD.
	snap, err := portfolio.ValueFromShares(def, "2025-01-31", prices, map[fin.Currency]float64{"EUR": 1.5})
	if err != nil {
		t.Fatalf("ValueFromShares err: %v", err)
	}
	if !approxEq(snap.TotalValue.Amount, 2500, 1e-12) {
		t.Fatalf("TotalValue = %+v, want 2500 USD", snap.TotalValue)
	}
	if !approxEq(snap.Weights[0], 0.6, 1e-12) || !approxEq(snap.Weights[1], 0.4, 1e-12) {
		t.Fatalf("weights = %v, want [0.6 0.4]", snap.Weights)
	}
}

func TestPortfolioReturnAndVarianceOneAndTwoAssets(t *testing.T) {
	// One-asset variance check.
	cov1, _ := linalg.NewMatrix(1, 1, []float64{0.0004})
	v1, d1, a1, err := portfolio.PortfolioVarianceAndVol([]float64{1.0}, cov1, 252)
	if err != nil {
		t.Fatalf("1-asset var err: %v", err)
	}
	if !approxEq(v1, 0.0004, 1e-15) || !approxEq(d1, 0.02, 1e-12) || !approxEq(a1, 0.02*math.Sqrt(252), 1e-12) {
		t.Fatalf("1-asset got (%g, %g, %g)", v1, d1, a1)
	}

	// Two-asset hand-calculated: w=[0.6, 0.4], var1=0.04, var2=0.09, cov12=0.01.
	// w^T Sigma w = 0.36*0.04 + 0.16*0.09 + 2*0.6*0.4*0.01 = 0.0144 + 0.0144 + 0.0048 = 0.0336.
	cov2, _ := linalg.NewMatrix(2, 2, []float64{0.04, 0.01, 0.01, 0.09})
	v2, d2, _, err := portfolio.PortfolioVarianceAndVol([]float64{0.6, 0.4}, cov2, 252)
	if err != nil {
		t.Fatalf("2-asset var err: %v", err)
	}
	if !approxEq(v2, 0.0336, 1e-12) || !approxEq(d2, math.Sqrt(0.0336), 1e-12) {
		t.Fatalf("2-asset got (%g, %g), want (%g, %g)", v2, d2, 0.0336, math.Sqrt(0.0336))
	}

	// PrepareRiskInputs end-to-end.
	snap, err := portfolio.BuildFromWeights(portfolio.Definition{
		BaseCurrency: "USD",
		Positions: []portfolio.PositionSpec{
			{Ticker: "AAA", Weight: fptr(0.6)},
			{Ticker: "BBB", Weight: fptr(0.4)},
		},
	})
	if err != nil {
		t.Fatalf("BuildFromWeights err: %v", err)
	}
	rets := map[string]risk.ReturnSeries{
		"AAA": makeRetSeries(risk.ReturnSimple, []struct {
			d string
			v float64
		}{{"2025-01-02", 0.02}, {"2025-01-03", -0.01}, {"2025-01-06", 0.03}}),
		"BBB": makeRetSeries(risk.ReturnSimple, []struct {
			d string
			v float64
		}{{"2025-01-02", -0.01}, {"2025-01-03", 0.02}, {"2025-01-06", 0.00}}),
	}
	inputs, err := portfolio.PrepareRiskInputs(snap, rets, nil, config.CovarianceConfig{Estimator: config.CovarianceSample}, 252)
	if err != nil {
		t.Fatalf("PrepareRiskInputs err: %v", err)
	}
	wantR0 := 0.6*0.02 + 0.4*(-0.01)
	if !approxEq(inputs.PortfolioReturns.Points[0].Value, wantR0, 1e-12) {
		t.Fatalf("r0 = %g, want %g", inputs.PortfolioReturns.Points[0].Value, wantR0)
	}
	if inputs.Provenance.MissingPolicy != string(risk.AlignInner) || inputs.Provenance.Observations != 3 {
		t.Fatalf("unexpected provenance: %+v", inputs.Provenance)
	}
}

func TestSimulateRebalanceWithTransactionCosts(t *testing.T) {
	// Start at equity 100, target 50/50.
	// Day 1: AAA +20% (50->60), BBB 0% (50->50), equityBefore = 110.
	// Rebalance end of Day 1 with 10 bps cost:
	//   wBefore = [60/110, 50/110]
	//   |delta| sum = |0.5 - 60/110| + |0.5 - 50/110| = 10/110 = 1/11
	//   one-way turnover = 0.5 / 11 = 1/22
	//   cost = 110 * (1/11) * 0.001 = 0.01
	//   equityAfter = 109.99
	rets := map[string]risk.ReturnSeries{
		"AAA": makeRetSeries(risk.ReturnSimple, []struct {
			d string
			v float64
		}{{"2025-01-02", 0.20}, {"2025-01-03", 0.00}}),
		"BBB": makeRetSeries(risk.ReturnSimple, []struct {
			d string
			v float64
		}{{"2025-01-02", 0.00}, {"2025-01-03", 0.00}}),
	}
	res, err := portfolio.SimulateRebalance(
		[]string{"AAA", "BBB"},
		[]float64{0.5, 0.5},
		rets,
		portfolio.RebalanceSchedule{
			RebalanceDates:     []fin.Date{"2025-01-02"},
			TransactionCostBps: 10,
			InitialValue:       100,
		},
	)
	if err != nil {
		t.Fatalf("SimulateRebalance err: %v", err)
	}
	if len(res.Events) != 1 {
		t.Fatalf("events = %d, want 1", len(res.Events))
	}
	ev := res.Events[0]
	if !approxEq(ev.Turnover, 1.0/22.0, 1e-12) {
		t.Fatalf("turnover = %g, want %g", ev.Turnover, 1.0/22.0)
	}
	if !approxEq(ev.CostAmount, 0.01, 1e-12) {
		t.Fatalf("cost = %g, want 0.01", ev.CostAmount)
	}
	if !approxEq(res.FinalEquity, 109.99, 1e-12) {
		t.Fatalf("FinalEquity = %g, want 109.99", res.FinalEquity)
	}
}
