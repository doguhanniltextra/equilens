// Copyright 2026 doguhanniltextra
// SPDX-License-Identifier: Apache-2.0

package risk_test

import (
	"fmt"
	"math"
	"testing"
	"time"

	"github.com/equilens/equilens/internal/fin"
	"github.com/equilens/equilens/internal/mathx/dist"
	"github.com/equilens/equilens/internal/mathx/rng"
	"github.com/equilens/equilens/internal/risk"
)

func seqDates(n int) []fin.Date {
	start := time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC)
	out := make([]fin.Date, n)
	for i := 0; i < n; i++ {
		out[i] = fin.Date(start.AddDate(0, 0, i).Format("2006-01-02"))
	}
	return out
}

func makeBacktestArrays(n int, exceptionIdx map[int]bool) ([]fin.Date, []float64, []float64) {
	dates := seqDates(n)
	rets := make([]float64, n)
	vars := make([]float64, n)
	for i := 0; i < n; i++ {
		vars[i] = 0.02
		if exceptionIdx[i] {
			rets[i] = -0.05 // loss 0.05 > VaR 0.02
		} else {
			rets[i] = 0.00
		}
	}
	return dates, rets, vars
}

func TestKupiecPOFReferenceAndBoundaries(t *testing.T) {
	// Boundary x = 0, T = 250, confidence = 0.99 (alpha = 0.01).
	// LR = -2 * 250 * ln(0.99) ≈ 5.02516792675
	dates, rets, vars := makeBacktestArrays(250, map[int]bool{})
	res0, err := risk.EvaluateVaRBacktest(dates, rets, vars, 0.99)
	if err != nil {
		t.Fatalf("x=0 err: %v", err)
	}
	wantLR0 := -2.0 * 250.0 * math.Log(0.99)
	if !approxEq(res0.Kupiec.LR, wantLR0, 1e-10) {
		t.Fatalf("x=0 LR = %g, want %g", res0.Kupiec.LR, wantLR0)
	}
	if res0.Zone != risk.ZoneGreen {
		t.Fatalf("x=0 zone = %s, want green", res0.Zone)
	}
	if res0.ChristoffersenInd.LR != 0 || res0.ChristoffersenInd.PValue != 1 {
		t.Fatalf("x=0 ind = %+v, want LR=0 P=1", res0.ChristoffersenInd)
	}

	// Boundary x = T = 10, confidence = 0.95 (alpha = 0.05).
	allExc := make(map[int]bool)
	for i := 0; i < 10; i++ {
		allExc[i] = true
	}
	datesT, retsT, varsT := makeBacktestArrays(10, allExc)
	resT, err := risk.EvaluateVaRBacktest(datesT, retsT, varsT, 0.95)
	if err != nil {
		t.Fatalf("x=T err: %v", err)
	}
	wantLRT := -2.0 * 10.0 * math.Log(0.05)
	if !approxEq(resT.Kupiec.LR, wantLRT, 1e-10) {
		t.Fatalf("x=T LR = %g, want %g", resT.Kupiec.LR, wantLRT)
	}
	if !resT.Kupiec.Reject5Pct || resT.Zone != risk.ZoneRed {
		t.Fatalf("x=T expected reject & red zone, got %+v zone=%s", resT.Kupiec, resT.Zone)
	}

	// Exact Basel 1996 traffic-light cutoffs at T=250, 99%.
	cases := []struct {
		x    int
		want risk.TrafficLightZone
	}{
		{4, risk.ZoneGreen},
		{5, risk.ZoneYellow},
		{9, risk.ZoneYellow},
		{10, risk.ZoneRed},
	}
	for _, tc := range cases {
		exc := make(map[int]bool)
		for i := 0; i < tc.x; i++ {
			exc[i*10] = true
		}
		d, r, v := makeBacktestArrays(250, exc)
		got, err := risk.EvaluateVaRBacktest(d, r, v, 0.99)
		if err != nil {
			t.Fatalf("x=%d err: %v", tc.x, err)
		}
		if got.Zone != tc.want {
			t.Fatalf("x=%d zone = %s, want %s (cumProb=%g)", tc.x, got.Zone, tc.want, got.ZoneCumProb)
		}
	}
}

