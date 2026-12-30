// Copyright 2026 doguhanniltextra
// SPDX-License-Identifier: Apache-2.0

package stats

import (
	"fmt"
	"math"
)

// Welford maintains numerically stable streaming count, min, max, mean, and
// variance in O(1) memory using Welford's online algorithm.
// The zero value is an empty accumulator ready for use.
type Welford struct {
	count int
	mean  float64
	m2    float64
	min   float64
	max   float64
}

// Add incorporates a single finite observation into the accumulator.
// Non-finite inputs or intermediate overflows return ErrNonFinite without
// modifying the accumulator state.
func (w *Welford) Add(x float64) error {
	if !isFinite(x) {
		return fmt.Errorf("%w: cannot add non-finite value", ErrNonFinite)
	}
	if w.count == 0 {
		w.count = 1
		w.mean = x
		w.m2 = 0
		w.min = x
		w.max = x
		return nil
	}

	nextCount := w.count + 1
	delta := x - w.mean
	nextMean := w.mean + delta/float64(nextCount)
	delta2 := x - nextMean
	nextM2 := w.m2 + delta*delta2
	if !isFinite(nextMean) || !isFinite(nextM2) {
		return fmt.Errorf("%w: welford update overflow", ErrNonFinite)
	}
	if nextM2 < 0 {
		nextM2 = 0
	}

	w.count = nextCount
	w.mean = nextMean
	w.m2 = nextM2
	if x < w.min {
		w.min = x
	}
	if x > w.max {
		w.max = x
	}
	return nil
}

// AddSlice validates and incorporates all elements of xs.
// If any element is non-finite, the accumulator is left unchanged.
func (w *Welford) AddSlice(xs []float64) error {
	if err := checkFiniteSlice(xs); err != nil {
		return err
	}
	snapshot := *w
	for _, x := range xs {
		if err := w.Add(x); err != nil {
			*w = snapshot
			return err
		}
	}
	return nil
}

// Merge combines another Welford accumulator into w using Chan's parallel
// update formula. If merging overflows float64, ErrNonFinite is returned and w
// is left unchanged.
func (w *Welford) Merge(other Welford) error {
	if other.count == 0 {
		return nil
	}
	if !isFinite(other.mean) || !isFinite(other.m2) || !isFinite(other.min) || !isFinite(other.max) {
		return fmt.Errorf("%w: cannot merge non-finite accumulator", ErrNonFinite)
	}
	if w.count == 0 {
		*w = other
		return nil
	}

	total := w.count + other.count
	delta := other.mean - w.mean
	nfA := float64(w.count)
	nfB := float64(other.count)
	nfTotal := float64(total)

	nextMean := w.mean + delta*(nfB/nfTotal)
	nextM2 := w.m2 + other.m2 + delta*delta*(nfA*nfB/nfTotal)
	if !isFinite(nextMean) || !isFinite(nextM2) {
		return fmt.Errorf("%w: welford merge overflow", ErrNonFinite)
	}
	if nextM2 < 0 {
		nextM2 = 0
	}

	w.count = total
	w.mean = nextMean
	w.m2 = nextM2
	if other.min < w.min {
		w.min = other.min
	}
	if other.max > w.max {
		w.max = other.max
	}
	return nil
}

// Count returns the number of observations added so far.
func (w Welford) Count() int {
	return w.count
}

// Min returns the minimum observed value, or ErrEmptyInput if Count is 0.
func (w Welford) Min() (float64, error) {
	if w.count == 0 {
		return 0, ErrEmptyInput
	}
	return w.min, nil
}

// Max returns the maximum observed value, or ErrEmptyInput if Count is 0.
func (w Welford) Max() (float64, error) {
	if w.count == 0 {
		return 0, ErrEmptyInput
	}
	return w.max, nil
}

// Mean returns the running arithmetic mean, or ErrEmptyInput if Count is 0.
func (w Welford) Mean() (float64, error) {
	if w.count == 0 {
		return 0, ErrEmptyInput
	}
	return w.mean, nil
}

// SampleVariance returns the unbiased sample variance (divisor n-1).
// It returns ErrEmptyInput when Count is 0 and ErrInsufficientData when Count is 1.
func (w Welford) SampleVariance() (float64, error) {
	if w.count == 0 {
		return 0, ErrEmptyInput
	}
	if w.count < 2 {
		return 0, fmt.Errorf("%w: sample variance requires at least 2 observations", ErrInsufficientData)
	}
	v := w.m2 / float64(w.count-1)
	if v < 0 {
		v = 0
	}
	return v, nil
}

// PopulationVariance returns the population variance (divisor n).
// It returns ErrEmptyInput when Count is 0 and 0 when Count is 1.
func (w Welford) PopulationVariance() (float64, error) {
	if w.count == 0 {
		return 0, ErrEmptyInput
	}
	v := w.m2 / float64(w.count)
	if v < 0 {
		v = 0
	}
	return v, nil
}

// SampleStdDev returns the square root of SampleVariance.
func (w Welford) SampleStdDev() (float64, error) {
	v, err := w.SampleVariance()
	if err != nil {
		return 0, err
	}
	return math.Sqrt(v), nil
}

// PopulationStdDev returns the square root of PopulationVariance.
func (w Welford) PopulationStdDev() (float64, error) {
	v, err := w.PopulationVariance()
	if err != nil {
		return 0, err
	}
	return math.Sqrt(v), nil
}
