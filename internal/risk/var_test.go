// Copyright 2026 doguhanniltextra
// SPDX-License-Identifier: Apache-2.0

package risk_test

import (
	"context"
	"errors"
	"math"
	"testing"

	"github.com/equilens/equilens/internal/config"
	"github.com/equilens/equilens/internal/fin"
	"github.com/equilens/equilens/internal/mathx/dist"
	"github.com/equilens/equilens/internal/mathx/linalg"
	"github.com/equilens/equilens/internal/risk"
)

func hasWarning(warnings []fin.Warning, code string) bool {
	for _, w := range warnings {
		if w.Code == code {
			return true
		}
	}
	return false
}

func TestOverlappingHorizonReturns(t *testing.T) {
	simple := makeReturns(risk.ReturnSimple, []struct {
		date string
		val  float64
	}{
		{"2025-01-02", 0.10},
		{"2025-01-03", -0.10},
		{"2025-01-06", 0.20},
	})
	got, err := risk.OverlappingHorizonReturns(simple, 2)
	if err != nil {
		t.Fatalf("OverlappingHorizonReturns err: %v", err)
	}
	if len(got) != 2 {
		t.Fatalf("len = %d, want 2", len(got))
	}
	if !approxEq(got[0], 1.1*0.9-1.0, 1e-12) || !approxEq(got[1], 0.9*1.2-1.0, 1e-12) {
		t.Fatalf("got = %v, want [-0.01, 0.08]", got)
	}
}

func TestHistoricalVaRES(t *testing.T) {
	// 10 returns: -0.10, -0.08, -0.05, -0.02, 0, 0.01, 0.02, 0.03, 0.04, 0.05
	vals := []float64{-0.10, -0.08, -0.05, -0.02, 0.0, 0.01, 0.02, 0.03, 0.04, 0.05}
	pts := make([]risk.ReturnPoint, len(vals))
	dates := []string{
		"2025-01-02", "2025-01-03", "2025-01-06", "2025-01-07", "2025-01-08",
		"2025-01-09", "2025-01-10", "2025-01-13", "2025-01-14", "2025-01-15",
	}
	for i := range vals {
		pts[i] = risk.ReturnPoint{Date: fin.Date(dates[i]), Value: vals[i]}
	}
	series := risk.ReturnSeries{Kind: risk.ReturnSimple, Points: pts}

	// Pass unsorted confidences to confirm sorted output.
	res, err := risk.HistoricalVaRES(series, []float64{0.99, 0.95}, 1, 1000)
	if err != nil {
		t.Fatalf("HistoricalVaRES err: %v", err)
	}
	if res.Points[0].Confidence != 0.95 || res.Points[1].Confidence != 0.99 {
		t.Fatalf("confidences not sorted: %+v", res.Points)
	}
	// Monotonicity & ES >= VaR invariants.
	if res.Points[1].VaR < res.Points[0].VaR {
		t.Fatalf("VaR not monotone: %g < %g", res.Points[1].VaR, res.Points[0].VaR)
	}
	for _, p := range res.Points {
		if !p.HasES || p.ES < p.VaR {
			t.Fatalf("ES >= VaR violated: %+v", p)
		}
		if !approxEq(p.VaRMonetary, p.VaR*1000, 1e-12) || !approxEq(p.ESMonetary, p.ES*1000, 1e-12) {
			t.Fatalf("monetary scaling mismatch: %+v", p)
		}
	}

	// Multi-day historical uses overlapping windows and warns.
	hRes, err := risk.HistoricalVaRES(series, []float64{0.95}, 3, 1000)
	if err != nil {
		t.Fatalf("HistoricalVaRES(h=3) err: %v", err)
	}
	if hRes.Observations != 8 {
		t.Fatalf("overlapping observations = %d, want 8", hRes.Observations)
	}
	if !hasWarning(hRes.Warnings, "HISTORICAL_OVERLAPPING_WINDOWS") {
		t.Fatalf("expected HISTORICAL_OVERLAPPING_WINDOWS warning, got %+v", hRes.Warnings)
	}
}

func TestParametricNormalVaRESClosedForm(t *testing.T) {
	mu := 0.0005
	sd := 0.02
	horizon := 10
	res, err := risk.ParametricNormalVaRESFromParams(mu, sd, []float64{0.99, 0.95}, horizon, 10000, 252)
	if err != nil {
		t.Fatalf("ParametricNormalVaRESFromParams err: %v", err)
	}
	if !hasWarning(res.Warnings, "SQRT_TIME_SCALING_CAVEAT") {
		t.Fatalf("expected SQRT_TIME_SCALING_CAVEAT warning, got %+v", res.Warnings)
	}

	norm, _ := dist.NewNormal(0, 1)
	muH := mu * float64(horizon)
	sigH := sd * math.Sqrt(float64(horizon))
	for _, p := range res.Points {
		z, _ := norm.InvCDF(p.Alpha)
		phi, _ := norm.PDF(z)
		wantVaR := -(muH + z*sigH)
		wantES := -muH + sigH*(phi/p.Alpha)
		if !approxEq(p.VaR, wantVaR, 1e-12) || !approxEq(p.ES, wantES, 1e-12) {
			t.Fatalf("conf=%g got (VaR=%g, ES=%g) want (%g, %g)", p.Confidence, p.VaR, p.ES, wantVaR, wantES)
		}
		if p.ES < p.VaR {
			t.Fatalf("ES < VaR at conf=%g", p.Confidence)
		}
	}
	if res.Points[1].VaR <= res.Points[0].VaR {
		t.Fatalf("parametric VaR not strictly increasing with confidence")
	}
}

