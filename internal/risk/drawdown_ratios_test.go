// Copyright 2026 doguhanniltextra
// SPDX-License-Identifier: Apache-2.0

package risk_test

import (
	"math"
	"testing"

	"github.com/equilens/equilens/internal/fin"
	"github.com/equilens/equilens/internal/risk"
)

func TestDrawdownEpisodesAndTieBreaking(t *testing.T) {
	// Equity curve:
	// idx 0: 100 (peak 100)
	// idx 1:  90 (DD 10%)  -- episode 1 starts at idx 0, trough idx 1
	// idx 2: 100 (recovered at idx 2, dur=2, p2t=1, rec=1)
	// idx 3: 110 (new peak 110)
	// idx 4:  99 (DD 10%)  -- episode 2 starts at idx 3, trough idx 4
	// idx 5: 105 (DD ~4.5%)
	// idx 6: 110 (recovered at idx 6, dur=3, p2t=1, rec=2)
	// idx 7:  88 (DD 20%)  -- episode 3 unrecovered, starts at idx 6, trough idx 7, dur=1
	dates := []fin.Date{
		"2025-01-01", "2025-01-02", "2025-01-03", "2025-01-06",
		"2025-01-07", "2025-01-08", "2025-01-09", "2025-01-10",
	}
	values := []float64{100, 90, 100, 110, 99, 105, 110, 88}

	res, err := risk.ComputeDrawdownFromValues(dates, values, 0)
	if err != nil {
		t.Fatalf("ComputeDrawdownFromValues err: %v", err)
	}
	if !approxEq(res.MaxDrawdown, 0.20, 1e-12) {
		t.Fatalf("MaxDrawdown = %g, want 0.20", res.MaxDrawdown)
	}
	if res.MaxDrawdownDurationBars != 3 {
		t.Fatalf("MaxDrawdownDurationBars = %d, want 3", res.MaxDrawdownDurationBars)
	}
	if res.LongestRecoveryBars != 2 {
		t.Fatalf("LongestRecoveryBars = %d, want 2", res.LongestRecoveryBars)
	}
	if len(res.Episodes) != 3 {
		t.Fatalf("got %d episodes, want 3", len(res.Episodes))
	}

	// Deterministic order:
	// [0]: ep3 (DD=0.20, unrecovered)
	// [1]: ep2 (DD=0.10, dur=3)  -- tie broken by DurationBars desc over ep1 (dur=2)
	// [2]: ep1 (DD=0.10, dur=2)
	ep0 := res.Episodes[0]
	if ep0.Recovered || ep0.RecoveryDate != "" || ep0.RecoveryBars != 0 || ep0.StartDate != "2025-01-09" || ep0.TroughDate != "2025-01-10" || ep0.DurationBars != 1 {
		t.Fatalf("unexpected ep0: %+v", ep0)
	}
	ep1 := res.Episodes[1]
	if !ep1.Recovered || ep1.DurationBars != 3 || ep1.PeakToTroughBars != 1 || ep1.RecoveryBars != 2 || ep1.StartDate != "2025-01-06" || ep1.RecoveryDate != "2025-01-09" {
		t.Fatalf("unexpected ep1: %+v", ep1)
	}
	ep2 := res.Episodes[2]
	if !ep2.Recovered || ep2.DurationBars != 2 || ep2.StartDate != "2025-01-01" || ep2.RecoveryDate != "2025-01-03" {
		t.Fatalf("unexpected ep2: %+v", ep2)
	}

	// Top-N truncation.
	top2, err := risk.ComputeDrawdownFromValues(dates, values, 2)
	if err != nil {
		t.Fatalf("topN=2 err: %v", err)
	}
	if len(top2.Episodes) != 2 {
		t.Fatalf("top2 len = %d, want 2", len(top2.Episodes))
	}
}

