// Copyright 2026 doguhanniltextra
// SPDX-License-Identifier: Apache-2.0

package risk

import (
	"fmt"
	"math"
	"sort"

	"github.com/equilens/equilens/internal/fin"
	"github.com/equilens/equilens/internal/mathx/stats"
)

// RatioValue represents a ratio that may be unavailable (e.g. zero denominator
// or missing benchmark) without leaking NaN or Inf.
type RatioValue struct {
	Value     float64 `json:"value" yaml:"value"`
	Available bool    `json:"available" yaml:"available"`
	Reason    string  `json:"reason,omitempty" yaml:"reason,omitempty"`
}

func availableRatio(v float64) RatioValue {
	if !isFinite(v) {
		return unavailableRatio("computed value is non-finite")
	}
	return RatioValue{Value: v, Available: true}
}

func unavailableRatio(reason string) RatioValue {
	return RatioValue{Available: false, Reason: reason}
}

// RatiosConfig configures portfolio performance ratio calculations.
// All rate inputs (ConstantRiskFree, RiskFreeSeries values, DownsideTarget) are
// per-period decimal rates matching the frequency of the portfolio ReturnSeries.
type RatiosConfig struct {
	// PeriodsPerYear is the annualization factor (e.g. 252 for daily, 12 for monthly).
	PeriodsPerYear int
	// ConstantRiskFree is the per-period risk-free rate used when RiskFreeSeries is nil.
	ConstantRiskFree float64
	// RiskFreeSeries optionally supplies a per-period risk-free rate time series.
	RiskFreeSeries *ReturnSeries
	// DownsideTarget is the per-period minimum acceptable return for Sortino.
	// When UseRiskFreeAsDownsideTarget is true, DownsideTarget is ignored and the
	// period's risk-free rate is used instead.
	DownsideTarget              float64
	UseRiskFreeAsDownsideTarget bool
	// Benchmark optionally supplies benchmark returns aligned on common dates for
	// Treynor, Tracking Error, and Information Ratio.
	Benchmark *ReturnSeries
	// AlignPolicy specifies inner join or diagnosed forward-fill for optional
	// risk-free time series alignment. Defaults to AlignInner.
	AlignPolicy AlignmentPolicy
}

// RatiosResult holds annualized performance statistics, ratios, and diagnostics.
type RatiosResult struct {
	PeriodsPerYear       int           `json:"periods_per_year" yaml:"periods_per_year"`
	Observations         int           `json:"observations" yaml:"observations"`
	StartDate            fin.Date      `json:"start_date" yaml:"start_date"`
	EndDate              fin.Date      `json:"end_date" yaml:"end_date"`
	AnnualizedReturn     float64       `json:"annualized_return" yaml:"annualized_return"`
	CAGR                 float64       `json:"cagr" yaml:"cagr"`
	AnnualizedVolatility float64       `json:"annualized_volatility" yaml:"annualized_volatility"`
	MaxDrawdown          float64       `json:"max_drawdown" yaml:"max_drawdown"`
	Sharpe               RatioValue    `json:"sharpe" yaml:"sharpe"`
	Sortino              RatioValue    `json:"sortino" yaml:"sortino"`
	Treynor              RatioValue    `json:"treynor" yaml:"treynor"`
	Calmar               RatioValue    `json:"calmar" yaml:"calmar"`
	TrackingError        RatioValue    `json:"tracking_error" yaml:"tracking_error"`
	InformationRatio     RatioValue    `json:"information_ratio" yaml:"information_ratio"`
	Beta                 RatioValue    `json:"beta" yaml:"beta"`
	Warnings             []fin.Warning `json:"warnings,omitempty" yaml:"warnings,omitempty"`
}

