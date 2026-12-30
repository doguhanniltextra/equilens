// Copyright 2026 doguhanniltextra
// SPDX-License-Identifier: Apache-2.0

package risk_test

import (
	"errors"
	"math"
	"testing"

	"github.com/equilens/equilens/internal/config"
	"github.com/equilens/equilens/internal/fin"
	"github.com/equilens/equilens/internal/mathx/dist"
	"github.com/equilens/equilens/internal/risk"
)

func approxEq(a, b, tol float64) bool {
	return math.Abs(a-b) <= tol
}

func makeBar(date string, open, high, low, closePrice, adjClose float64) fin.PricePoint {
	return fin.PricePoint{
		Date:     fin.Date(date),
		Open:     open,
		High:     high,
		Low:      low,
		Close:    closePrice,
		AdjClose: adjClose,
		Volume:   1000,
	}
}

func makeReturns(kind risk.ReturnKind, pairs []struct {
	date string
	val  float64
}) risk.ReturnSeries {
	pts := make([]risk.ReturnPoint, len(pairs))
	for i, p := range pairs {
		pts[i] = risk.ReturnPoint{Date: fin.Date(p.date), Value: p.val}
	}
	return risk.ReturnSeries{Kind: kind, Points: pts}
}

func TestComputeReturnsSimpleAndLog(t *testing.T) {
	// Intentionally unsorted to verify sorting.
	prices := fin.PriceSeries{
		makeBar("2025-01-03", 110, 112, 108, 110, 110),
		makeBar("2025-01-02", 100, 102, 99, 100, 100),
		makeBar("2025-01-06", 99, 101, 98, 99, 99),
	}

	simple, err := risk.ComputeReturns(prices, risk.ReturnSimple)
	if err != nil {
		t.Fatalf("ComputeReturns(simple) error: %v", err)
	}
	if len(simple.Points) != 2 {
		t.Fatalf("got %d points, want 2", len(simple.Points))
	}
	if simple.Points[0].Date != "2025-01-03" || !approxEq(simple.Points[0].Value, 0.10, 1e-12) {
		t.Fatalf("point[0] = %+v, want (2025-01-03, 0.10)", simple.Points[0])
	}
	if simple.Points[1].Date != "2025-01-06" || !approxEq(simple.Points[1].Value, -0.10, 1e-12) {
		t.Fatalf("point[1] = %+v, want (2025-01-06, -0.10)", simple.Points[1])
	}

	logRet, err := risk.ComputeReturns(prices, risk.ReturnLog)
	if err != nil {
		t.Fatalf("ComputeReturns(log) error: %v", err)
	}
	if !approxEq(logRet.Points[0].Value, math.Log(1.1), 1e-12) {
		t.Fatalf("log[0] = %g, want %g", logRet.Points[0].Value, math.Log(1.1))
	}
	if !approxEq(logRet.Points[1].Value, math.Log(0.9), 1e-12) {
		t.Fatalf("log[1] = %g, want %g", logRet.Points[1].Value, math.Log(0.9))
	}
}

func TestComputeReturnsEdgeCases(t *testing.T) {
	if _, err := risk.ComputeReturns(nil, risk.ReturnSimple); !errors.Is(err, risk.ErrInsufficientData) {
		t.Fatalf("empty series err = %v, want ErrInsufficientData", err)
	}
	single := fin.PriceSeries{makeBar("2025-01-02", 100, 101, 99, 100, 100)}
	if _, err := risk.ComputeReturns(single, risk.ReturnSimple); !errors.Is(err, risk.ErrInsufficientData) {
		t.Fatalf("single point err = %v, want ErrInsufficientData", err)
	}
	zeroPrice := fin.PriceSeries{
		makeBar("2025-01-02", 100, 101, 99, 100, 0),
		makeBar("2025-01-03", 100, 101, 99, 100, 100),
	}
	if _, err := risk.ComputeReturns(zeroPrice, risk.ReturnSimple); !errors.Is(err, risk.ErrInvalidPrice) {
		t.Fatalf("zero adj_close err = %v, want ErrInvalidPrice", err)
	}
	// Using raw Close succeeds explicitly when requested.
	if _, err := risk.ComputeReturns(zeroPrice, risk.ReturnSimple, risk.WithUseAdjClose(false)); err != nil {
		t.Fatalf("WithUseAdjClose(false) err = %v, want nil", err)
	}
	dup := fin.PriceSeries{
		makeBar("2025-01-02", 100, 101, 99, 100, 100),
		makeBar("2025-01-02", 101, 102, 100, 101, 101),
	}
	if _, err := risk.ComputeReturns(dup, risk.ReturnSimple); !errors.Is(err, fin.ErrInvalidValue) {
		t.Fatalf("duplicate date err = %v, want fin.ErrInvalidValue", err)
	}
}