func TestPerformanceRatiosHandCalculated(t *testing.T) {
	// Monthly simple returns (PeriodsPerYear = 12):
	// port:  [0.02, -0.01, 0.03, 0.00]
	// bench: [0.01, -0.02, 0.02, 0.01]
	// rf:    constant 0.00
	port := makeReturns(risk.ReturnSimple, []struct {
		date string
		val  float64
	}{
		{"2025-01-31", 0.02},
		{"2025-02-28", -0.01},
		{"2025-03-31", 0.03},
		{"2025-04-30", 0.00},
	})
	bench := makeReturns(risk.ReturnSimple, []struct {
		date string
		val  float64
	}{
		{"2025-01-31", 0.01},
		{"2025-02-28", -0.02},
		{"2025-03-31", 0.02},
		{"2025-04-30", 0.01},
	})

	res, err := risk.ComputePerformanceRatios(port, risk.RatiosConfig{
		PeriodsPerYear:   12,
		ConstantRiskFree: 0,
		DownsideTarget:   0,
		Benchmark:        &bench,
	})
	if err != nil {
		t.Fatalf("ComputePerformanceRatios err: %v", err)
	}

	// Mean = 0.01 => annReturn = 0.12.
	if !approxEq(res.AnnualizedReturn, 0.12, 1e-12) {
		t.Fatalf("AnnualizedReturn = %g, want 0.12", res.AnnualizedReturn)
	}
	// Sample variance = ((0.01)^2 + (-0.02)^2 + (0.02)^2 + (-0.01)^2) / 3 = 0.001 / 3.
	wantSD := math.Sqrt(0.001 / 3.0)
	wantAnnVol := wantSD * math.Sqrt(12)
	if !approxEq(res.AnnualizedVolatility, wantAnnVol, 1e-12) {
		t.Fatalf("AnnualizedVolatility = %g, want %g", res.AnnualizedVolatility, wantAnnVol)
	}
	if !res.Sharpe.Available || !approxEq(res.Sharpe.Value, 0.12/wantAnnVol, 1e-12) {
		t.Fatalf("Sharpe = %+v, want %g", res.Sharpe, 0.12/wantAnnVol)
	}
	// Downside dev (target=0): only -0.01 => sqrt(0.0001 / 4) = 0.005.
	wantSortino := 0.12 / (0.005 * math.Sqrt(12))
	if !res.Sortino.Available || !approxEq(res.Sortino.Value, wantSortino, 1e-12) {
		t.Fatalf("Sortino = %+v, want %g", res.Sortino, wantSortino)
	}
	// MaxDD: 1.02 -> 1.0098 => DD = 0.01; CAGR = (1.02*0.99*1.03*1.00)^(12/4) - 1.
	wantCAGR := math.Pow(1.02*0.99*1.03, 3.0) - 1.0
	if !res.Calmar.Available || !approxEq(res.Calmar.Value, wantCAGR/0.01, 1e-12) {
		t.Fatalf("Calmar = %+v, want %g", res.Calmar, wantCAGR/0.01)
	}
	// Active returns: [0.01, 0.01, 0.01, -0.01], mean = 0.005, sample var = (3*0.005^2 + 0.015^2)/3 = 0.0001.
	wantTE := 0.01 * math.Sqrt(12)
	if !res.TrackingError.Available || !approxEq(res.TrackingError.Value, wantTE, 1e-12) {
		t.Fatalf("TrackingError = %+v, want %g", res.TrackingError, wantTE)
	}
	wantIR := (0.005 * 12) / wantTE
	if !res.InformationRatio.Available || !approxEq(res.InformationRatio.Value, wantIR, 1e-12) {
		t.Fatalf("InformationRatio = %+v, want %g", res.InformationRatio, wantIR)
	}
	if !res.Beta.Available || !res.Treynor.Available {
		t.Fatalf("expected Beta and Treynor available: beta=%+v treynor=%+v", res.Beta, res.Treynor)
	}
}

func TestPerformanceRatiosZeroDenominatorsAndForwardFillRF(t *testing.T) {
	// Constant positive series => zero vol, zero downside, zero MaxDD, no benchmark.
	constPort := makeReturns(risk.ReturnSimple, []struct {
		date string
		val  float64
	}{
		{"2025-01-31", 0.01},
		{"2025-02-28", 0.01},
		{"2025-03-31", 0.01},
	})
	res, err := risk.ComputePerformanceRatios(constPort, risk.RatiosConfig{
		PeriodsPerYear:   12,
		ConstantRiskFree: 0,
	})
	if err != nil {
		t.Fatalf("ComputePerformanceRatios constant err: %v", err)
	}
	if res.Sharpe.Available || res.Sortino.Available || res.Calmar.Available || res.Treynor.Available || res.TrackingError.Available || res.InformationRatio.Available {
		t.Fatalf("expected all zero-denom/missing-bench ratios unavailable: %+v", res)
	}
	if !hasWarning(res.Warnings, "BENCHMARK_MISSING") {
		t.Fatalf("expected BENCHMARK_MISSING warning, got %+v", res.Warnings)
	}

	// Time-series risk-free with forward-fill diagnostic.
	rf := makeReturns(risk.ReturnSimple, []struct {
		date string
		val  float64
	}{
		{"2025-01-31", 0.002},
		{"2025-03-31", 0.004},
	})
	port := makeReturns(risk.ReturnSimple, []struct {
		date string
		val  float64
	}{
		{"2025-01-31", 0.02},
		{"2025-02-28", -0.01},
		{"2025-03-31", 0.03},
	})
	rfRes, err := risk.ComputePerformanceRatios(port, risk.RatiosConfig{
		PeriodsPerYear: 12,
		RiskFreeSeries: &rf,
		AlignPolicy:    risk.AlignForwardFill,
	})
	if err != nil {
		t.Fatalf("RF forward-fill err: %v", err)
	}
	if rfRes.Observations != 3 {
		t.Fatalf("Observations = %d, want 3", rfRes.Observations)
	}
	if !hasWarning(rfRes.Warnings, "SERIES_FORWARD_FILLED") {
		t.Fatalf("expected SERIES_FORWARD_FILLED warning, got %+v", rfRes.Warnings)
	}
}
