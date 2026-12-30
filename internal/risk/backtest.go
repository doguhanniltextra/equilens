// Copyright 2026 doguhanniltextra
// SPDX-License-Identifier: Apache-2.0

package risk

import (
	"fmt"
	"math"

	"github.com/equilens/equilens/internal/fin"
	"github.com/equilens/equilens/internal/mathx/dist"
)

// TrafficLightZone is the Basel-style readability classification for VaR backtests.
type TrafficLightZone string

const (
	ZoneGreen  TrafficLightZone = "green"
	ZoneYellow TrafficLightZone = "yellow"
	ZoneRed    TrafficLightZone = "red"
)

// BacktestObservation records one aligned out-of-sample VaR forecast and realized outcome.
// Sign convention matches VaRESPoint: RealizedLoss = -RealizedReturn, and VaRForecast
// is a positive loss threshold. Exception is true iff RealizedLoss > VaRForecast.
type BacktestObservation struct {
	Date           fin.Date `json:"date" yaml:"date"`
	RealizedReturn float64  `json:"realized_return" yaml:"realized_return"`
	RealizedLoss   float64  `json:"realized_loss" yaml:"realized_loss"`
	VaRForecast    float64  `json:"var_forecast" yaml:"var_forecast"`
	Exception      bool     `json:"exception" yaml:"exception"`
}

// CoverageTestResult holds a likelihood-ratio statistic and its chi-square p-value.
type CoverageTestResult struct {
	LR         float64 `json:"lr" yaml:"lr"`
	PValue     float64 `json:"p_value" yaml:"p_value"`
	DoF        int     `json:"dof" yaml:"dof"`
	Reject5Pct bool    `json:"reject_5pct" yaml:"reject_5pct"`
	Note       string  `json:"note,omitempty" yaml:"note,omitempty"`
}

// BacktestResult summarizes exception counts, Kupiec POF, Christoffersen
// independence/conditional coverage tests, and Basel-style traffic-light zone.
type BacktestResult struct {
	ConfidenceLevel     float64               `json:"confidence_level" yaml:"confidence_level"`
	Alpha               float64               `json:"alpha" yaml:"alpha"`
	Observations        int                   `json:"observations" yaml:"observations"`
	Exceptions          int                   `json:"exceptions" yaml:"exceptions"`
	ExpectedExceptions  float64               `json:"expected_exceptions" yaml:"expected_exceptions"`
	ExceptionRate       float64               `json:"exception_rate" yaml:"exception_rate"`
	Kupiec              CoverageTestResult    `json:"kupiec" yaml:"kupiec"`
	ChristoffersenInd   CoverageTestResult    `json:"christoffersen_ind" yaml:"christoffersen_ind"`
	ConditionalCoverage CoverageTestResult    `json:"conditional_coverage" yaml:"conditional_coverage"`
	Zone                TrafficLightZone      `json:"zone" yaml:"zone"`
	ZoneSource          string                `json:"zone_source" yaml:"zone_source"`
	ZoneCumProb         float64               `json:"zone_cum_prob" yaml:"zone_cum_prob"`
	Details             []BacktestObservation `json:"details" yaml:"details"`
	Warnings            []fin.Warning         `json:"warnings,omitempty" yaml:"warnings,omitempty"`
}

