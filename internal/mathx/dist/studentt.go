// Copyright 2026 doguhanniltextra
// SPDX-License-Identifier: Apache-2.0

package dist

import (
	"fmt"
	"math"
)

// StudentT represents a standard Student-t distribution with DoF > 0 degrees of freedom.
// Its mean is 0 for DoF > 1 and its variance is DoF/(DoF - 2) for DoF > 2.
type StudentT struct {
	DoF float64
}

// NewStudentT constructs a StudentT distribution after validating DoF > 0.
func NewStudentT(dof float64) (StudentT, error) {
	if !isFinite(dof) {
		return StudentT{}, fmt.Errorf("%w: student-t DoF must be finite", ErrNonFinite)
	}
	if dof <= 0 {
		return StudentT{}, fmt.Errorf("%w: student-t DoF must be > 0", ErrInvalidParameter)
	}
	return StudentT{DoF: dof}, nil
}

// PDF returns the probability density at x.
func (t StudentT) PDF(x float64) (float64, error) {
	if math.IsNaN(x) {
		return 0, fmt.Errorf("%w: x is NaN", ErrNonFinite)
	}
	if math.IsInf(x, 0) {
		return 0, nil
	}
	lgNum, _ := math.Lgamma(0.5 * (t.DoF + 1.0))
	lgDen, _ := math.Lgamma(0.5 * t.DoF)
	logCoeff := lgNum - lgDen - 0.5*math.Log(t.DoF*math.Pi)
	logKern := -0.5 * (t.DoF + 1.0) * math.Log1p((x*x)/t.DoF)
	return math.Exp(logCoeff + logKern), nil
}

// CDF returns the cumulative distribution function P(X <= x).
func (t StudentT) CDF(x float64) (float64, error) {
	if math.IsNaN(x) {
		return 0, fmt.Errorf("%w: x is NaN", ErrNonFinite)
	}
	if math.IsInf(x, -1) {
		return 0, nil
	}
	if math.IsInf(x, 1) {
		return 1, nil
	}
	if x == 0 {
		return 0.5, nil
	}
	bt := betaInc(0.5*t.DoF, 0.5, t.DoF/(t.DoF+x*x))
	if x > 0 {
		return 1.0 - 0.5*bt, nil
	}
	return 0.5 * bt, nil
}

// InvCDF returns the p-quantile for p strictly in (0, 1) using bracketed root finding.
func (t StudentT) InvCDF(p float64) (float64, error) {
	if !isFinite(p) {
		return 0, fmt.Errorf("%w: probability p must be finite", ErrNonFinite)
	}
	if p <= 0 || p >= 1 {
		return 0, fmt.Errorf("%w: probability p must be in (0, 1)", ErrInvalidParameter)
	}
	if p == 0.5 {
		return 0, nil
	}

	// Symmetry: work on upper half p > 0.5 then negate if p < 0.5.
	target := p
	negate := false
	if p < 0.5 {
		target = 1.0 - p
		negate = true
	}

	lo := 0.0
	hi := stdNormInvCDF(target)
	if hi < 1.0 {
		hi = 1.0
	}
	for {
		cdfHi, _ := t.CDF(hi)
		if cdfHi >= target {
			break
		}
		lo = hi
		hi *= 2.0
	}

	x := 0.5 * (lo + hi)
	for iter := 0; iter < 80; iter++ {
		cdf, _ := t.CDF(x)
		err := cdf - target
		if math.Abs(err) <= 1e-13 || (hi-lo) <= 1e-13*(1.0+math.Abs(x)) {
			break
		}
		if err < 0 {
			lo = x
		} else {
			hi = x
		}
		pdf, _ := t.PDF(x)
		if pdf > 1e-300 {
			cand := x - err/pdf
			if cand > lo && cand < hi {
				x = cand
				continue
			}
		}
		x = 0.5 * (lo + hi)
	}

	if negate {
		return -x, nil
	}
	return x, nil
}

// Sample draws a standard Student-t variate Z / sqrt(V / DoF).
func (t StudentT) Sample(src Source) float64 {
	z := src.NormFloat64()
	v := 2.0 * sampleGamma(0.5*t.DoF, src)
	return z / math.Sqrt(v/t.DoF)
}

// SampleStandardized draws a Student-t variate scaled to unit variance (requires DoF > 2).
func (t StudentT) SampleStandardized(src Source) (float64, error) {
	if t.DoF <= 2 {
		return 0, fmt.Errorf("%w: unit-variance Student-t requires DoF > 2", ErrInvalidParameter)
	}
	scale := math.Sqrt((t.DoF - 2.0) / t.DoF)
	return t.Sample(src) * scale, nil
}
