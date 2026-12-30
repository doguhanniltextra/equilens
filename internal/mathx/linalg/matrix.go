// Copyright 2026 doguhanniltextra
// SPDX-License-Identifier: Apache-2.0

package linalg

import (
	"fmt"
	"math"
)

// Matrix is an immutable-dimension dense row-major float64 matrix.
type Matrix struct {
	rows int
	cols int
	data []float64
}

// NewMatrix creates a rows x cols Matrix from a copy of data (row-major).
// It rejects non-positive dimensions, length mismatches, and non-finite entries.
func NewMatrix(rows, cols int, data []float64) (Matrix, error) {
	if rows <= 0 || cols <= 0 {
		return Matrix{}, fmt.Errorf("%w: rows and cols must be > 0", ErrInvalidDimension)
	}
	if len(data) != rows*cols {
		return Matrix{}, fmt.Errorf("%w: expected %d elements, got %d", ErrInvalidDimension, rows*cols, len(data))
	}
	cp := make([]float64, len(data))
	for i, v := range data {
		if !isFinite(v) {
			return Matrix{}, fmt.Errorf("%w at flat index %d", ErrNonFinite, i)
		}
		cp[i] = v
	}
	return Matrix{rows: rows, cols: cols, data: cp}, nil
}

// Zeros creates a rows x cols zero matrix.
func Zeros(rows, cols int) (Matrix, error) {
	if rows <= 0 || cols <= 0 {
		return Matrix{}, fmt.Errorf("%w: rows and cols must be > 0", ErrInvalidDimension)
	}
	return Matrix{rows: rows, cols: cols, data: make([]float64, rows*cols)}, nil
}

// Identity creates an n x n identity matrix.
func Identity(n int) (Matrix, error) {
	m, err := Zeros(n, n)
	if err != nil {
		return Matrix{}, err
	}
	for i := 0; i < n; i++ {
		m.data[i*n+i] = 1.0
	}
	return m, nil
}

// Rows returns the number of rows.
func (m Matrix) Rows() int { return m.rows }

// Cols returns the number of columns.
func (m Matrix) Cols() int { return m.cols }

// At returns the element at (i, j) or ErrInvalidDimension if out of bounds.
func (m Matrix) At(i, j int) (float64, error) {
	if i < 0 || i >= m.rows || j < 0 || j >= m.cols {
		return 0, fmt.Errorf("%w: index (%d,%d) out of bounds (%d,%d)", ErrInvalidDimension, i, j, m.rows, m.cols)
	}
	return m.data[i*m.cols+j], nil
}

// Set updates the element at (i, j) after validating bounds and finiteness.
func (m *Matrix) Set(i, j int, v float64) error {
	if i < 0 || i >= m.rows || j < 0 || j >= m.cols {
		return fmt.Errorf("%w: index (%d,%d) out of bounds (%d,%d)", ErrInvalidDimension, i, j, m.rows, m.cols)
	}
	if !isFinite(v) {
		return fmt.Errorf("%w: value must be finite", ErrNonFinite)
	}
	m.data[i*m.cols+j] = v
	return nil
}

// Clone returns an independent copy of m.
func (m Matrix) Clone() Matrix {
	cp := make([]float64, len(m.data))
	copy(cp, m.data)
	return Matrix{rows: m.rows, cols: m.cols, data: cp}
}

// Data returns a row-major copy of the underlying elements.
func (m Matrix) Data() []float64 {
	cp := make([]float64, len(m.data))
	copy(cp, m.data)
	return cp
}

// Transpose returns the transpose A^T without mutating m.
func (m Matrix) Transpose() Matrix {
	out := Matrix{rows: m.cols, cols: m.rows, data: make([]float64, len(m.data))}
	for i := 0; i < m.rows; i++ {
		for j := 0; j < m.cols; j++ {
			out.data[j*m.rows+i] = m.data[i*m.cols+j]
		}
	}
	return out
}

// Mul computes the matrix product A * B.
func Mul(a, b Matrix) (Matrix, error) {
	if a.rows <= 0 || a.cols <= 0 || b.rows <= 0 || b.cols <= 0 {
		return Matrix{}, ErrInvalidDimension
	}
	if a.cols != b.rows {
		return Matrix{}, fmt.Errorf("%w: cannot multiply (%dx%d) by (%dx%d)", ErrInvalidDimension, a.rows, a.cols, b.rows, b.cols)
	}
	out := Matrix{rows: a.rows, cols: b.cols, data: make([]float64, a.rows*b.cols)}
	for i := 0; i < a.rows; i++ {
		for k := 0; k < a.cols; k++ {
			aik := a.data[i*a.cols+k]
			for j := 0; j < b.cols; j++ {
				out.data[i*b.cols+j] += aik * b.data[k*b.cols+j]
			}
		}
	}
	for i, v := range out.data {
		if !isFinite(v) {
			return Matrix{}, fmt.Errorf("%w at flat index %d", ErrNonFinite, i)
		}
	}
	return out, nil
}

