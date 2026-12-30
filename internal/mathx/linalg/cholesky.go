// Copyright 2026 doguhanniltextra
// SPDX-License-Identifier: Apache-2.0

package linalg

import (
	"fmt"
	"math"
)

// CheckSymmetric verifies that a is a non-empty square matrix whose off-diagonal
// entries satisfy |A_ij - A_ji| <= tol.
func CheckSymmetric(a Matrix, tol float64) error {
	if !isFinite(tol) || tol < 0 {
		return fmt.Errorf("%w: symmetry tolerance must be finite and non-negative", ErrInvalidParameter)
	}
	if a.rows <= 0 || a.cols <= 0 {
		return ErrInvalidDimension
	}
	if a.rows != a.cols {
		return fmt.Errorf("%w: got %dx%d", ErrNotSquare, a.rows, a.cols)
	}
	n := a.rows
	for i := 0; i < n; i++ {
		for j := i + 1; j < n; j++ {
			aij := a.data[i*n+j]
			aji := a.data[j*n+i]
			if !isFinite(aij) || !isFinite(aji) {
				return ErrNonFinite
			}
			if math.Abs(aij-aji) > tol {
				return fmt.Errorf("%w: |A[%d,%d] - A[%d,%d]| = %g > tol %g", ErrNotSymmetric, i, j, j, i, math.Abs(aij-aji), tol)
			}
		}
		if !isFinite(a.data[i*n+i]) {
			return ErrNonFinite
		}
	}
	return nil
}

// Symmetrize verifies symmetry within tol and returns a new matrix with
// exact symmetry (A + A^T) / 2.
func Symmetrize(a Matrix, tol float64) (Matrix, error) {
	if err := CheckSymmetric(a, tol); err != nil {
		return Matrix{}, err
	}
	n := a.rows
	out := a.Clone()
	for i := 0; i < n; i++ {
		for j := i + 1; j < n; j++ {
			avg := 0.5 * (out.data[i*n+j] + out.data[j*n+i])
			out.data[i*n+j] = avg
			out.data[j*n+i] = avg
		}
	}
	return out, nil
}

// Cholesky computes the lower-triangular Cholesky factor L such that A = L * L^T.
// A must be square, symmetric within DefaultSymmetryTol, and strictly positive
// definite with pivots > DefaultPSDTol. The input matrix is never modified.
func Cholesky(a Matrix) (Matrix, error) {
	sym, err := Symmetrize(a, DefaultSymmetryTol)
	if err != nil {
		return Matrix{}, err
	}
	n := sym.rows
	l, _ := Zeros(n, n)

	for i := 0; i < n; i++ {
		for j := 0; j <= i; j++ {
			sum := sym.data[i*n+j]
			for k := 0; k < j; k++ {
				sum -= l.data[i*n+k] * l.data[j*n+k]
			}
			if i == j {
				if sum < 0 {
					return Matrix{}, fmt.Errorf("%w: negative pivot %g at index %d", ErrNotPositiveDefinite, sum, i)
				}
				if sum <= DefaultPSDTol {
					return Matrix{}, fmt.Errorf("%w: singular or near-singular pivot %g at index %d", ErrSingularMatrix, sum, i)
				}
				l.data[i*n+j] = math.Sqrt(sum)
			} else {
				l.data[i*n+j] = sum / l.data[j*n+j]
			}
		}
	}
	return l, nil
}