func TestChristoffersenIndependenceClustering(t *testing.T) {
	// Deliberately clustered exceptions: 10 consecutive exceptions out of 100.
	exc := make(map[int]bool)
	for i := 20; i < 30; i++ {
		exc[i] = true
	}
	dates, rets, vars := makeBacktestArrays(100, exc)
	res, err := risk.EvaluateVaRBacktest(dates, rets, vars, 0.95)
	if err != nil {
		t.Fatalf("clustered err: %v", err)
	}
	if !res.ChristoffersenInd.Reject5Pct || res.ChristoffersenInd.LR <= 10 {
		t.Fatalf("expected strong rejection of independence for clustered exceptions, got %+v", res.ChristoffersenInd)
	}
	if !approxEq(res.ConditionalCoverage.LR, res.Kupiec.LR+res.ChristoffersenInd.LR, 1e-12) {
		t.Fatalf("CC LR mismatch: %g != %g + %g", res.ConditionalCoverage.LR, res.Kupiec.LR, res.ChristoffersenInd.LR)
	}
	if !hasWarning(res.Warnings, "BACKTEST_LOW_SAMPLE_POWER") {
		t.Fatalf("expected BACKTEST_LOW_SAMPLE_POWER warning for T=100")
	}
}

func TestRollingVaRBacktestNoLookahead(t *testing.T) {
	dates := seqDates(12)
	pts := make([]risk.ReturnPoint, len(dates))
	for i, d := range dates {
		// Encode index as a unique value so we can prove future values are never passed.
		pts[i] = risk.ReturnPoint{Date: d, Value: float64(i + 1)}
	}
	series := risk.ReturnSeries{Kind: risk.ReturnSimple, Points: pts}

	window := 5
	step := 0
	_, err := risk.RollingVaRBacktest(series, window, 0.95, func(hist []float64, _ float64) (float64, error) {
		if len(hist) != window {
			return 0, fmt.Errorf("got len=%d, want %d", len(hist), window)
		}
		// Strictly prior values must be [step+1 .. step+window]; future value step+window+1 must NOT appear.
		for j, v := range hist {
			want := float64(step + j + 1)
			if v != want {
				return 0, fmt.Errorf("lookahead/order error at step=%d j=%d: got %g, want %g", step, j, v, want)
			}
		}
		// Mutate hist to ensure caller's slice copy protects subsequent windows.
		hist[0] = -9999
		step++
		return 0.01, nil
	})
	if err != nil {
		t.Fatalf("RollingVaRBacktest no-lookahead err: %v", err)
	}
	if step != len(dates)-window {
		t.Fatalf("estimator called %d times, want %d", step, len(dates)-window)
	}
}

func TestRollingBacktestCalibratedVsMisspecified(t *testing.T) {
	// Generate 400 i.i.d. N(0, 0.02^2) returns with a fixed seed.
	stream := rng.NewStream(12345)
	dates := seqDates(400)
	pts := make([]risk.ReturnPoint, len(dates))
	for i, d := range dates {
		pts[i] = risk.ReturnPoint{Date: d, Value: 0.02 * stream.NormFloat64()}
	}
	series := risk.ReturnSeries{Kind: risk.ReturnSimple, Points: pts}

	// Calibrated parametric normal VaR at 95% should not be rejected at 5%.
	good, err := risk.RollingVaRBacktest(series, 100, 0.95, risk.ParametricNormalVaREstimator)
	if err != nil {
		t.Fatalf("calibrated backtest err: %v", err)
	}
	if good.Kupiec.Reject5Pct {
		t.Fatalf("calibrated model unexpectedly rejected: x=%d/%d expected=%g p=%g", good.Exceptions, good.Observations, good.ExpectedExceptions, good.Kupiec.PValue)
	}

	// Deliberately understated VaR (half of true quantile) must be rejected.
	norm, _ := dist.NewNormal(0, 1)
	z95, _ := norm.InvCDF(0.05)
	understated := 0.5 * (-z95 * 0.02)
	bad, err := risk.RollingVaRBacktest(series, 100, 0.95, func(_ []float64, _ float64) (float64, error) {
		return understated, nil
	})
	if err != nil {
		t.Fatalf("misspecified backtest err: %v", err)
	}
	if !bad.Kupiec.Reject5Pct || bad.Zone != risk.ZoneRed {
		t.Fatalf("misspecified model should be rejected/red: x=%d/%d p=%g zone=%s", bad.Exceptions, bad.Observations, bad.Kupiec.PValue, bad.Zone)
	}
}
