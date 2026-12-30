// Copyright 2026 doguhanniltextra
// SPDX-License-Identifier: Apache-2.0

package stats

import (
	"fmt"
	"math"
)

// SampleVariance returns the unbiased sample variance of xs using Bessel's
// correction (divisor n-1). It requires at least 2 observations.
func SampleVariance(xs []float64) (float64, error) {
	return varianceWithDDOF(xs, 1, 2)
}

// PopulationVariance returns the population variance of xs (divisor n).
// It requires at least 1 observation; a single-element slice returns 0.
func PopulationVariance(xs []float64) (float64, error) {
	return varianceWithDDOF(xs, 0, 1)
}

// SampleStdDev returns the sample standard deviation (square root of SampleVariance).
func SampleStdDev(xs []float64) (float64, error) {
	v, err := SampleVariance(xs)
	if err != nil {
		return 0, err
	}
	return math.Sqrt(v), nil
}

// PopulationStdDev returns the population standard deviation (square root of PopulationVariance).
func PopulationStdDev(xs []float64) (float64, error) {
	v, err := PopulationVariance(xs)
	if err != nil {
		return 0, err
	}
	return math.Sqrt(v), nil
}

// Skewness returns the bias-corrected Fisher-Pearson sample skewness (G1).
// It requires at least 3 observations and non-zero sample variance.
func Skewness(xs []float64) (float64, error) {
	n := len(xs)
	if n == 0 {
		return 0, ErrEmptyInput
	}
	if n < 3 {
		return 0, fmt.Errorf("%w: skewness requires at least 3 observations", ErrInsufficientData)
	}
	mean, sd, err := meanAndSampleSD(xs)
	if err != nil {
		return 0, err
	}
	if sd == 0 {
		return 0, ErrZeroVariance
	}

	sum3 := 0.0
	c := 0.0
	for _, x := range xs {
		z := (x - mean) / sd
		z3 := z * z * z
		t := sum3 + z3
		if math.Abs(sum3) >= math.Abs(z3) {
			c += (sum3 - t) + z3
		} else {
			c += (z3 - t) + sum3
		}
		sum3 = t
	}
	nf := float64(n)
	res := (nf / ((nf - 1) * (nf - 2))) * (sum3 + c)
	if !isFinite(res) {
		return 0, fmt.Errorf("%w: skewness overflow", ErrNonFinite)
	}
	return res, nil
}

// ExcessKurtosis returns the bias-corrected sample excess kurtosis (G2),
// where a normal distribution has an excess kurtosis of 0.
// It requires at least 4 observations and non-zero sample variance.
func ExcessKurtosis(xs []float64) (float64, error) {
	n := len(xs)
	if n == 0 {
		return 0, ErrEmptyInput
	}
	if n < 4 {
		return 0, fmt.Errorf("%w: excess kurtosis requires at least 4 observations", ErrInsufficientData)
	}
	mean, sd, err := meanAndSampleSD(xs)
	if err != nil {
		return 0, err
	}
	if sd == 0 {
		return 0, ErrZeroVariance
	}

	sum4 := 0.0
	c := 0.0
	for _, x := range xs {
		z := (x - mean) / sd
		z2 := z * z
		z4 := z2 * z2
		t := sum4 + z4
		if math.Abs(sum4) >= math.Abs(z4) {
			c += (sum4 - t) + z4
		} else {
			c += (z4 - t) + sum4
		}
		sum4 = t
	}
	nf := float64(n)
	term1 := (nf * (nf + 1) / ((nf - 1) * (nf - 2) * (nf - 3))) * (sum4 + c)
	term2 := (3 * (nf - 1) * (nf - 1)) / ((nf - 2) * (nf - 3))
	res := term1 - term2
	if !isFinite(res) {
		return 0, fmt.Errorf("%w: kurtosis overflow", ErrNonFinite)
	}
	return res, nil
}

func varianceWithDDOF(xs []float64, ddof int, minN int) (float64, error) {
	n := len(xs)
	if n == 0 {
		return 0, ErrEmptyInput
	}
	if n < minN {
		return 0, fmt.Errorf("%w: variance requires at least %d observations", ErrInsufficientData, minN)
	}
	mean, err := Mean(xs)
	if err != nil {
		return 0, err
	}
	if n == 1 {
		return 0, nil
	}

	maxDev := 0.0
	for _, x := range xs {
		if d := math.Abs(x - mean); d > maxDev {
			maxDev = d
		}
	}
	if maxDev == 0 {
		return 0, nil
	}
	if !isFinite(maxDev) {
		return 0, fmt.Errorf("%w: deviation overflow", ErrNonFinite)
	}

	// Scale deviations by maxDev so squaring cannot overflow prematurely.
	sumSq := 0.0
	c := 0.0
	for _, x := range xs {
		d := (x - mean) / maxDev
		sq := d * d
		t := sumSq + sq
		if math.Abs(sumSq) >= math.Abs(sq) {
			c += (sumSq - t) + sq
		} else {
			c += (sq - t) + sumSq
		}
		sumSq = t
	}
	v := ((sumSq + c) / float64(n-ddof)) * maxDev * maxDev
	if !isFinite(v) {
		return 0, fmt.Errorf("%w: variance overflow", ErrNonFinite)
	}
	if v < 0 {
		v = 0
	}
	return v, nil
}

func meanAndSampleSD(xs []float64) (float64, float64, error) {
	mean, err := Mean(xs)
	if err != nil {
		return 0, 0, err
	}
	v, err := SampleVariance(xs)
	if err != nil {
		return 0, 0, err
	}
	return mean, math.Sqrt(v), nil
}
