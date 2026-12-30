// Copyright 2026 doguhanniltextra
// SPDX-License-Identifier: Apache-2.0

package dist

import (
	"fmt"
	"math"
)

// Normal represents a normal (Gaussian) distribution with location Mean and scale StdDev > 0.
type Normal struct {
	Mean   float64
	StdDev float64
}

// NewNormal constructs a Normal distribution after validating its parameters.
func NewNormal(mean, stdDev float64) (Normal, error) {
	if !isFinite(mean) || !isFinite(stdDev) {
		return Normal{}, fmt.Errorf("%w: normal parameters must be finite", ErrNonFinite)
	}
	if stdDev <= 0 {
		return Normal{}, fmt.Errorf("%w: normal stdDev must be > 0", ErrInvalidParameter)
	}
	return Normal{Mean: mean, StdDev: stdDev}, nil
}

// PDF returns the probability density at x.
func (n Normal) PDF(x float64) (float64, error) {
	if math.IsNaN(x) {
		return 0, fmt.Errorf("%w: x is NaN", ErrNonFinite)
	}
	if math.IsInf(x, 0) {
		return 0, nil
	}
	z := (x - n.Mean) / n.StdDev
	return math.Exp(-0.5*z*z) / (n.StdDev * math.Sqrt(2.0*math.Pi)), nil
}

// CDF returns the cumulative distribution function P(X <= x).
func (n Normal) CDF(x float64) (float64, error) {
	if math.IsNaN(x) {
		return 0, fmt.Errorf("%w: x is NaN", ErrNonFinite)
	}
	if math.IsInf(x, -1) {
		return 0, nil
	}
	if math.IsInf(x, 1) {
		return 1, nil
	}
	z := (x - n.Mean) / (n.StdDev * math.Sqrt2)
	return 0.5 * math.Erfc(-z), nil
}

// InvCDF returns the p-quantile for p strictly in (0, 1).
func (n Normal) InvCDF(p float64) (float64, error) {
	if !isFinite(p) {
		return 0, fmt.Errorf("%w: probability p must be finite", ErrNonFinite)
	}
	if p <= 0 || p >= 1 {
		return 0, fmt.Errorf("%w: probability p must be in (0, 1)", ErrInvalidParameter)
	}
	z := stdNormInvCDF(p)
	return n.Mean + n.StdDev*z, nil
}

// Sample draws a variate from the distribution using src.
func (n Normal) Sample(src Source) float64 {
	return n.Mean + n.StdDev*src.NormFloat64()
}

// Acklam's rational approximation refined with one Halley step.
func stdNormInvCDF(p float64) float64 {
	const (
		a1 = -3.969683028665376e+01
		a2 = 2.209460984245205e+02
		a3 = -2.759285104469687e+02
		a4 = 1.383577518672690e+02
		a5 = -3.066479806614716e+01
		a6 = 2.506628277459239e+00

		b1 = -5.447609879822406e+01
		b2 = 1.615858368580409e+02
		b3 = -1.556989798598866e+02
		b4 = 6.680131188771972e+01
		b5 = -1.328068155288572e+01

		c1 = -7.784894002430293e-03
		c2 = -3.223964580411365e-01
		c3 = -2.400758277161838e+00
		c4 = -2.549732539343734e+00
		c5 = 4.374664141464968e+00
		c6 = 2.938163982698783e+00

		d1 = 7.784695709041462e-03
		d2 = 3.224671290700398e-01
		d3 = 2.445134137142996e+00
		d4 = 3.754408661907416e+00

		pLow  = 0.02425
		pHigh = 1.0 - pLow
	)

	var x float64
	switch {
	case p < pLow:
		q := math.Sqrt(-2.0 * math.Log(p))
		x = (((((c1*q+c2)*q+c3)*q+c4)*q+c5)*q + c6) /
			((((d1*q+d2)*q+d3)*q+d4)*q + 1.0)
	case p <= pHigh:
		q := p - 0.5
		r := q * q
		x = (((((a1*r+a2)*r+a3)*r+a4)*r+a5)*r + a6) * q /
			(((((b1*r+b2)*r+b3)*r+b4)*r+b5)*r + 1.0)
	default:
		q := math.Sqrt(-2.0 * math.Log(1.0-p))
		x = -(((((c1*q+c2)*q+c3)*q+c4)*q+c5)*q + c6) /
			((((d1*q+d2)*q+d3)*q+d4)*q + 1.0)
	}

	// One Halley refinement step for near-machine-precision accuracy.
	e := 0.5*math.Erfc(-x/math.Sqrt2) - p
	u := e * math.Sqrt(2.0*math.Pi) * math.Exp(0.5*x*x)
	return x - u/(1.0+0.5*x*u)
}
