// Copyright 2026 doguhanniltextra
// SPDX-License-Identifier: Apache-2.0

package risk_test

import (
	"errors"
	"testing"

	"github.com/equilens/equilens/internal/mathx/linalg"
	"github.com/equilens/equilens/internal/risk"
)

func TestEulerVolatilityAndParametricVaRAttribution(t *testing.T) {
	tickers := []string{"BBB", "AAA"}
	weights := []float64{0.4, 0.6}
	means := []float64{0.0004, 0.0006}
	cov, _ := linalg.NewMatrix(2, 2, []float64{
		0.0009, 0.0002,
		0.0002, 0.0004,
	})

	volRes, err := risk.DecomposeVolatility(tickers, weights, cov, 252)
	if err != nil {
		t.Fatalf("DecomposeVolatility err: %v", err)
	}
	if volRes.VolSumDelta > 1e-12 {
		t.Fatalf("Euler vol sum delta too large: %g", volRes.VolSumDelta)
	}
	if volRes.Contributions[0].Ticker != "AAA" || volRes.Contributions[1].Ticker != "BBB" {
		t.Fatalf("contributions not sorted: %+v", volRes.Contributions)
	}

	varRes, err := risk.DecomposeParametricVaR(tickers, weights, means, cov, 0.95, 10, 100_000)
	if err != nil {
		t.Fatalf("DecomposeParametricVaR err: %v", err)
	}
	if !varRes.HasVaRAttribution || varRes.VaRSumDelta > 1e-9 {
		t.Fatalf("Euler VaR sum delta too large: %g", varRes.VaRSumDelta)
	}
	if len(varRes.Assumptions) < 3 {
		t.Fatalf("expected distribution & linearity assumptions, got %+v", varRes.Assumptions)
	}
	if !hasWarning(varRes.Warnings, "SQRT_TIME_SCALING_CAVEAT") {
		t.Fatalf("expected SQRT_TIME_SCALING_CAVEAT warning for horizon=10")
	}

	// Zero portfolio variance => ErrZeroVariance.
	zeroCov, _ := linalg.Zeros(2, 2)
	if _, err := risk.DecomposeVolatility(tickers, weights, zeroCov, 252); !errors.Is(err, risk.ErrZeroVariance) {
		t.Fatalf("zero cov vol err = %v, want ErrZeroVariance", err)
	}
	if _, err := risk.DecomposeParametricVaR(tickers, weights, means, zeroCov, 0.95, 1, 1000); !errors.Is(err, risk.ErrZeroVariance) {
		t.Fatalf("zero cov VaR err = %v, want ErrZeroVariance", err)
	}
}

func TestHistoricalFactorAndReverseStress(t *testing.T) {
	// Historical replay.
	rets := map[string]risk.ReturnSeries{
		"AAA": makeReturns(risk.ReturnSimple, []struct {
			date string
			val  float64
		}{
			{"2025-01-02", -0.10},
			{"2025-01-03", -0.05},
			{"2025-01-06", 0.02}, // outside window
		}),
		"BBB": makeReturns(risk.ReturnSimple, []struct {
			date string
			val  float64
		}{
			{"2025-01-02", -0.20},
			{"2025-01-03", 0.00},
			{"2025-01-06", 0.01},
		}),
	}
	hRes, err := risk.RunHistoricalStress("crash", []string{"AAA", "BBB"}, []float64{0.5, 0.5}, rets, "2025-01-02", "2025-01-03", 1000)
	if err != nil {
		t.Fatalf("RunHistoricalStress err: %v", err)
	}
	// Day 1: -0.15, Day 2: -0.025 => equity = 0.85 * 0.975 = 0.82875, loss = 0.17125.
	wantCum := 0.85*0.975 - 1.0
	if !approxEq(hRes.CumulativeReturn, wantCum, 1e-12) || !approxEq(hRes.EstimatedLoss, -wantCum, 1e-12) {
		t.Fatalf("historical stress got cum=%g loss=%g, want (%g, %g)", hRes.CumulativeReturn, hRes.EstimatedLoss, wantCum, -wantCum)
	}
	if hRes.WeightBasis != "current_weights" || hRes.Note != risk.StressCaveat {
		t.Fatalf("missing weight basis or stress caveat: %+v", hRes)
	}

	// Factor stress with percent & bps units + unmapped asset warning.
	fRes, err := risk.RunFactorStress(
		"macro_shock",
		[]string{"AAA", "CCC"},
		[]float64{0.6, 0.4},
		[]risk.FactorShock{
			{Factor: "equity", Value: -20, Unit: risk.ShockPercent},
			{Factor: "rates", Value: 300, Unit: risk.ShockBps},
		},
		map[string]map[string]float64{
			"AAA": {"equity": 1.2, "rates": -0.5},
		},
		"ols_2y_daily",
		10000,
	)
	if err != nil {
		t.Fatalf("RunFactorStress err: %v", err)
	}
	// AAA impact = 1.2*(-0.20) + (-0.5)*(0.03) = -0.24 - 0.015 = -0.255.
	// CCC unmapped => 0. Portfolio return = 0.6*(-0.255) = -0.153.
	if !approxEq(fRes.PortfolioReturn, -0.153, 1e-12) || !approxEq(fRes.PortfolioLoss, 0.153, 1e-12) {
		t.Fatalf("factor stress got ret=%g loss=%g, want (-0.153, 0.153)", fRes.PortfolioReturn, fRes.PortfolioLoss)
	}
	if fRes.BetaSource != "ols_2y_daily" || !hasWarning(fRes.Warnings, "FACTOR_BETA_MISSING") {
		t.Fatalf("expected beta source and missing beta warning: %+v", fRes)
	}

	// Reverse stress: aggSens = 0.6*1.2 + 0.4*0.8 = 1.04; targetLoss = 0.208 => shock = -0.20.
	rRes, err := risk.RunReverseStress([]string{"AAA", "BBB"}, []float64{0.6, 0.4}, []float64{1.2, 0.8}, 0.208, 0.50, 1e-9)
	if err != nil {
		t.Fatalf("RunReverseStress err: %v", err)
	}
	if !rRes.Found || !approxEq(rRes.ShockScalar, -0.20, 1e-12) || rRes.Residual > 1e-12 {
		t.Fatalf("unexpected reverse stress result: %+v", rRes)
	}

	// Unreachable target (exceeds maxAbsShock).
	if _, err := risk.RunReverseStress([]string{"AAA", "BBB"}, []float64{0.6, 0.4}, []float64{1.2, 0.8}, 0.80, 0.50, 1e-9); !errors.Is(err, risk.ErrUnreachableTarget) {
		t.Fatalf("unreachable target err = %v, want ErrUnreachableTarget", err)
	}
	// Unreachable target (zero sensitivity).
	if _, err := risk.RunReverseStress([]string{"AAA"}, []float64{1.0}, []float64{0.0}, 0.10, 0.50, 1e-9); !errors.Is(err, risk.ErrUnreachableTarget) {
		t.Fatalf("zero sensitivity err = %v, want ErrUnreachableTarget", err)
	}
}