func TestCornishFisherVaRES(t *testing.T) {
	// Near-symmetric sample.
	rets := []float64{-0.03, -0.02, -0.01, -0.005, 0.0, 0.005, 0.01, 0.02, 0.03}
	cf, err := risk.CornishFisherVaRES(rets, []float64{0.95, 0.99}, 1, 1000)
	if err != nil {
		t.Fatalf("CornishFisherVaRES err: %v", err)
	}
	for _, p := range cf.Points {
		if p.HasES {
			t.Fatalf("expected HasES=false for Cornish-Fisher")
		}
	}
	if !hasWarning(cf.Warnings, "CORNISH_FISHER_ES_UNAVAILABLE") {
		t.Fatalf("expected CORNISH_FISHER_ES_UNAVAILABLE warning")
	}

	// Constant series => ErrZeroVariance.
	if _, err := risk.CornishFisherVaRES([]float64{0.01, 0.01, 0.01, 0.01}, []float64{0.95}, 1, 1000); !errors.Is(err, risk.ErrZeroVariance) {
		t.Fatalf("constant CF err = %v, want ErrZeroVariance", err)
	}
}

func TestMonteCarloVaRESDeterminismAndCancellation(t *testing.T) {
	cov, err := linalg.NewMatrix(2, 2, []float64{
		0.0004, 0.0001,
		0.0001, 0.0009,
	})
	if err != nil {
		t.Fatalf("NewMatrix err: %v", err)
	}
	baseCfg := risk.MonteCarloVaRESConfig{
		Means:          []float64{0.0005, 0.0003},
		Weights:        []float64{0.6, 0.4},
		Covariance:     cov,
		Simulations:    4096,
		HorizonDays:    1,
		Confidences:    []float64{0.99, 0.95},
		PortfolioValue: 100_000,
		Innovations:    config.InnovationNormal,
		Seed:           42,
		ChunkSize:      512,
	}

	cfg1 := baseCfg
	cfg1.Workers = 1
	res1, err := risk.MonteCarloVaRES(context.Background(), cfg1)
	if err != nil {
		t.Fatalf("MC workers=1 err: %v", err)
	}

	cfg4 := baseCfg
	cfg4.Workers = 4
	res4, err := risk.MonteCarloVaRES(context.Background(), cfg4)
	if err != nil {
		t.Fatalf("MC workers=4 err: %v", err)
	}

	for i := range res1.Points {
		if res1.Points[i].VaR != res4.Points[i].VaR || res1.Points[i].ES != res4.Points[i].ES {
			t.Fatalf("MC not deterministic across worker counts: w1=%+v w4=%+v", res1.Points[i], res4.Points[i])
		}
		if res1.Points[i].ES < res1.Points[i].VaR {
			t.Fatalf("MC ES < VaR: %+v", res1.Points[i])
		}
	}
	if res1.Points[1].VaR < res1.Points[0].VaR {
		t.Fatalf("MC VaR not monotone: %+v", res1.Points)
	}

	// Student-t fat tails should work and yield >= normal VaR at 99% typically.
	cfgT := baseCfg
	cfgT.Innovations = config.InnovationStudentT
	cfgT.DoF = 5
	cfgT.Workers = 2
	resT, err := risk.MonteCarloVaRES(context.Background(), cfgT)
	if err != nil {
		t.Fatalf("MC Student-t err: %v", err)
	}
	if resT.Points[1].ES < resT.Points[1].VaR {
		t.Fatalf("Student-t ES < VaR: %+v", resT.Points[1])
	}

	// PSD repair warning should fire on a slightly non-PSD matrix.
	badCov, _ := linalg.NewMatrix(2, 2, []float64{
		1.0, 1.2,
		1.2, 1.0,
	})
	cfgBad := baseCfg
	cfgBad.Covariance = badCov
	cfgBad.Simulations = 100
	cfgBad.ChunkSize = 50
	resBad, err := risk.MonteCarloVaRES(context.Background(), cfgBad)
	if err != nil {
		t.Fatalf("MC PSD repair err: %v", err)
	}
	if !hasWarning(resBad.Warnings, "COVARIANCE_PSD_REPAIRED") {
		t.Fatalf("expected COVARIANCE_PSD_REPAIRED warning, got %+v", resBad.Warnings)
	}

	// Cancelled context must stop immediately.
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := risk.MonteCarloVaRES(ctx, baseCfg); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled ctx err = %v, want context.Canceled", err)
	}
}