// EvaluateVaRBacktest evaluates aligned VaR forecasts against realized returns.
// An exception occurs strictly when -realizedReturns[i] > varForecasts[i].
// Dates must be valid and strictly ascending.
func EvaluateVaRBacktest(dates []fin.Date, realizedReturns, varForecasts []float64, confidenceLevel float64) (BacktestResult, error) {
	if !isFinite(confidenceLevel) || confidenceLevel <= 0 || confidenceLevel >= 1 {
		return BacktestResult{}, fmt.Errorf("%w: confidenceLevel must be in (0, 1)", ErrInvalidInput)
	}
	n := len(dates)
	if n < 2 || len(realizedReturns) != n || len(varForecasts) != n {
		return BacktestResult{}, fmt.Errorf("%w: dates, realizedReturns, and varForecasts must have equal length >= 2", ErrInvalidInput)
	}
	for i := 0; i < n; i++ {
		if err := dates[i].Validate(); err != nil {
			return BacktestResult{}, err
		}
		if i > 0 && dates[i] <= dates[i-1] {
			return BacktestResult{}, fmt.Errorf("%w: dates must be strictly ascending", ErrInvalidInput)
		}
		if !isFinite(realizedReturns[i]) || !isFinite(varForecasts[i]) {
			return BacktestResult{}, fmt.Errorf("%w: non-finite return or VaR forecast at %s", ErrNonFinite, dates[i])
		}
	}

	alpha := 1.0 - confidenceLevel
	details := make([]BacktestObservation, n)
	exceptions := make([]bool, n)
	x := 0
	for i := 0; i < n; i++ {
		loss := -realizedReturns[i]
		exc := loss > varForecasts[i]
		if exc {
			x++
		}
		exceptions[i] = exc
		details[i] = BacktestObservation{
			Date:           dates[i],
			RealizedReturn: realizedReturns[i],
			RealizedLoss:   loss,
			VaRForecast:    varForecasts[i],
			Exception:      exc,
		}
	}

	kupiec, err := kupiecPOFTest(n, x, alpha)
	if err != nil {
		return BacktestResult{}, err
	}
	ind, err := christoffersenIndTest(exceptions)
	if err != nil {
		return BacktestResult{}, err
	}
	chi2, err := dist.NewChiSquare(2)
	if err != nil {
		return BacktestResult{}, err
	}
	lrCC := kupiec.LR + ind.LR
	pCC, err := chi2.Survival(lrCC)
	if err != nil {
		return BacktestResult{}, err
	}
	cc := CoverageTestResult{
		LR:         lrCC,
		PValue:     pCC,
		DoF:        2,
		Reject5Pct: pCC < 0.05,
	}

	zone, cumProb := classifyTrafficLight(n, x, alpha)
	var warnings []fin.Warning
	if n < 250 {
		warnings = append(warnings, fin.Warning{
			Code:     "BACKTEST_LOW_SAMPLE_POWER",
			Message:  fmt.Sprintf("sample size T=%d is below 250; coverage tests have limited statistical power", n),
			Severity: fin.SeverityInfo,
		})
	}

	return BacktestResult{
		ConfidenceLevel:     confidenceLevel,
		Alpha:               alpha,
		Observations:        n,
		Exceptions:          x,
		ExpectedExceptions:  float64(n) * alpha,
		ExceptionRate:       float64(x) / float64(n),
		Kupiec:              kupiec,
		ChristoffersenInd:   ind,
		ConditionalCoverage: cc,
		Zone:                zone,
		ZoneSource:          "basel_1996_binomial_cumulative",
		ZoneCumProb:         cumProb,
		Details:             details,
		Warnings:            warnings,
	}, nil
}

// VaREstimatorFunc produces a 1-period positive-loss VaR forecast at the given
// confidence level using only the supplied historical window (no lookahead).
type VaREstimatorFunc func(history []float64, confidence float64) (float64, error)

