// Copyright 2026 doguhanniltextra
// SPDX-License-Identifier: Apache-2.0

package linalg

import (
	"errors"
	"math"
)

const (
	// DefaultSymmetryTol is the default element-wise tolerance |A_ij - A_ji|
	// within which a square matrix is treated as numerically symmetric.
	DefaultSymmetryTol = 1e-10

	// DefaultPSDTol is the default minimum pivot / eigenvalue threshold used for
	// Cholesky positive-definiteness checks and eigenvalue clipping in RepairPSD.
	DefaultPSDTol = 1e-12
)

var (
	// ErrInvalidDimension is returned when matrix or vector dimensions are empty or mismatched.
	ErrInvalidDimension = errors.New("invalid matrix or vector dimension")

	// ErrNotSquare is returned when a square matrix is required.
	ErrNotSquare = errors.New("matrix must be square")

	// ErrNotSymmetric is returned when a matrix is asymmetric beyond tolerance.
	ErrNotSymmetric = errors.New("matrix is not symmetric")

	// ErrNotPositiveDefinite is returned when Cholesky encounters a non-positive pivot.
	ErrNotPositiveDefinite = errors.New("matrix is not positive definite")

	// ErrSingularMatrix is returned when a matrix is singular or rank-deficient.
	ErrSingularMatrix = errors.New("matrix is singular")

	// ErrNonFinite is returned when any element is NaN or ±Inf.
	ErrNonFinite = errors.New("non-finite value")

	// ErrInvalidParameter is returned when a tolerance or shrinkage parameter is out of range.
	ErrInvalidParameter = errors.New("invalid parameter")
)

func isFinite(x float64) bool {
	return !math.IsNaN(x) && !math.IsInf(x, 0)
}
