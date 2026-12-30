// Copyright 2026 doguhanniltextra
// SPDX-License-Identifier: Apache-2.0

package dist

import (
	"errors"
	"math"
)

var (
	// ErrInvalidParameter is returned when a distribution parameter or domain argument is invalid.
	ErrInvalidParameter = errors.New("invalid distribution parameter")

	// ErrNonFinite is returned when a parameter or evaluation argument is NaN or infinite where finite is required.
	ErrNonFinite = errors.New("non-finite value")
)

// Source provides uniform [0, 1) and standard normal variates for distribution sampling.
// *rng.Stream satisfies this interface.
type Source interface {
	Float64() float64
	NormFloat64() float64
}

func isFinite(x float64) bool {
	return !math.IsNaN(x) && !math.IsInf(x, 0)
}