// ComputePerformanceRatios computes Sharpe, Sortino, Treynor, Calmar,
// Tracking Error, and Information Ratio over a portfolio ReturnSeries.
// Zero denominators and missing optional series produce explicit unavailable
// RatioValue entries rather than NaN or Inf.
func ComputePerformanceRatios(portfolio ReturnSeries, cfg RatiosConfig) (RatiosResult, error) {
	if err := portfolio.Kind.Validate(); err != nil {
		return RatiosResult{}, err
	}
	if cfg.PeriodsPerYear <= 0 {
		return RatiosResult{}, fmt.Errorf("%w: PeriodsPerYear must be > 0", ErrInvalidInput)
	}
	if !isFinite(cfg.ConstantRiskFree) || !isFinite(cfg.DownsideTarget) {
		return RatiosResult{}, fmt.Errorf("%w: risk-free and downside target must be finite", ErrNonFinite)
	}
	policy := cfg.AlignPolicy
	if policy == "" {
		policy = AlignInner
	}
	if err := policy.Validate(); err != nil {
		return RatiosResult{}, err
	}
	if len(portfolio.Points) < 2 {
		return RatiosResult{}, fmt.Errorf("%w: performance ratios require at least 2 observations", ErrInsufficientData)
	}

	warnings := append([]fin.Warning(nil), portfolio.Warnings...)

	// Align portfolio and optional risk-free series.
	portPoints := portfolio.Points
	rfValues := make([]float64, len(portPoints))
	if cfg.RiskFreeSeries == nil {
		for i := range rfValues {
			rfValues[i] = cfg.ConstantRiskFree
		}
	} else {
		alignedDates, alignedPort, alignedRF, rfWarns, err := alignWithOptionalSeries(portPoints, *cfg.RiskFreeSeries, policy, "risk_free")
		if err != nil {
			return RatiosResult{}, err
		}
		warnings = append(warnings, rfWarns...)
		if len(alignedDates) < 2 {
			return RatiosResult{}, fmt.Errorf("%w: fewer than 2 aligned portfolio/risk-free observations", ErrInsufficientData)
		}
		portPoints = make([]ReturnPoint, len(alignedDates))
		for i := range alignedDates {
			portPoints[i] = ReturnPoint{Date: alignedDates[i], Value: alignedPort[i]}
		}
		rfValues = alignedRF
	}

	n := len(portPoints)
	pVals := make([]float64, n)
	excess := make([]float64, n)
	downsideSqSum := 0.0
	for i, pt := range portPoints {
		if !isFinite(pt.Value) {
			return RatiosResult{}, fmt.Errorf("%w: portfolio return at %s", ErrNonFinite, pt.Date)
		}
		pVals[i] = pt.Value
		excess[i] = pt.Value - rfValues[i]
		target := cfg.DownsideTarget
		if cfg.UseRiskFreeAsDownsideTarget {
			target = rfValues[i]
		}
		diff := pt.Value - target
		if diff < 0 {
			downsideSqSum += diff * diff
		}
	}

	meanPort, err := stats.Mean(pVals)
	if err != nil {
		return RatiosResult{}, err
	}
	meanExcess, err := stats.Mean(excess)
	if err != nil {
		return RatiosResult{}, err
	}
	annFactor := float64(cfg.PeriodsPerYear)
	sqrtAnn := math.Sqrt(annFactor)

	annReturn := meanPort * annFactor
	annExcess := meanExcess * annFactor

	portSD, err := stats.SampleStdDev(pVals)
	if err != nil {
		return RatiosResult{}, err
	}
	annVol := portSD * sqrtAnn

	// Excess-return standard deviation for Sharpe.
	excessSD, err := stats.SampleStdDev(excess)
	if err != nil {
		return RatiosResult{}, err
	}
	var sharpe RatioValue
	if excessSD == 0 {
		sharpe = unavailableRatio("zero excess-return volatility")
	} else {
		sharpe = availableRatio(annExcess / (excessSD * sqrtAnn))
	}

	// Sortino ratio using target downside deviation (divisor n).
	downsideDev := math.Sqrt(downsideSqSum / float64(n))
	var sortino RatioValue
	if downsideDev == 0 {
		sortino = unavailableRatio("zero downside deviation")
	} else {
		sortino = availableRatio(annExcess / (downsideDev * sqrtAnn))
	}

	// CAGR & MaxDrawdown for Calmar.
	alignedPortSeries := ReturnSeries{Kind: portfolio.Kind, Points: portPoints}
	ddRes, err := ComputeDrawdownFromReturns(alignedPortSeries, 1.0, 1)
	if err != nil {
		return RatiosResult{}, err
	}
	finalEquity := ddRes.Underwater[len(ddRes.Underwater)-1].Value
	years := float64(n) / annFactor
	cagr := math.Pow(finalEquity, 1.0/years) - 1.0

	var calmar RatioValue
	if ddRes.MaxDrawdown == 0 {
		calmar = unavailableRatio("zero maximum drawdown")
	} else {
		calmar = availableRatio(cagr / ddRes.MaxDrawdown)
	}

	// Benchmark-dependent metrics: Tracking Error, Information Ratio, Beta, Treynor.
	var te, ir, betaRatio, treynor RatioValue
	if cfg.Benchmark == nil {
		te = unavailableRatio("benchmark series not provided")
		ir = unavailableRatio("benchmark series not provided")
		betaRatio = unavailableRatio("benchmark series not provided")
		treynor = unavailableRatio("benchmark series not provided")
		warnings = append(warnings, fin.Warning{
			Code:     "BENCHMARK_MISSING",
			Message:  "benchmark series not provided; Treynor, tracking error, and information ratio are unavailable",
			Severity: fin.SeverityInfo,
		})
	} else {
		dates, rows, _, err := AlignReturnSeries(map[string]ReturnSeries{
			"benchmark": *cfg.Benchmark,
			"portfolio": alignedPortSeries,
		})
		if err != nil || len(dates) < 2 {
			msg := "insufficient aligned portfolio/benchmark observations"
			if err != nil {
				msg = fmt.Sprintf("benchmark alignment failed: %v", err)
			}
			te = unavailableRatio(msg)
			ir = unavailableRatio(msg)
			betaRatio = unavailableRatio(msg)
			treynor = unavailableRatio(msg)
			warnings = append(warnings, fin.Warning{
				Code:     "BENCHMARK_ALIGNMENT_FAILED",
				Message:  msg,
				Severity: fin.SeverityWarn,
			})
		} else {
			// Sorted asset order: [0]="benchmark", [1]="portfolio".
			active := make([]float64, len(dates))
			for i, r := range rows {
				active[i] = r[1] - r[0]
			}
			meanActive, err := stats.Mean(active)
			if err != nil {
				return RatiosResult{}, err
			}
			activeSD, err := stats.SampleStdDev(active)
			if err != nil {
				return RatiosResult{}, err
			}
			annTE := activeSD * sqrtAnn
			te = availableRatio(annTE)
			if annTE == 0 {
				ir = unavailableRatio("zero tracking error")
			} else {
				ir = availableRatio((meanActive * annFactor) / annTE)
			}

			bRes, err := OLSBeta(alignedPortSeries, *cfg.Benchmark, 0.95)
			if err != nil {
				reason := fmt.Sprintf("beta unavailable: %v", err)
				betaRatio = unavailableRatio(reason)
				treynor = unavailableRatio(reason)
			} else {
				betaRatio = availableRatio(bRes.Beta)
				if bRes.Beta == 0 {
					treynor = unavailableRatio("zero beta")
				} else {
					treynor = availableRatio(annExcess / bRes.Beta)
				}
			}
		}
	}

	return RatiosResult{
		PeriodsPerYear:       cfg.PeriodsPerYear,
		Observations:         n,
		StartDate:            portPoints[0].Date,
		EndDate:              portPoints[n-1].Date,
		AnnualizedReturn:     annReturn,
		CAGR:                 cagr,
		AnnualizedVolatility: annVol,
		MaxDrawdown:          ddRes.MaxDrawdown,
		Sharpe:               sharpe,
		Sortino:              sortino,
		Treynor:              treynor,
		Calmar:               calmar,
		TrackingError:        te,
		InformationRatio:     ir,
		Beta:                 betaRatio,
		Warnings:             warnings,
	}, nil
}