func TestAggregateReturns(t *testing.T) {
	simple := makeReturns(risk.ReturnSimple, []struct {
		date string
		val  float64
	}{
		{"2025-01-02", 0.10},
		{"2025-01-03", -0.10},
		{"2025-01-06", 0.05},
		{"2025-01-07", 0.02},
		{"2025-01-08", 0.01}, // trailing partial dropped
	})
	agg, err := risk.AggregateReturns(simple, 2)
	if err != nil {
		t.Fatalf("AggregateReturns(simple) err: %v", err)
	}
	if len(agg.Points) != 2 {
		t.Fatalf("got %d blocks, want 2", len(agg.Points))
	}
	if agg.Points[0].Date != "2025-01-03" || !approxEq(agg.Points[0].Value, -0.01, 1e-12) {
		t.Fatalf("block[0] = %+v, want (2025-01-03, -0.01)", agg.Points[0])
	}
	if agg.Points[1].Date != "2025-01-07" || !approxEq(agg.Points[1].Value, 1.05*1.02-1.0, 1e-12) {
		t.Fatalf("block[1] = %+v, want (2025-01-07, %g)", agg.Points[1], 1.05*1.02-1.0)
	}
	if len(agg.Warnings) == 0 || agg.Warnings[0].Code != "RETURN_AGG_TRAILING_DROPPED" {
		t.Fatalf("expected trailing dropped warning, got %+v", agg.Warnings)
	}

	logSeries := makeReturns(risk.ReturnLog, []struct {
		date string
		val  float64
	}{
		{"2025-01-02", 0.01},
		{"2025-01-03", 0.02},
		{"2025-01-06", -0.03},
	})
	aggLog, err := risk.AggregateReturns(logSeries, 3)
	if err != nil {
		t.Fatalf("AggregateReturns(log) err: %v", err)
	}
	if len(aggLog.Points) != 1 || !approxEq(aggLog.Points[0].Value, 0.0, 1e-12) {
		t.Fatalf("aggLog = %+v, want [(2025-01-06, 0)]", aggLog.Points)
	}
}

func TestAlignPricesInnerAndForwardFill(t *testing.T) {
	a := fin.PriceSeries{
		makeBar("2025-01-01", 10, 10, 10, 10, 10),
		makeBar("2025-01-02", 11, 11, 11, 11, 11),
		makeBar("2025-01-03", 12, 12, 12, 12, 12),
		makeBar("2025-01-06", 13, 13, 13, 13, 13),
	}
	b := fin.PriceSeries{
		makeBar("2025-01-02", 20, 20, 20, 20, 20),
		makeBar("2025-01-06", 22, 22, 22, 22, 22),
	}

	inner, err := risk.AlignPrices(map[string]fin.PriceSeries{"BBB": b, "AAA": a}, risk.AlignInner)
	if err != nil {
		t.Fatalf("AlignPrices(inner) err: %v", err)
	}
	if len(inner.Dates) != 2 || inner.Dates[0] != "2025-01-02" || inner.Dates[1] != "2025-01-06" {
		t.Fatalf("inner dates = %v, want [2025-01-02 2025-01-06]", inner.Dates)
	}
	if inner.Assets[0] != "AAA" || inner.Assets[1] != "BBB" {
		t.Fatalf("assets not sorted: %v", inner.Assets)
	}

	ff, err := risk.AlignPrices(map[string]fin.PriceSeries{"BBB": b, "AAA": a}, risk.AlignForwardFill)
	if err != nil {
		t.Fatalf("AlignPrices(forward_fill) err: %v", err)
	}
	if len(ff.Dates) != 3 || ff.Dates[0] != "2025-01-02" || ff.Dates[1] != "2025-01-03" || ff.Dates[2] != "2025-01-06" {
		t.Fatalf("ff dates = %v, want [2025-01-02 2025-01-03 2025-01-06]", ff.Dates)
	}
	if len(ff.FillRecords) != 1 || ff.FillRecords[0].Asset != "BBB" || ff.FillRecords[0].Date != "2025-01-03" || ff.FillRecords[0].SourceDate != "2025-01-02" {
		t.Fatalf("unexpected fill records: %+v", ff.FillRecords)
	}
	if ff.Series["BBB"][1].AdjClose != 20 || ff.Series["BBB"][1].Volume != 0 {
		t.Fatalf("unexpected forward-filled bar: %+v", ff.Series["BBB"][1])
	}
	if len(ff.Warnings) != 2 {
		t.Fatalf("expected leading drop + forward fill warnings, got %+v", ff.Warnings)
	}
}

