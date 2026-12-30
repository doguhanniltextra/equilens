// Copyright 2026 doguhanniltextra
// SPDX-License-Identifier: Apache-2.0

package stats

import (
	"errors"
	"fmt"
	"math"
)

var (
	// ErrEmptyInput is returned when a summary statistic is requested on an empty slice or accumulator.
	ErrEmptyInput = errors.New("empty input")

	// ErrInsufficientData is returned when the sample size is too small for the requested statistic.
	ErrInsufficientData = errors.New("insufficient data")

	// ErrInvalidParameter is returned when a caller passes an out-of-range parameter (such as quantile p or trim proportion).
	ErrInvalidParameter = errors.New("invalid parameter")

	// ErrNonFinite is returned when an input contains NaN or ±Inf, or an intermediate/result overflows to non-finite.
	ErrNonFinite = errors.New("non-finite value")

	// ErrZeroVariance is returned when a standardized higher moment is requested on a constant series.
	ErrZeroVariance = errors.New("zero variance")
)

func isFinite(x float64) bool {
	return !math.IsNaN(x) && !math.IsInf(x, 0)
}

func checkFiniteSlice(xs []float64) error {
	for i, x := range xs {
		if !isFinite(x) {
			return fmt.Errorf("%w at index %d", ErrNonFinite, i)
		}
	}
	return nil
}
