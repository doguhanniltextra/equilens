// Copyright 2026 doguhanniltextra
// SPDX-License-Identifier: Apache-2.0

package stats

import (
	"fmt"
	"math"
)

// Sum returns the Neumaier-compensated sum of xs.
// An empty slice returns 0 with a nil error. Non-finite elements or a sum
// that overflows float64 return ErrNonFinite.
func Sum(xs []float64) (float64, error) {
	if err := checkFiniteSlice(xs); err != nil {
		return 0, err
	}
	res := neumaierSum(xs)
	if !isFinite(res) {
		return 0, fmt.Errorf("%w: sum overflow", ErrNonFinite)
	}
	return res, nil
}

// Mean returns the arithmetic mean of xs using compensated summation.
// If the direct sum overflows float64, it falls back to a scaled summation so
// large finite inputs do not spuriously overflow.
func Mean(xs []float64) (float64, error) {
	if len(xs) == 0 {
		return 0, ErrEmptyInput
	}
	if err := checkFiniteSlice(xs); err != nil {
		return 0, err
	}
	sum := neumaierSum(xs)
	if isFinite(sum) {
		return sum / float64(len(xs)), nil
	}

	// Fallback to max-magnitude scaling when direct sum overflows.
	scale := 0.0
	for _, x := range xs {
		if ax := math.Abs(x); ax > scale {
			scale = ax
		}
	}
	if scale == 0 {
		return 0, nil
	}
	scaledSum := 0.0
	c := 0.0
	for _, x := range xs {
		v := x / scale
		t := scaledSum + v
		if math.Abs(scaledSum) >= math.Abs(v) {
			c += (scaledSum - t) + v
		} else {
			c += (v - t) + scaledSum
		}
		scaledSum = t
	}
	mean := ((scaledSum + c) / float64(len(xs))) * scale
	if !isFinite(mean) {
		return 0, fmt.Errorf("%w: mean overflow", ErrNonFinite)
	}
	return mean, nil
}

func neumaierSum(xs []float64) float64 {
	sum := 0.0
	c := 0.0
	for _, x := range xs {
		t := sum + x
		if math.Abs(sum) >= math.Abs(x) {
			c += (sum - t) + x
		} else {
			c += (x - t) + sum
		}
		sum = t
	}
	return sum + c
}
