// Copyright 2026 doguhanniltextra
// SPDX-License-Identifier: Apache-2.0

package risk_test

import (
	"errors"
	"math"
	"testing"

	"github.com/equilens/equilens/internal/mathx/dist"
	"github.com/equilens/equilens/internal/mathx/linalg"
	"github.com/equilens/equilens/internal/risk"
)

func TestBacktestEstimators(t *testing.T) {
	// Deterministic synthetic return sample with slight negative skew.
	history := []float64{
		-0.032, 0.011, -0.008, 0.014, 0.006, -0.019, 0.009, 0.004,
		-0.025, 0.012, -0.005, 0.007, 0.015, -0.011, 0.003, -0.002,
		0.008, -0.041, 0.013, 0.005, -0.007, 0.010, -0.014, 0.002,
	}

	histVaR, err := risk.HistoricalVaREstimator(history, 0.95)
	if err != nil {
		t.Fatalf("HistoricalVaREstimator err: %v", err)
	}
	if histVaR <= 0 {
		t.Fatalf("expected positive HistoricalVaR, got %g", histVaR)
	}

	ewmaVaR, err := risk.EWMAVaREstimator(history, 0.95)
	if err != nil {
		t.Fatalf("EWMAVaREstimator err: %v", err)
	}
	ewmaRes, err := risk.EWMAVolatility(history, risk.DefaultEWMAOptions())
	if err != nil {
		t.Fatalf("EWMAVolatility err: %v", err)
	}
	norm, _ := dist.NewNormal(0, 1)
	z, _ := norm.InvCDF(0.05)
	wantEWMA := -z * ewmaRes.FinalDailyVol
	if math.Abs(ewmaVaR-wantEWMA) > 1e-12 {
		t.Fatalf("EWMAVaR = %g, want %g", ewmaVaR, wantEWMA)
	}

	if _, err := risk.EWMAVaREstimator(history, 1.5); !errors.Is(err, risk.ErrInvalidInput) {
		t.Fatalf("expected ErrInvalidInput for invalid confidence, got %v", err)
	}

	cfVaR, err := risk.CornishFisherVaREstimator(history, 0.95)
	if err != nil {
		t.Fatalf("CornishFisherVaREstimator err: %v", err)
	}
	if cfVaR <= 0 || math.IsNaN(cfVaR) || math.IsInf(cfVaR, 0) {
		t.Fatalf("unexpected CornishFisherVaR: %g", cfVaR)
	}
}

func TestHistoricalStressMaxDrawdown(t *testing.T) {
	rets := map[string]risk.ReturnSeries{
		"AAA": {
			Kind: risk.ReturnSimple,
			Points: []risk.ReturnPoint{
				{Date: "2025-01-01", Value: 0.10},  // equity 1.10 (peak)
				{Date: "2025-01-02", Value: -0.20}, // equity 0.88 (dd = 0.20)
				{Date: "2025-01-03", Value: 0.25},  // equity 1.10 (recovered, cum ret = +0.10)
			},
		},
	}
	res, err := risk.RunHistoricalStress("whipsaw", []string{"AAA"}, []float64{1.0}, rets, "2025-01-01", "2025-01-03", 1000)
	if err != nil {
		t.Fatalf("RunHistoricalStress err: %v", err)
	}
	// Peak was 1.10, trough was 0.88 -> max drawdown = (1.10 - 0.88) / 1.10 = 0.20.
	if math.Abs(res.MaxDrawdown-0.20) > 1e-12 {
		t.Fatalf("MaxDrawdown = %g, want 0.20", res.MaxDrawdown)
	}
	if math.Abs(res.CumulativeReturn-0.10) > 1e-12 {
		t.Fatalf("CumulativeReturn = %g, want 0.10", res.CumulativeReturn)
	}
}

func TestDecomposeParametricES(t *testing.T) {
	tickers := []string{"BBB", "AAA"}
	weights := []float64{0.4, 0.6}
	means := []float64{0.0005, 0.0002}
	cov, err := linalg.NewMatrix(2, 2, []float64{
		0.0004, 0.0001,
		0.0001, 0.0009,
	})
	if err != nil {
		t.Fatalf("NewMatrix err: %v", err)
	}

	esRes, err := risk.DecomposeParametricES(tickers, weights, means, cov, 0.95, 10, 100_000)
	if err != nil {
		t.Fatalf("DecomposeParametricES err: %v", err)
	}
	if !esRes.HasESAttribution {
		t.Fatal("expected HasESAttribution=true")
	}
	if esRes.ESSumDelta > 1e-9 {
		t.Fatalf("Euler ES sum delta too large: %g", esRes.ESSumDelta)
	}

	// ES must exceed VaR for normal distribution at same confidence/horizon.
	varRes, err := risk.DecomposeParametricVaR(tickers, weights, means, cov, 0.95, 10, 100_000)
	if err != nil {
		t.Fatalf("DecomposeParametricVaR err: %v", err)
	}
	if esRes.PortfolioES <= varRes.PortfolioVaR {
		t.Fatalf("expected PortfolioES (%g) > PortfolioVaR (%g)", esRes.PortfolioES, varRes.PortfolioVaR)
	}

	// Zero variance should return ErrZeroVariance.
	zeroCov, _ := linalg.Zeros(2, 2)
	if _, err := risk.DecomposeParametricES(tickers, weights, means, zeroCov, 0.95, 1, 1000); !errors.Is(err, risk.ErrZeroVariance) {
		t.Fatalf("expected ErrZeroVariance, got %v", err)
	}
}