func TestVolatilityEstimators(t *testing.T) {
	// Constant series => 0 volatility.
	constRet := []float64{0.01, 0.01, 0.01, 0.01}
	hv, err := risk.HistoricalVolatility(constRet, 252)
	if err != nil {
		t.Fatalf("HistoricalVolatility constant err: %v", err)
	}
	if hv != 0 {
		t.Fatalf("got %g, want 0", hv)
	}

	// Known sample: [-0.02, 0.0, 0.02], sample var = 0.0008 / 2 = 0.0004, sd = 0.02.
	ret := []float64{-0.02, 0.0, 0.02}
	hv, err = risk.HistoricalVolatility(ret, 252)
	if err != nil {
		t.Fatalf("HistoricalVolatility err: %v", err)
	}
	wantHV := 0.02 * math.Sqrt(252)
	if !approxEq(hv, wantHV, 1e-12) {
		t.Fatalf("hv = %g, want %g", hv, wantHV)
	}

	// EWMA hand calculation with lambda=0.94, initWindow=1.
	opts := risk.DefaultEWMAOptions()
	ewma, err := risk.EWMAVolatility([]float64{0.02, -0.01, 0.03}, opts)
	if err != nil {
		t.Fatalf("EWMAVolatility err: %v", err)
	}
	v0 := 0.02 * 0.02
	v1 := 0.94*v0 + 0.06*(0.02*0.02)
	v2 := 0.94*v1 + 0.06*(-0.01*-0.01)
	if !approxEq(ewma.DailyVariance[0], v0, 1e-15) ||
		!approxEq(ewma.DailyVariance[1], v1, 1e-15) ||
		!approxEq(ewma.DailyVariance[2], v2, 1e-15) {
		t.Fatalf("EWMA variances = %v, want [%g %g %g]", ewma.DailyVariance, v0, v1, v2)
	}

	// Rolling volatility alignment and minObs.
	rs := makeReturns(risk.ReturnSimple, []struct {
		date string
		val  float64
	}{
		{"2025-01-02", -0.02},
		{"2025-01-03", 0.0},
		{"2025-01-06", 0.02},
		{"2025-01-07", 0.0},
	})
	rolling, err := risk.RollingVolatility(rs, 3, 2, 252)
	if err != nil {
		t.Fatalf("RollingVolatility err: %v", err)
	}
	if len(rolling) != 4 {
		t.Fatalf("rolling len = %d, want 4", len(rolling))
	}
	if rolling[0].Valid || rolling[0].Count != 1 {
		t.Fatalf("rolling[0] = %+v, want invalid count=1", rolling[0])
	}
	if !rolling[1].Valid || rolling[1].Date != "2025-01-03" {
		t.Fatalf("rolling[1] = %+v, want valid on 2025-01-03", rolling[1])
	}
	if !rolling[2].Valid || !approxEq(rolling[2].Value, wantHV, 1e-12) {
		t.Fatalf("rolling[2] = %+v, want %g", rolling[2], wantHV)
	}
}

func TestOHLCVolatilityEstimators(t *testing.T) {
	bars := fin.PriceSeries{
		makeBar("2025-01-02", 100, 105, 95, 102, 102),
		makeBar("2025-01-03", 102, 108, 100, 101, 101),
	}
	pVol, err := risk.ParkinsonVolatility(bars, 252)
	if err != nil {
		t.Fatalf("ParkinsonVolatility err: %v", err)
	}
	sumHL := math.Pow(math.Log(105.0/95.0), 2) + math.Pow(math.Log(108.0/100.0), 2)
	wantP := math.Sqrt(sumHL/(4.0*2.0*math.Ln2)) * math.Sqrt(252)
	if !approxEq(pVol, wantP, 1e-12) {
		t.Fatalf("parkinson = %g, want %g", pVol, wantP)
	}

	gkVol, err := risk.GarmanKlassVolatility(bars, 252)
	if err != nil {
		t.Fatalf("GarmanKlassVolatility err: %v", err)
	}
	coeff := 2.0*math.Ln2 - 1.0
	sumGK := (0.5*math.Pow(math.Log(105.0/95.0), 2) - coeff*math.Pow(math.Log(102.0/100.0), 2)) +
		(0.5*math.Pow(math.Log(108.0/100.0), 2) - coeff*math.Pow(math.Log(101.0/102.0), 2))
	wantGK := math.Sqrt(sumGK/2.0) * math.Sqrt(252)
	if !approxEq(gkVol, wantGK, 1e-12) {
		t.Fatalf("garman-klass = %g, want %g", gkVol, wantGK)
	}

	// Invalid OHLC: High < Low.
	bad := fin.PriceSeries{makeBar("2025-01-02", 100, 95, 105, 100, 100)}
	if _, err := risk.ParkinsonVolatility(bad, 252); !errors.Is(err, risk.ErrInvalidOHLC) {
		t.Fatalf("Parkinson bad OHLC err = %v, want ErrInvalidOHLC", err)
	}
	if _, err := risk.GarmanKlassVolatility(bad, 252); !errors.Is(err, risk.ErrInvalidOHLC) {
		t.Fatalf("GarmanKlass bad OHLC err = %v, want ErrInvalidOHLC", err)
	}
}

