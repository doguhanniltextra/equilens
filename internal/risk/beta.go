// Copyright 2026 doguhanniltextra
// SPDX-License-Identifier: Apache-2.0

package risk

import (
	"fmt"
	"math"

	"github.com/equilens/equilens/internal/fin"
	"github.com/equilens/equilens/internal/mathx/dist"
	"github.com/equilens/equilens/internal/mathx/stats"
)

// BlumeAdjustment computes the Blume-adjusted beta: 0.67 * rawBeta + 0.33.
func BlumeAdjustment(rawBeta float64) (float64, error) {
	if !isFinite(rawBeta) {
		return 0, fmt.Errorf("%w: rawBeta must be finite", ErrNonFinite)
	}
	return 0.67*rawBeta + 0.33, nil
}

// BetaResult summarizes an OLS market-model regression r_i = alpha + beta * r_m + eps.
type BetaResult struct {
	Beta            float64       `json:"beta" yaml:"beta"`
	Alpha           float64       `json:"alpha" yaml:"alpha"`
	StdError        float64       `json:"std_error" yaml:"std_error"`
	RSquared        float64       `json:"r_squared" yaml:"r_squared"`
	CILower         float64       `json:"ci_lower" yaml:"ci_lower"`
	CIUpper         float64       `json:"ci_upper" yaml:"ci_upper"`
	ConfidenceLevel float64       `json:"confidence_level" yaml:"confidence_level"`
	BlumeBeta       float64       `json:"blume_beta" yaml:"blume_beta"`
	Count           int           `json:"count" yaml:"count"`
	StartDate       fin.Date      `json:"start_date" yaml:"start_date"`
	EndDate         fin.Date      `json:"end_date" yaml:"end_date"`
	Warnings        []fin.Warning `json:"warnings,omitempty" yaml:"warnings,omitempty"`
}

// OLSBeta aligns asset and market ReturnSeries on their common dates and fits
// the ordinary least-squares market model r_i = alpha + beta * r_m + eps.
// Requires at least 3 aligned observations (for df = n - 2 > 0 Student-t
// confidence intervals) and strictly positive market return variance.
// confidenceLevel must be strictly in (0, 1), e.g., 0.95.
func OLSBeta(asset, market ReturnSeries, confidenceLevel float64) (BetaResult, error) {
	if !isFinite(confidenceLevel) || confidenceLevel <= 0 || confidenceLevel >= 1 {
		return BetaResult{}, fmt.Errorf("%w: confidenceLevel must be in (0, 1)", ErrInvalidInput)
	}
	dates, rows, assets, err := AlignReturnSeries(map[string]ReturnSeries{
		"asset":  asset,
		"market": market,
	})
	if err != nil {
		return BetaResult{}, err
	}
	// Deterministic sorted order: assets[0] == "asset", assets[1] == "market".
	_ = assets
	n := len(dates)
	if n < 3 {
		return BetaResult{}, fmt.Errorf("%w: OLS beta with SE and CI requires at least 3 aligned observations, got %d", ErrInsufficientData, n)
	}

	y := make([]float64, n)
	x := make([]float64, n)
	for i, r := range rows {
		y[i] = r[0]
		x[i] = r[1]
	}
	res, err := olsRegression(x, y, confidenceLevel)
	if err != nil {
		return BetaResult{}, err
	}
	res.StartDate = dates[0]
	res.EndDate = dates[n-1]
	return res, nil
}

// RollingBetaPoint is one date-aligned rolling OLS beta observation.
type RollingBetaPoint struct {
	Date     fin.Date `json:"date" yaml:"date"`
	Beta     float64  `json:"beta" yaml:"beta"`
	StdError float64  `json:"std_error" yaml:"std_error"`
	RSquared float64  `json:"r_squared" yaml:"r_squared"`
	Valid    bool     `json:"valid" yaml:"valid"`
	Count    int      `json:"count" yaml:"count"`
}

// RollingBeta aligns asset and market returns on common dates and computes
// trailing OLS beta over window observations ending on each date. Points with
// fewer than minObs observations or zero market variance have Valid set to false.
func RollingBeta(asset, market ReturnSeries, window, minObs int) ([]RollingBetaPoint, error) {
	if window < 3 {
		return nil, fmt.Errorf("%w: rolling beta window must be >= 3", ErrInvalidInput)
	}
	if minObs < 3 || minObs > window {
		return nil, fmt.Errorf("%w: minObs must be in [3, window]", ErrInvalidInput)
	}
	dates, rows, _, err := AlignReturnSeries(map[string]ReturnSeries{
		"asset":  asset,
		"market": market,
	})
	if err != nil {
		return nil, err
	}

	out := make([]RollingBetaPoint, len(dates))
	y := make([]float64, len(dates))
	x := make([]float64, len(dates))
	for i, r := range rows {
		y[i] = r[0]
		x[i] = r[1]
	}

	for i := range dates {
		start := i - window + 1
		if start < 0 {
			start = 0
		}
		count := i - start + 1
		pt := RollingBetaPoint{
			Date:  dates[i],
			Count: count,
			Valid: false,
		}
		if count >= minObs {
			res, err := olsRegression(x[start:i+1], y[start:i+1], 0.95)
			if err == nil {
				pt.Beta = res.Beta
				pt.StdError = res.StdError
				pt.RSquared = res.RSquared
				pt.Valid = true
			}
		}
		out[i] = pt
	}
	return out, nil
}