// MatVecMul computes A * v.
func MatVecMul(a Matrix, v []float64) ([]float64, error) {
	if a.rows <= 0 || a.cols <= 0 || len(v) != a.cols {
		return nil, fmt.Errorf("%w: matrix (%dx%d) and vector len %d", ErrInvalidDimension, a.rows, a.cols, len(v))
	}
	for i, x := range v {
		if !isFinite(x) {
			return nil, fmt.Errorf("%w at vector index %d", ErrNonFinite, i)
		}
	}
	out := make([]float64, a.rows)
	for i := 0; i < a.rows; i++ {
		sum := 0.0
		rowOff := i * a.cols
		for j := 0; j < a.cols; j++ {
			sum += a.data[rowOff+j] * v[j]
		}
		if !isFinite(sum) {
			return nil, fmt.Errorf("%w in MatVecMul", ErrNonFinite)
		}
		out[i] = sum
	}
	return out, nil
}

// QuadraticForm computes v^T * A * v for a square matrix A.
func QuadraticForm(v []float64, a Matrix) (float64, error) {
	if a.rows != a.cols {
		return 0, ErrNotSquare
	}
	av, err := MatVecMul(a, v)
	if err != nil {
		return 0, err
	}
	sum := 0.0
	for i := range v {
		sum += v[i] * av[i]
	}
	if !isFinite(sum) {
		return 0, fmt.Errorf("%w in QuadraticForm", ErrNonFinite)
	}
	return sum, nil
}

// CovarianceMatrix computes the sample covariance matrix (divisor T-1) from
// a T x N observation matrix (rows are observations, columns are variables).
// Requires T >= 2 and N >= 1.
func CovarianceMatrix(obs Matrix) (Matrix, error) {
	if obs.rows < 2 || obs.cols < 1 {
		return Matrix{}, fmt.Errorf("%w: covariance requires at least 2 observations and 1 variable", ErrInvalidDimension)
	}
	t := obs.rows
	n := obs.cols
	means := make([]float64, n)
	for i := 0; i < t; i++ {
		for j := 0; j < n; j++ {
			means[j] += obs.data[i*n+j]
		}
	}
	for j := 0; j < n; j++ {
		means[j] /= float64(t)
	}

	cov, _ := Zeros(n, n)
	denom := float64(t - 1)
	for i := 0; i < t; i++ {
		rowOff := i * n
		for j := 0; j < n; j++ {
			dj := obs.data[rowOff+j] - means[j]
			for k := j; k < n; k++ {
				dk := obs.data[rowOff+k] - means[k]
				cov.data[j*n+k] += dj * dk
			}
		}
	}
	for j := 0; j < n; j++ {
		for k := j; k < n; k++ {
			val := cov.data[j*n+k] / denom
			if !isFinite(val) {
				return Matrix{}, fmt.Errorf("%w in CovarianceMatrix", ErrNonFinite)
			}
			cov.data[j*n+k] = val
			cov.data[k*n+j] = val
		}
	}
	return cov, nil
}

// CorrelationMatrix derives the correlation matrix from a symmetric covariance
// matrix. Returns ErrSingularMatrix if any diagonal variance is <= 0.
func CorrelationMatrix(cov Matrix) (Matrix, error) {
	sym, err := Symmetrize(cov, DefaultSymmetryTol)
	if err != nil {
		return Matrix{}, err
	}
	n := sym.rows
	sds := make([]float64, n)
	for i := 0; i < n; i++ {
		v := sym.data[i*n+i]
		if v <= 0 {
			return Matrix{}, fmt.Errorf("%w: zero or negative variance at diagonal %d", ErrSingularMatrix, i)
		}
		sds[i] = math.Sqrt(v)
	}
	corr, _ := Zeros(n, n)
	for i := 0; i < n; i++ {
		corr.data[i*n+i] = 1.0
		for j := i + 1; j < n; j++ {
			c := sym.data[i*n+j] / (sds[i] * sds[j])
			if c > 1 {
				c = 1
			} else if c < -1 {
				c = -1
			}
			corr.data[i*n+j] = c
			corr.data[j*n+i] = c
		}
	}
	return corr, nil
}
