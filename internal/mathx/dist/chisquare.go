// Copyright 2026 doguhanniltextra
// SPDX-License-Identifier: Apache-2.0

package dist

import (
	"fmt"
	"math"
)

// ChiSquare represents a chi-square distribution with DoF > 0 degrees of freedom.
type ChiSquare struct {
	DoF float64
}

// NewChiSquare constructs a ChiSquare distribution after validating DoF > 0.
func NewChiSquare(dof float64) (ChiSquare, error) {
	if !isFinite(dof) {
		return ChiSquare{}, fmt.Errorf("%w: chi-square DoF must be finite", ErrNonFinite)
	}
	if dof <= 0 {
		return ChiSquare{}, fmt.Errorf("%w: chi-square DoF must be > 0", ErrInvalidParameter)
	}
	return ChiSquare{DoF: dof}, nil
}

// PDF returns the probability density at x.
func (c ChiSquare) PDF(x float64) (float64, error) {
	if math.IsNaN(x) {
		return 0, fmt.Errorf("%w: x is NaN", ErrNonFinite)
	}
	if x < 0 || math.IsInf(x, 1) {
		return 0, nil
	}
	if x == 0 {
		if c.DoF < 2 {
			return math.Inf(1), nil
		}
		if c.DoF == 2 {
			return 0.5, nil
		}
		return 0, nil
	}
	halfK := 0.5 * c.DoF
	lg, _ := math.Lgamma(halfK)
	return math.Exp((halfK-1.0)*math.Log(x) - 0.5*x - halfK*math.Ln2 - lg), nil
}

// CDF returns the cumulative distribution function P(X <= x).
func (c ChiSquare) CDF(x float64) (float64, error) {
	if math.IsNaN(x) {
		return 0, fmt.Errorf("%w: x is NaN", ErrNonFinite)
	}
	if x <= 0 {
		return 0, nil
	}
	if math.IsInf(x, 1) {
		return 1, nil
	}
	p, _ := gammaPQ(0.5*c.DoF, 0.5*x)
	return p, nil
}

// Survival returns the upper-tail probability P(X > x) = 1 - CDF(x),
// useful for p-values in likelihood-ratio tests without catastrophic cancellation.
func (c ChiSquare) Survival(x float64) (float64, error) {
	if math.IsNaN(x) {
		return 0, fmt.Errorf("%w: x is NaN", ErrNonFinite)
	}
	if x <= 0 {
		return 1, nil
	}
	if math.IsInf(x, 1) {
		return 0, nil
	}
	_, q := gammaPQ(0.5*c.DoF, 0.5*x)
	return q, nil
}

// Sample draws a chi-square variate using Marsaglia-Tsang gamma sampling.
func (c ChiSquare) Sample(src Source) float64 {
	return 2.0 * sampleGamma(0.5*c.DoF, src)
}

// sampleGamma draws from Gamma(shape=a, scale=1) using Marsaglia-Tsang.
func sampleGamma(a float64, src Source) float64 {
	if a < 1.0 {
		u := 0.0
		for u == 0 {
			u = src.Float64()
		}
		return sampleGamma(a+1.0, src) * math.Pow(u, 1.0/a)
	}
	d := a - 1.0/3.0
	c := 1.0 / math.Sqrt(9.0*d)
	for {
		var x, v float64
		for {
			x = src.NormFloat64()
			v = 1.0 + c*x
			if v > 0 {
				break
			}
		}
		v = v * v * v
		u := src.Float64()
		if u < 1.0-0.0331*x*x*x*x {
			return d * v
		}
		if math.Log(u) < 0.5*x*x+d*(1.0-v+math.Log(v)) {
			return d * v
		}
	}
}