func TestOLSBetaRollingAndStability(t *testing.T) {
	// Market and asset with known OLS regression:
	// x = [-0.02, -0.01, 0.00, 0.01, 0.02]
	// y = 0.001 + 1.5*x + e where e = [0.002, -0.002, 0.0, 0.002, -0.002]
	// Check: sum(e) = 0, sum(x*e) = -0.00004 + 0.00002 + 0 + 0.00002 - 0.00004 = -0.00004 (small tilt).
	// Use orthogonal residuals: e = [0.001, -0.002, 0.0, 0.002, -0.001] -> sum(e)=0, sum(x*e)=0!
	dates := []string{"2025-01-02", "2025-01-03", "2025-01-06", "2025-01-07", "2025-01-08"}
	xs := []float64{-0.02, -0.01, 0.00, 0.01, 0.02}
	es := []float64{0.001, -0.002, 0.0, 0.002, -0.001}
	marketPts := make([]risk.ReturnPoint, len(dates))
	assetPts := make([]risk.ReturnPoint, len(dates))
	for i, d := range dates {
		marketPts[i] = risk.ReturnPoint{Date: fin.Date(d), Value: xs[i]}
		assetPts[i] = risk.ReturnPoint{Date: fin.Date(d), Value: 0.001 + 1.5*xs[i] + es[i]}
	}
	market := risk.ReturnSeries{Kind: risk.ReturnSimple, Points: marketPts}
	asset := risk.ReturnSeries{Kind: risk.ReturnSimple, Points: assetPts}

	res, err := risk.OLSBeta(asset, market, 0.95)
	if err != nil {
		t.Fatalf("OLSBeta err: %v", err)
	}
	if !approxEq(res.Beta, 1.5, 1e-12) {
		t.Fatalf("beta = %g, want 1.5", res.Beta)
	}
	if !approxEq(res.Alpha, 0.001, 1e-12) {
		t.Fatalf("alpha = %g, want 0.001", res.Alpha)
	}
	if !approxEq(res.BlumeBeta, 0.67*1.5+0.33, 1e-12) {
		t.Fatalf("blumeBeta = %g, want %g", res.BlumeBeta, 0.67*1.5+0.33)
	}
	// SSE = 1e-6*(1+4+0+4+1) = 10e-6; df = 3; s^2 = 10e-6 / 3; sxx = 0.001.
	wantSE := math.Sqrt((10e-6 / 3.0) / 0.001)
	if !approxEq(res.StdError, wantSE, 1e-12) {
		t.Fatalf("StdError = %g, want %g", res.StdError, wantSE)
	}
	wantR2 := 1.0 - 10e-6/(2.25*0.001+10e-6)
	if !approxEq(res.RSquared, wantR2, 1e-12) {
		t.Fatalf("RSquared = %g, want %g", res.RSquared, wantR2)
	}
	td, _ := dist.NewStudentT(3)
	tCrit, _ := td.InvCDF(0.975)
	if !approxEq(res.CILower, 1.5-tCrit*wantSE, 1e-12) || !approxEq(res.CIUpper, 1.5+tCrit*wantSE, 1e-12) {
		t.Fatalf("CI = [%g, %g], want [%g, %g]", res.CILower, res.CIUpper, 1.5-tCrit*wantSE, 1.5+tCrit*wantSE)
	}
	if res.StartDate != "2025-01-02" || res.EndDate != "2025-01-08" || res.Count != 5 {
		t.Fatalf("unexpected metadata: start=%s end=%s count=%d", res.StartDate, res.EndDate, res.Count)
	}

	// Zero market variance => ErrZeroVariance.
	flatMarket := makeReturns(risk.ReturnSimple, []struct {
		date string
		val  float64
	}{
		{"2025-01-02", 0.01},
		{"2025-01-03", 0.01},
		{"2025-01-06", 0.01},
	})
	if _, err := risk.OLSBeta(asset, flatMarket, 0.95); !errors.Is(err, risk.ErrZeroVariance) {
		t.Fatalf("zero market variance err = %v, want ErrZeroVariance", err)
	}

	// Rolling beta + stability.
	rb, err := risk.RollingBeta(asset, market, 4, 3)
	if err != nil {
		t.Fatalf("RollingBeta err: %v", err)
	}
	if len(rb) != 5 {
		t.Fatalf("len(rb) = %d, want 5", len(rb))
	}
	if rb[0].Valid || rb[1].Valid || !rb[2].Valid || !rb[4].Valid {
		t.Fatalf("unexpected validity pattern: %+v", rb)
	}
	stab, err := risk.ComputeBetaStability(rb)
	if err != nil {
		t.Fatalf("ComputeBetaStability err: %v", err)
	}
	if stab.Count != 3 || stab.Max < stab.Min {
		t.Fatalf("unexpected stability: %+v", stab)
	}
}

