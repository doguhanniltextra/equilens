// Copyright 2026 doguhanniltextra
// SPDX-License-Identifier: Apache-2.0

package stats

import (
	"fmt"
	"math"
	"slices"
)

// Quantile returns the p-quantile (p in [0, 1]) of xs using Hyndman & Fan
// Type 7 linear interpolation, without modifying xs.
func Quantile(xs []float64, p float64) (float64, error) {
	if !isFinite(p) || p < 0 || p > 1 {
		return 0, fmt.Errorf("%w: quantile p must be in [0, 1]", ErrInvalidParameter)
	}
	sorted, err := sortedCopy(xs)
	if err != nil {
		return 0, err
	}
	return quantileSorted(sorted, p), nil
}

// Percentile returns the pct-th percentile (pct in [0, 100]) of xs using
// Hyndman & Fan Type 7 linear interpolation, without modifying xs.
func Percentile(xs []float64, pct float64) (float64, error) {
	if !isFinite(pct) || pct < 0 || pct > 100 {
		return 0, fmt.Errorf("%w: percentile must be in [0, 100]", ErrInvalidParameter)
	}
	return Quantile(xs, pct/100)
}

// Median returns the 0.5 quantile of xs without modifying xs.
func Median(xs []float64) (float64, error) {
	return Quantile(xs, 0.5)
}

// IQR returns the interquartile range (Q3 - Q1, i.e., 0.75 quantile minus
// 0.25 quantile) of xs without modifying xs.
func IQR(xs []float64) (float64, error) {
	sorted, err := sortedCopy(xs)
	if err != nil {
		return 0, err
	}
	return quantileSorted(sorted, 0.75) - quantileSorted(sorted, 0.25), nil
}

// TrimmedMean returns the arithmetic mean of xs after trimming floor(n * proportion)
// observations from both the lower and upper tails. proportion must be in [0, 0.5).
// The caller's slice is not modified.
func TrimmedMean(xs []float64, proportion float64) (float64, error) {
	if !isFinite(proportion) || proportion < 0 || proportion >= 0.5 {
		return 0, fmt.Errorf("%w: trim proportion must be in [0, 0.5)", ErrInvalidParameter)
	}
	sorted, err := sortedCopy(xs)
	if err != nil {
		return 0, err
	}
	n := len(sorted)
	k := int(math.Floor(float64(n) * proportion))
	if n-2*k <= 0 {
		return 0, fmt.Errorf("%w: trim proportion leaves no observations", ErrInvalidParameter)
	}
	return Mean(sorted[k : n-k])
}

func sortedCopy(xs []float64) ([]float64, error) {
	if len(xs) == 0 {
		return nil, ErrEmptyInput
	}
	if err := checkFiniteSlice(xs); err != nil {
		return nil, err
	}
	sorted := append([]float64(nil), xs...)
	slices.Sort(sorted)
	return sorted, nil
}

func quantileSorted(sorted []float64, p float64) float64 {
	n := len(sorted)
	if n == 1 {
		return sorted[0]
	}
	h := float64(n-1) * p
	i := int(math.Floor(h))
	if i >= n-1 {
		return sorted[n-1]
	}
	f := h - float64(i)
	return sorted[i] + f*(sorted[i+1]-sorted[i])
}
