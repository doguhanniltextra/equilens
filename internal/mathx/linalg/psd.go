// Copyright 2026 doguhanniltextra
// SPDX-License-Identifier: Apache-2.0

package linalg

import (
	"fmt"
	"math"
)

// PSDSquareRoot returns a factor B such that B*B^T equals a within numerical
// tolerance. Unlike Cholesky it accepts singular positive-semidefinite matrices.
// Eigenvalues in [-DefaultPSDTol, 0) are treated as roundoff and clipped to 0;
// materially negative eigenvalues are rejected without modifying the input.
func PSDSquareRoot(a Matrix) (Matrix, error) {
	sym, err := Symmetrize(a, DefaultSymmetryTol)
	if err != nil {
		return Matrix{}, err
	}
	eigenvalues, eigenvectors := jacobiEigenSymmetric(sym)
	n := sym.rows
	for i, value := range eigenvalues {
		if !isFinite(value) || value < -DefaultPSDTol {
			return Matrix{}, fmt.Errorf("%w: eigenvalue %d is %g", ErrNotPositiveDefinite, i, value)
		}
	}
	factor := Matrix{rows: n, cols: n, data: make([]float64, n*n)}
	for row := 0; row < n; row++ {
		for col := 0; col < n; col++ {
			eigenvalue := eigenvalues[col]
			if eigenvalue < 0 {
				eigenvalue = 0
			}
			factor.data[row*n+col] = eigenvectors.data[row*n+col] * math.Sqrt(eigenvalue)
		}
	}
	return factor, nil
}

// PSDRepairResult describes the outcome of RepairPSD, making any matrix
// modification explicit so callers can log or emit domain warnings.
type PSDRepairResult struct {
	Matrix              Matrix
	Repaired            bool
	Method              string
	FrobeniusDelta      float64
	MaxAbsDelta         float64
	MinEigenvalueBefore float64
	MinEigenvalueAfter  float64
}

// RepairPSD checks whether a is positive semi-definite (eigenvalues >= DefaultPSDTol)
// and repairs it via eigenvalue clipping if needed.
func RepairPSD(a Matrix) (PSDRepairResult, error) {
	return RepairPSDWithFloor(a, DefaultPSDTol)
}

// RepairPSDWithFloor checks whether a has all eigenvalues >= minEig and repairs
// it via symmetric Jacobi eigenvalue clipping if any eigenvalue is below minEig.
func RepairPSDWithFloor(a Matrix, minEig float64) (PSDRepairResult, error) {
	if !isFinite(minEig) || minEig < 0 {
		return PSDRepairResult{}, fmt.Errorf("%w: eigenvalue floor must be finite and non-negative", ErrInvalidParameter)
	}
	sym, err := Symmetrize(a, DefaultSymmetryTol)
	if err != nil {
		return PSDRepairResult{}, err
	}

	eigs, vecs := jacobiEigenSymmetric(sym)
	minBefore := eigs[0]
	for _, ev := range eigs[1:] {
		if ev < minBefore {
			minBefore = ev
		}
	}

	if minBefore >= minEig {
		return PSDRepairResult{
			Matrix:              sym,
			Repaired:            false,
			Method:              "none",
			FrobeniusDelta:      0,
			MaxAbsDelta:         0,
			MinEigenvalueBefore: minBefore,
			MinEigenvalueAfter:  minBefore,
		}, nil
	}

	n := sym.rows
	clipped := make([]float64, n)
	minAfter := math.Inf(1)
	for i, ev := range eigs {
		if ev < minEig {
			clipped[i] = minEig
		} else {
			clipped[i] = ev
		}
		if clipped[i] < minAfter {
			minAfter = clipped[i]
		}
	}

	// Reconstruct V * diag(clipped) * V^T and enforce exact symmetry.
	repaired, _ := Zeros(n, n)
	for i := 0; i < n; i++ {
		for j := i; j < n; j++ {
			sum := 0.0
			for k := 0; k < n; k++ {
				sum += vecs.data[i*n+k] * clipped[k] * vecs.data[j*n+k]
			}
			repaired.data[i*n+j] = sum
			repaired.data[j*n+i] = sum
		}
	}

	frobSq := 0.0
	maxAbs := 0.0
	for idx := range repaired.data {
		d := math.Abs(repaired.data[idx] - a.data[idx])
		frobSq += d * d
		if d > maxAbs {
			maxAbs = d
		}
	}

	return PSDRepairResult{
		Matrix:              repaired,
		Repaired:            true,
		Method:              "eigen_clip",
		FrobeniusDelta:      math.Sqrt(frobSq),
		MaxAbsDelta:         maxAbs,
		MinEigenvalueBefore: minBefore,
		MinEigenvalueAfter:  minAfter,
	}, nil
}