func TestEstimateCovarianceSampleAndLedoitWolf(t *testing.T) {
	a := makeReturns(risk.ReturnSimple, []struct {
		date string
		val  float64
	}{
		{"2025-01-02", 0.01},
		{"2025-01-03", -0.02},
		{"2025-01-06", 0.03},
		{"2025-01-07", -0.01},
		{"2025-01-08", 0.02},
	})
	b := makeReturns(risk.ReturnSimple, []struct {
		date string
		val  float64
	}{
		{"2025-01-02", 0.02},
		{"2025-01-03", -0.03},
		{"2025-01-06", 0.01},
		{"2025-01-07", -0.02},
		{"2025-01-08", 0.04},
	})

	sample, err := risk.EstimateCovariance(map[string]risk.ReturnSeries{"B": b, "A": a}, config.CovarianceConfig{
		Estimator: config.CovarianceSample,
	})
	if err != nil {
		t.Fatalf("EstimateCovariance(sample) err: %v", err)
	}
	if sample.Assets[0] != "A" || sample.Assets[1] != "B" {
		t.Fatalf("assets not sorted: %v", sample.Assets)
	}
	if sample.ShrinkageAlpha != 0 {
		t.Fatalf("sample shrinkage = %g, want 0", sample.ShrinkageAlpha)
	}
	if !sample.HasCorrelation {
		t.Fatalf("expected correlation matrix")
	}
	// Check symmetry.
	c01, _ := sample.Matrix.At(0, 1)
	c10, _ := sample.Matrix.At(1, 0)
	if c01 != c10 {
		t.Fatalf("covariance not symmetric: %g != %g", c01, c10)
	}
	corr00, _ := sample.Correlation.At(0, 0)
	if !approxEq(corr00, 1.0, 1e-12) {
		t.Fatalf("corr(0,0) = %g, want 1", corr00)
	}

	lw, err := risk.EstimateCovariance(map[string]risk.ReturnSeries{"B": b, "A": a}, config.CovarianceConfig{
		Estimator: config.CovarianceLedoitWolf,
	})
	if err != nil {
		t.Fatalf("EstimateCovariance(ledoit_wolf) err: %v", err)
	}
	if lw.ShrinkageAlpha < 0 || lw.ShrinkageAlpha > 1 {
		t.Fatalf("Ledoit-Wolf alpha %g outside [0, 1]", lw.ShrinkageAlpha)
	}
	// Off-diagonal shrunk covariance should have magnitude <= sample off-diagonal.
	lw01, _ := lw.Matrix.At(0, 1)
	if math.Abs(lw01) > math.Abs(c01)+1e-15 {
		t.Fatalf("shrunk off-diag %g larger than sample %g", lw01, c01)
	}

	// Explicit shrinkage=1.0 should yield diagonal matrix mu*I.
	one := 1.0
	diagRes, err := risk.EstimateCovariance(map[string]risk.ReturnSeries{"A": a, "B": b}, config.CovarianceConfig{
		Estimator: config.CovarianceLedoitWolf,
		Shrinkage: &one,
	})
	if err != nil {
		t.Fatalf("EstimateCovariance(shrink=1) err: %v", err)
	}
	off, _ := diagRes.Matrix.At(0, 1)
	d0, _ := diagRes.Matrix.At(0, 0)
	d1, _ := diagRes.Matrix.At(1, 1)
	if !approxEq(off, 0.0, 1e-15) || !approxEq(d0, d1, 1e-15) {
		t.Fatalf("shrink=1 matrix not mu*I: d0=%g d1=%g off=%g", d0, d1, off)
	}
}