// BetaStability summarizes dispersion across valid rolling beta observations.
type BetaStability struct {
	Mean   float64 `json:"mean" yaml:"mean"`
	StdDev float64 `json:"std_dev" yaml:"std_dev"`
	Min    float64 `json:"min" yaml:"min"`
	Max    float64 `json:"max" yaml:"max"`
	Range  float64 `json:"range" yaml:"range"`
	Count  int     `json:"count" yaml:"count"`
}

// ComputeBetaStability computes summary dispersion diagnostics over valid
// points in a RollingBeta slice. Requires at least 2 valid observations.
func ComputeBetaStability(points []RollingBetaPoint) (BetaStability, error) {
	vals := make([]float64, 0, len(points))
	minVal := math.Inf(1)
	maxVal := math.Inf(-1)
	for _, p := range points {
		if !p.Valid {
			continue
		}
		vals = append(vals, p.Beta)
		if p.Beta < minVal {
			minVal = p.Beta
		}
		if p.Beta > maxVal {
			maxVal = p.Beta
		}
	}
	if len(vals) < 2 {
		return BetaStability{}, fmt.Errorf("%w: beta stability requires at least 2 valid rolling betas", ErrInsufficientData)
	}
	mean, err := stats.Mean(vals)
	if err != nil {
		return BetaStability{}, err
	}
	sd, err := stats.SampleStdDev(vals)
	if err != nil {
		return BetaStability{}, err
	}
	return BetaStability{
		Mean:   mean,
		StdDev: sd,
		Min:    minVal,
		Max:    maxVal,
		Range:  maxVal - minVal,
		Count:  len(vals),
	}, nil
}

func olsRegression(x, y []float64, confidenceLevel float64) (BetaResult, error) {
	n := len(x)
	meanX, err := stats.Mean(x)
	if err != nil {
		return BetaResult{}, err
	}
	meanY, err := stats.Mean(y)
	if err != nil {
		return BetaResult{}, err
	}

	sxx := 0.0
	sxy := 0.0
	syy := 0.0
	for i := 0; i < n; i++ {
		dx := x[i] - meanX
		dy := y[i] - meanY
		sxx += dx * dx
		sxy += dx * dy
		syy += dy * dy
	}
	if sxx == 0 {
		return BetaResult{}, fmt.Errorf("%w: market return variance is zero", ErrZeroVariance)
	}

	beta := sxy / sxx
	alpha := meanY - beta*meanX

	sse := 0.0
	for i := 0; i < n; i++ {
		resid := y[i] - (alpha + beta*x[i])
		sse += resid * resid
	}
	if sse < 0 {
		sse = 0
	}

	df := float64(n - 2)
	s2 := sse / df
	seBeta := math.Sqrt(s2 / sxx)

	var r2 float64
	var warnings []fin.Warning
	if syy == 0 {
		// Constant asset series: beta is 0 and R² is conventionally 0 (warn).
		r2 = 0
		warnings = append(warnings, fin.Warning{
			Code:     "ZERO_ASSET_VARIANCE",
			Message:  "asset return series has zero variance; R² is reported as 0",
			Severity: fin.SeverityWarn,
		})
	} else {
		r2 = 1.0 - sse/syy
		if r2 < 0 {
			r2 = 0
		} else if r2 > 1 {
			r2 = 1
		}
	}

	tDist, err := dist.NewStudentT(df)
	if err != nil {
		return BetaResult{}, err
	}
	tCrit, err := tDist.InvCDF(0.5 + 0.5*confidenceLevel)
	if err != nil {
		return BetaResult{}, err
	}
	blume, err := BlumeAdjustment(beta)
	if err != nil {
		return BetaResult{}, err
	}

	return BetaResult{
		Beta:            beta,
		Alpha:           alpha,
		StdError:        seBeta,
		RSquared:        r2,
		CILower:         beta - tCrit*seBeta,
		CIUpper:         beta + tCrit*seBeta,
		ConfidenceLevel: confidenceLevel,
		BlumeBeta:       blume,
		Count:           n,
		Warnings:        warnings,
	}, nil
}