// Shrink computes the linear shrinkage matrix (1 - alpha)*a + alpha*target
// for alpha in [0, 1]. Neither input matrix is modified.
func Shrink(a, target Matrix, alpha float64) (Matrix, error) {
	if !isFinite(alpha) || alpha < 0 || alpha > 1 {
		return Matrix{}, fmt.Errorf("%w: shrinkage alpha must be in [0, 1]", ErrInvalidParameter)
	}
	if a.rows <= 0 || a.cols <= 0 || target.rows <= 0 || target.cols <= 0 {
		return Matrix{}, ErrInvalidDimension
	}
	if a.rows != a.cols || target.rows != target.cols {
		return Matrix{}, ErrNotSquare
	}
	if a.rows != target.rows {
		return Matrix{}, fmt.Errorf("%w: matrix sizes %dx%d and %dx%d do not match", ErrInvalidDimension, a.rows, a.cols, target.rows, target.cols)
	}

	out := Matrix{rows: a.rows, cols: a.cols, data: make([]float64, len(a.data))}
	oneMinus := 1.0 - alpha
	for i := range out.data {
		v := oneMinus*a.data[i] + alpha*target.data[i]
		if !isFinite(v) {
			return Matrix{}, fmt.Errorf("%w at flat index %d", ErrNonFinite, i)
		}
		out.data[i] = v
	}
	return out, nil
}

// jacobiEigenSymmetric computes eigenvalues and eigenvectors (columns of V)
// for a real symmetric matrix using cyclic Jacobi rotations.
func jacobiEigenSymmetric(a Matrix) ([]float64, Matrix) {
	n := a.rows
	d := a.Clone()
	v, _ := Identity(n)
	if n == 1 {
		return []float64{d.data[0]}, v
	}

	maxIter := 50 * n * n
	for iter := 0; iter < maxIter; iter++ {
		// Find largest off-diagonal element.
		p, q := 0, 1
		maxOff := 0.0
		for i := 0; i < n; i++ {
			for j := i + 1; j < n; j++ {
				val := math.Abs(d.data[i*n+j])
				if val > maxOff {
					maxOff = val
					p, q = i, j
				}
			}
		}
		if maxOff <= 1e-15 {
			break
		}

		app := d.data[p*n+p]
		aqq := d.data[q*n+q]
		apq := d.data[p*n+q]

		tau := (aqq - app) / (2.0 * apq)
		var t float64
		if tau >= 0 {
			t = 1.0 / (tau + math.Sqrt(1.0+tau*tau))
		} else {
			t = -1.0 / (-tau + math.Sqrt(1.0+tau*tau))
		}
		c := 1.0 / math.Sqrt(1.0+t*t)
		s := t * c

		d.data[p*n+p] = app - t*apq
		d.data[q*n+q] = aqq + t*apq
		d.data[p*n+q] = 0
		d.data[q*n+p] = 0

		for k := 0; k < n; k++ {
			if k == p || k == q {
				continue
			}
			dkp := d.data[k*n+p]
			dkq := d.data[k*n+q]
			newP := c*dkp - s*dkq
			newQ := s*dkp + c*dkq
			d.data[k*n+p] = newP
			d.data[p*n+k] = newP
			d.data[k*n+q] = newQ
			d.data[q*n+k] = newQ
		}

		for k := 0; k < n; k++ {
			vkp := v.data[k*n+p]
			vkq := v.data[k*n+q]
			v.data[k*n+p] = c*vkp - s*vkq
			v.data[k*n+q] = s*vkp + c*vkq
		}
	}

	eigs := make([]float64, n)
	for i := 0; i < n; i++ {
		eigs[i] = d.data[i*n+i]
	}
	return eigs, v
}