// RollingVaRBacktest runs a strictly out-of-sample rolling backtest without
// lookahead. For each index i >= estimationWindow, estimator receives a fresh
// copy of returns.Points[i-estimationWindow : i] (strictly prior to i) and its
// output is compared against the realized return at returns.Points[i].Date.
func RollingVaRBacktest(returns ReturnSeries, estimationWindow int, confidenceLevel float64, estimator VaREstimatorFunc) (BacktestResult, error) {
	if err := returns.Kind.Validate(); err != nil {
		return BacktestResult{}, err
	}
	if estimator == nil {
		return BacktestResult{}, fmt.Errorf("%w: estimator must not be nil", ErrInvalidInput)
	}
	if estimationWindow < 2 {
		return BacktestResult{}, fmt.Errorf("%w: estimationWindow must be >= 2", ErrInvalidInput)
	}
	if len(returns.Points) < estimationWindow+2 {
		return BacktestResult{}, fmt.Errorf("%w: need at least %d returns for window=%d, got %d", ErrInsufficientData, estimationWindow+2, estimationWindow, len(returns.Points))
	}

	n := len(returns.Points)
	oosCount := n - estimationWindow
	dates := make([]fin.Date, oosCount)
	realized := make([]float64, oosCount)
	forecasts := make([]float64, oosCount)

	raw := returns.Values()
	for idx := 0; idx < oosCount; idx++ {
		i := estimationWindow + idx
		// Fresh copy prevents estimator mutation from leaking into future windows.
		hist := append([]float64(nil), raw[i-estimationWindow:i]...)
		v, err := estimator(hist, confidenceLevel)
		if err != nil {
			return BacktestResult{}, fmt.Errorf("forecast at %s: %w", returns.Points[i].Date, err)
		}
		dates[idx] = returns.Points[i].Date
		realized[idx] = raw[i]
		forecasts[idx] = v
	}

	res, err := EvaluateVaRBacktest(dates, realized, forecasts, confidenceLevel)
	if err != nil {
		return BacktestResult{}, err
	}
	res.Warnings = append(append([]fin.Warning(nil), returns.Warnings...), res.Warnings...)
	return res, nil
}

// HistoricalVaREstimator adapts HistoricalVaRES for 1-day rolling backtests.
func HistoricalVaREstimator(history []float64, confidence float64) (float64, error) {
	points, err := empiricalVaRES(history, []float64{confidence}, 0)
	if err != nil {
		return 0, err
	}
	return points[0].VaR, nil
}

// ParametricNormalVaREstimator adapts ParametricNormalVaRES for 1-day rolling backtests.
func ParametricNormalVaREstimator(history []float64, confidence float64) (float64, error) {
	res, err := ParametricNormalVaRES(history, []float64{confidence}, 1, 0)
	if err != nil {
		return 0, err
	}
	return res.Points[0].VaR, nil
}

// EWMAVaREstimator computes a zero-mean RiskMetrics EWMA 1-day normal VaR
// forecast using DefaultEWMAOptions and the standard normal quantile.
func EWMAVaREstimator(history []float64, confidence float64) (float64, error) {
	if !isFinite(confidence) || confidence <= 0 || confidence >= 1 {
		return 0, fmt.Errorf("%w: confidence must be in (0, 1)", ErrInvalidInput)
	}
	ewma, err := EWMAVolatility(history, DefaultEWMAOptions())
	if err != nil {
		return 0, err
	}
	norm, err := dist.NewNormal(0, 1)
	if err != nil {
		return 0, err
	}
	zAlpha, err := norm.InvCDF(1.0 - confidence)
	if err != nil {
		return 0, err
	}
	return -zAlpha * ewma.FinalDailyVol, nil
}

// CornishFisherVaREstimator adapts CornishFisherVaRES for 1-day rolling backtests.
func CornishFisherVaREstimator(history []float64, confidence float64) (float64, error) {
	res, err := CornishFisherVaRES(history, []float64{confidence}, 1, 0)
	if err != nil {
		return 0, err
	}
	return res.Points[0].VaR, nil
}

