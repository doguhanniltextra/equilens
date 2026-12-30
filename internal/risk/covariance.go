// Copyright 2026 doguhanniltextra
// SPDX-License-Identifier: Apache-2.0

package risk

import (
	"fmt"

	"github.com/equilens/equilens/internal/config"
	"github.com/equilens/equilens/internal/fin"
	"github.com/equilens/equilens/internal/mathx/linalg"
)

// CovarianceResult holds an estimated covariance matrix, its derived correlation
// matrix, shrinkage intensity, and explicit PSD-repair diagnostics.
type CovarianceResult struct {
	Assets         []string                   `json:"assets" yaml:"assets"`
	Matrix         linalg.Matrix              `json:"-"`
	Correlation    linalg.Matrix              `json:"-"`
	HasCorrelation bool                       `json:"has_correlation" yaml:"has_correlation"`
	Estimator      config.CovarianceEstimator `json:"estimator" yaml:"estimator"`
	ShrinkageAlpha float64                    `json:"shrinkage_alpha" yaml:"shrinkage_alpha"`
	PSDRepair      linalg.PSDRepairResult     `json:"-"`
	Observations   int                        `json:"observations" yaml:"observations"`
	StartDate      fin.Date                   `json:"start_date" yaml:"start_date"`
	EndDate        fin.Date                   `json:"end_date" yaml:"end_date"`
	Warnings       []fin.Warning              `json:"warnings,omitempty" yaml:"warnings,omitempty"`
}

// EstimateCovariance aligns the named ReturnSeries onto their common dates in
// deterministic sorted asset order and estimates the covariance matrix using
// sample covariance or Ledoit-Wolf linear shrinkage toward the constant-variance
// scaled identity target (mu * I).
//
// If cfg.Shrinkage is non-nil, its value in [0, 1] overrides the analytical
// Ledoit-Wolf intensity. After estimation the matrix is passed through
// linalg.RepairPSD so positive semi-definiteness and any adjustment are
// explicitly reported via PSDRepair and Warnings.
func EstimateCovariance(named map[string]ReturnSeries, cfg config.CovarianceConfig) (CovarianceResult, error) {
	if err := cfg.Estimator.Validate(); err != nil {
		return CovarianceResult{}, fmt.Errorf("%w: %v", ErrInvalidInput, err)
	}
	if cfg.Shrinkage != nil {
		s := *cfg.Shrinkage
		if !isFinite(s) || s < 0 || s > 1 {
			return CovarianceResult{}, fmt.Errorf("%w: shrinkage must be in [0, 1]", ErrInvalidInput)
		}
	}

	dates, rows, assets, err := AlignReturnSeries(named)
	if err != nil {
		return CovarianceResult{}, err
	}
	t := len(dates)
	n := len(assets)
	if t < 2 {
		return CovarianceResult{}, fmt.Errorf("%w: covariance requires at least 2 aligned observations", ErrInsufficientData)
	}

	flat := make([]float64, t*n)
	for i, row := range rows {
		copy(flat[i*n:(i+1)*n], row)
	}
	obs, err := linalg.NewMatrix(t, n, flat)
	if err != nil {
		return CovarianceResult{}, err
	}

	sampleCov, err := linalg.CovarianceMatrix(obs)
	if err != nil {
		return CovarianceResult{}, err
	}

	est := sampleCov
	alpha := 0.0
	var warnings []fin.Warning

	if cfg.Estimator == config.CovarianceLedoitWolf || cfg.Shrinkage != nil {
		target, err := scaledIdentityTarget(sampleCov)
		if err != nil {
			return CovarianceResult{}, err
		}
		if cfg.Shrinkage != nil {
			alpha = *cfg.Shrinkage
		} else {
			alpha = ledoitWolfIntensity(obs, sampleCov, target)
		}
		est, err = linalg.Shrink(sampleCov, target, alpha)
		if err != nil {
			return CovarianceResult{}, err
		}
	}

	psd, err := linalg.RepairPSDWithFloor(est, 0)
	if err != nil {
		return CovarianceResult{}, err
	}
	if psd.Repaired {
		warnings = append(warnings, fin.Warning{
			Code:     "COVARIANCE_PSD_REPAIRED",
			Message:  fmt.Sprintf("repaired covariance matrix via %s (minEig %g -> %g, frobeniusDelta=%g)", psd.Method, psd.MinEigenvalueBefore, psd.MinEigenvalueAfter, psd.FrobeniusDelta),
			Severity: fin.SeverityWarn,
		})
	}

	var corr linalg.Matrix
	hasCorr := false
	c, err := linalg.CorrelationMatrix(psd.Matrix)
	if err != nil {
		warnings = append(warnings, fin.Warning{
			Code:     "CORRELATION_UNDEFINED",
			Message:  fmt.Sprintf("correlation matrix could not be derived: %v", err),
			Severity: fin.SeverityWarn,
		})
	} else {
		corr = c
		hasCorr = true
	}

	return CovarianceResult{
		Assets:         assets,
		Matrix:         psd.Matrix,
		Correlation:    corr,
		HasCorrelation: hasCorr,
		Estimator:      cfg.Estimator,
		ShrinkageAlpha: alpha,
		PSDRepair:      psd,
		Observations:   t,
		StartDate:      dates[0],
		EndDate:        dates[t-1],
		Warnings:       warnings,
	}, nil
}

