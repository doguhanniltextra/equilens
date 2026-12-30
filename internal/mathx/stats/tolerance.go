// Copyright 2026 doguhanniltextra
// SPDX-License-Identifier: Apache-2.0

package stats

import (
	"fmt"
	"math"
)

// CheckTolerance validates that absTol and relTol are finite and non-negative.
func CheckTolerance(absTol, relTol float64) error {
	if !isFinite(absTol) || !isFinite(relTol) || absTol < 0 || relTol < 0 {
		return fmt.Errorf("%w: tolerances must be finite and non-negative", ErrInvalidParameter)
	}
	return nil
}

// AlmostEqual reports whether a and b are equal within the given absolute and
// relative tolerances:
//
//	|a - b| <= max(absTol, relTol * max(|a|, |b|))
//
// Special cases:
//   - If absTol or relTol is negative or non-finite, AlmostEqual returns false.
//   - If either a or b is NaN, AlmostEqual returns false.
//   - If a and b are infinities of the same sign, AlmostEqual returns true;
//     infinities of opposite sign or mixed with finite values return false.
func AlmostEqual(a, b, absTol, relTol float64) bool {
	if CheckTolerance(absTol, relTol) != nil {
		return false
	}
	if math.IsNaN(a) || math.IsNaN(b) {
		return false
	}
	if math.IsInf(a, 0) || math.IsInf(b, 0) {
		return a == b
	}
	diff := math.Abs(a - b)
	scale := math.Max(math.Abs(a), math.Abs(b))
	return diff <= math.Max(absTol, relTol*scale)
}