func kupiecPOFTest(t, x int, p float64) (CoverageTestResult, error) {
	tf := float64(t)
	xf := float64(x)
	logL0 := (tf-xf)*math.Log(1.0-p) + xf*math.Log(p)
	logL1 := 0.0
	if x > 0 {
		logL1 += xf * math.Log(xf/tf)
	}
	if x < t {
		logL1 += (tf - xf) * math.Log((tf-xf)/tf)
	}
	lr := 2.0 * (logL1 - logL0)
	if lr < 0 {
		lr = 0
	}
	chi1, err := dist.NewChiSquare(1)
	if err != nil {
		return CoverageTestResult{}, err
	}
	pval, err := chi1.Survival(lr)
	if err != nil {
		return CoverageTestResult{}, err
	}
	note := ""
	if x == 0 || x == t {
		note = "boundary exception count evaluated with 0*ln(0)=0 limit"
	}
	return CoverageTestResult{
		LR:         lr,
		PValue:     pval,
		DoF:        1,
		Reject5Pct: pval < 0.05,
		Note:       note,
	}, nil
}

func christoffersenIndTest(exc []bool) (CoverageTestResult, error) {
	var n00, n01, n10, n11 float64
	for i := 1; i < len(exc); i++ {
		prev, curr := exc[i-1], exc[i]
		switch {
		case !prev && !curr:
			n00++
		case !prev && curr:
			n01++
		case prev && !curr:
			n10++
		default:
			n11++
		}
	}
	total := n00 + n01 + n10 + n11
	if total == 0 || (n01+n11) == 0 || (n00+n10) == 0 {
		return CoverageTestResult{
			LR:         0,
			PValue:     1,
			DoF:        1,
			Reject5Pct: false,
			Note:       "degenerate exception transitions; independence LR defined as 0",
		}, nil
	}

	pi := (n01 + n11) / total
	logL0 := safeXLogP(n00+n10, 1.0-pi) + safeXLogP(n01+n11, pi)

	logL1 := 0.0
	if n00+n01 > 0 {
		pi0 := n01 / (n00 + n01)
		logL1 += safeXLogP(n00, 1.0-pi0) + safeXLogP(n01, pi0)
	}
	if n10+n11 > 0 {
		pi1 := n11 / (n10 + n11)
		logL1 += safeXLogP(n10, 1.0-pi1) + safeXLogP(n11, pi1)
	}

	lr := 2.0 * (logL1 - logL0)
	if lr < 0 {
		lr = 0
	}
	chi1, err := dist.NewChiSquare(1)
	if err != nil {
		return CoverageTestResult{}, err
	}
	pval, err := chi1.Survival(lr)
	if err != nil {
		return CoverageTestResult{}, err
	}
	return CoverageTestResult{
		LR:         lr,
		PValue:     pval,
		DoF:        1,
		Reject5Pct: pval < 0.05,
	}, nil
}

func safeXLogP(count, prob float64) float64 {
	if count <= 0 || prob <= 0 {
		return 0
	}
	return count * math.Log(prob)
}

// classifyTrafficLight uses the cumulative Binomial(T, alpha) probability
// P(X <= x), matching the Basel Committee (1996) traffic-light framework:
//   - green:  P(X <= x) < 0.95      (at T=250, 99%: 0..4 exceptions)
//   - yellow: 0.95 <= P < 0.9999    (at T=250, 99%: 5..9 exceptions)
//   - red:    P(X <= x) >= 0.9999   (at T=250, 99%: 10+ exceptions)
func classifyTrafficLight(t, x int, alpha float64) (TrafficLightZone, float64) {
	cum := 0.0
	logAlpha := math.Log(alpha)
	logOneMinus := math.Log1p(-alpha)
	logTFact, _ := math.Lgamma(float64(t) + 1.0)
	for k := 0; k <= x; k++ {
		lgK, _ := math.Lgamma(float64(k) + 1.0)
		lgTK, _ := math.Lgamma(float64(t-k) + 1.0)
		logPMF := logTFact - lgK - lgTK + float64(k)*logAlpha + float64(t-k)*logOneMinus
		cum += math.Exp(logPMF)
	}
	if cum > 1 {
		cum = 1
	}
	switch {
	case cum < 0.95:
		return ZoneGreen, cum
	case cum < 0.9999:
		return ZoneYellow, cum
	default:
		return ZoneRed, cum
	}
}