// scaledIdentityTarget constructs mu * I where mu = trace(S) / n.
func scaledIdentityTarget(sampleCov linalg.Matrix) (linalg.Matrix, error) {
	n := sampleCov.Rows()
	trace := 0.0
	for i := 0; i < n; i++ {
		v, err := sampleCov.At(i, i)
		if err != nil {
			return linalg.Matrix{}, err
		}
		trace += v
	}
	mu := trace / float64(n)
	target, err := linalg.Zeros(n, n)
	if err != nil {
		return linalg.Matrix{}, err
	}
	for i := 0; i < n; i++ {
		if err := target.Set(i, i, mu); err != nil {
			return linalg.Matrix{}, err
		}
	}
	return target, nil
}

// ledoitWolfIntensity computes the analytical Ledoit & Wolf (2004) optimal
// shrinkage intensity delta* in [0, 1] for shrinking the sample covariance S
// toward the scaled identity target F = mu * I:
//
//	delta* = clamp(b^2 / d^2, 0, 1)
//
// where d^2 = ||S - F||_F^2 / n and b^2 = min(b_bar^2, d^2) using demeaned
// observations X_c with sample covariance S_mle = X_c^T X_c / T.
func ledoitWolfIntensity(obs, sampleCov, target linalg.Matrix) float64 {
	t := obs.Rows()
	n := obs.Cols()
	if t < 2 || n < 1 {
		return 0
	}
	raw := obs.Data()
	means := make([]float64, n)
	for i := 0; i < t; i++ {
		rowOff := i * n
		for j := 0; j < n; j++ {
			means[j] += raw[rowOff+j]
		}
	}
	for j := 0; j < n; j++ {
		means[j] /= float64(t)
	}

	// Distance d^2 = ||S_sample - F||_F^2 / n (or using MLE covariance for exact LW2004 scale).
	sMLE := make([]float64, n*n)
	sScale := float64(t-1) / float64(t)
	sData := sampleCov.Data()
	fData := target.Data()
	for idx := range sData {
		sMLE[idx] = sData[idx] * sScale
	}
	fScale := fData[0] * sScale // trace(S_mle)/n

	d2 := 0.0
	for i := 0; i < n; i++ {
		for j := 0; j < n; j++ {
			fij := 0.0
			if i == j {
				fij = fScale
			}
			diff := sMLE[i*n+j] - fij
			d2 += diff * diff
		}
	}
	d2 /= float64(n)
	if d2 <= 0 || !isFinite(d2) {
		return 0
	}

	// b_bar^2 = (1 / (n * T^2)) * sum_{k=1}^T ||x_k x_k^T - S_mle||_F^2
	bBar2 := 0.0
	xc := make([]float64, n)
	for k := 0; k < t; k++ {
		rowOff := k * n
		for j := 0; j < n; j++ {
			xc[j] = raw[rowOff+j] - means[j]
		}
		term := 0.0
		for i := 0; i < n; i++ {
			xci := xc[i]
			for j := 0; j < n; j++ {
				diff := xci*xc[j] - sMLE[i*n+j]
				term += diff * diff
			}
		}
		bBar2 += term
	}
	bBar2 /= float64(n) * float64(t) * float64(t)
	if !isFinite(bBar2) || bBar2 <= 0 {
		return 0
	}

	delta := bBar2 / d2
	if delta > 1 {
		return 1
	}
	if delta < 0 {
		return 0
	}
	return delta
}