func alignWithOptionalSeries(primary []ReturnPoint, other ReturnSeries, policy AlignmentPolicy, label string) ([]fin.Date, []float64, []float64, []fin.Warning, error) {
	if len(other.Points) == 0 {
		return nil, nil, nil, nil, fmt.Errorf("%w: %s series is empty", ErrInsufficientData, label)
	}
	otherMap := make(map[fin.Date]float64, len(other.Points))
	otherDates := make([]fin.Date, 0, len(other.Points))
	for _, p := range other.Points {
		if err := p.Date.Validate(); err != nil {
			return nil, nil, nil, nil, fmt.Errorf("%s: %w", label, err)
		}
		if !isFinite(p.Value) {
			return nil, nil, nil, nil, fmt.Errorf("%w: %s at %s", ErrNonFinite, label, p.Date)
		}
		if _, dup := otherMap[p.Date]; dup {
			return nil, nil, nil, nil, fmt.Errorf("%w: duplicate %s date %s", ErrInvalidInput, label, p.Date)
		}
		otherMap[p.Date] = p.Value
		otherDates = append(otherDates, p.Date)
	}
	sort.Slice(otherDates, func(i, j int) bool { return otherDates[i] < otherDates[j] })
	firstOther := otherDates[0]

	var dates []fin.Date
	var pOut []float64
	var oOut []float64
	var warnings []fin.Warning
	filled := 0
	hasLast := false
	lastVal := 0.0

	for _, pt := range primary {
		if val, ok := otherMap[pt.Date]; ok {
			hasLast = true
			lastVal = val
			dates = append(dates, pt.Date)
			pOut = append(pOut, pt.Value)
			oOut = append(oOut, val)
			continue
		}
		if policy == AlignForwardFill && pt.Date >= firstOther {
			if !hasLast {
				for _, d := range otherDates {
					if d <= pt.Date {
						lastVal = otherMap[d]
						hasLast = true
					} else {
						break
					}
				}
			}
			if hasLast {
				filled++
				dates = append(dates, pt.Date)
				pOut = append(pOut, pt.Value)
				oOut = append(oOut, lastVal)
			}
		}
	}

	if filled > 0 {
		warnings = append(warnings, fin.Warning{
			Code:     "SERIES_FORWARD_FILLED",
			Message:  fmt.Sprintf("forward-filled %d missing %s observation(s)", filled, label),
			Severity: fin.SeverityWarn,
		})
	}
	return dates, pOut, oOut, warnings, nil
}
