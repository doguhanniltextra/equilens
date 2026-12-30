// Copyright 2026 doguhanniltextra
// SPDX-License-Identifier: Apache-2.0

package linalg_test

import (
	"errors"
	"math"
	"slices"
	"testing"

	"github.com/equilens/equilens/internal/mathx/linalg"
	"github.com/equilens/equilens/internal/mathx/stats"
)

func TestCholeskyReconstructionAndErrors(t *testing.T) {
	t.Parallel()

	// 3x3 SPD matrix:
	// [4, 12, -16; 12, 37, -43; -16, -43, 98] = L * L^T
	raw := []float64{
		4, 12, -16,
		12, 37, -43,
		-16, -43, 98,
	}
	a, err := linalg.NewMatrix(3, 3, raw)
	if err != nil {
		t.Fatalf("NewMatrix error: %v", err)
	}
	origData := a.Data()

	l, err := linalg.Cholesky(a)
	if err != nil {
		t.Fatalf("Cholesky error: %v", err)
	}
	if !slices.Equal(a.Data(), origData) {
		t.Fatal("Cholesky mutated input matrix")
	}

	reconstructed, err := linalg.Mul(l, l.Transpose())
	if err != nil {
		t.Fatalf("Mul error: %v", err)
	}
	for i := 0; i < 3; i++ {
		for j := 0; j < 3; j++ {
			got, _ := reconstructed.At(i, j)
			want, _ := a.At(i, j)
			if !stats.AlmostEqual(got, want, 1e-12, 1e-12) {
				t.Fatalf("reconstructed[%d,%d] = %v, want %v", i, j, got, want)
			}
		}
	}

	// Non-square error.
	rect, _ := linalg.NewMatrix(2, 3, []float64{1, 2, 3, 4, 5, 6})
	if _, err := linalg.Cholesky(rect); !errors.Is(err, linalg.ErrNotSquare) {
		t.Fatalf("Cholesky(rect) error = %v, want ErrNotSquare", err)
	}

	// Asymmetric error.
	asym, _ := linalg.NewMatrix(2, 2, []float64{1, 0.5, 0.1, 1})
	if _, err := linalg.Cholesky(asym); !errors.Is(err, linalg.ErrNotSymmetric) {
		t.Fatalf("Cholesky(asym) error = %v, want ErrNotSymmetric", err)
	}

	// Non-positive-definite error.
	npd, _ := linalg.NewMatrix(2, 2, []float64{1, 2, 2, 1})
	if _, err := linalg.Cholesky(npd); !errors.Is(err, linalg.ErrNotPositiveDefinite) {
		t.Fatalf("Cholesky(npd) error = %v, want ErrNotPositiveDefinite", err)
	}

	// Singular matrix error.
	sing, _ := linalg.NewMatrix(2, 2, []float64{1, 1, 1, 1})
	if _, err := linalg.Cholesky(sing); !errors.Is(err, linalg.ErrSingularMatrix) {
		t.Fatalf("Cholesky(sing) error = %v, want ErrSingularMatrix", err)
	}

	// NaN rejected at construction.
	if _, err := linalg.NewMatrix(2, 2, []float64{1, math.NaN(), 0, 1}); !errors.Is(err, linalg.ErrNonFinite) {
		t.Fatalf("NewMatrix(NaN) error = %v, want ErrNonFinite", err)
	}
}

func TestRepairPSDAndShrink(t *testing.T) {
	t.Parallel()

	// Already SPD matrix -> Repaired == false.
	spd, _ := linalg.NewMatrix(2, 2, []float64{2, 0.5, 0.5, 2})
	resNoOp, err := linalg.RepairPSD(spd)
	if err != nil {
		t.Fatalf("RepairPSD(spd) error: %v", err)
	}
	if resNoOp.Repaired || resNoOp.Method != "none" || resNoOp.FrobeniusDelta != 0 || resNoOp.MaxAbsDelta != 0 {
		t.Fatalf("expected no-op repair, got %+v", resNoOp)
	}

	// Indefinite correlation-like matrix: [1, 0.9, 0.9; 0.9, 1, -0.9; 0.9, -0.9, 1]
	// has a negative eigenvalue.
	bad, _ := linalg.NewMatrix(3, 3, []float64{
		1, 0.9, 0.9,
		0.9, 1, -0.9,
		0.9, -0.9, 1,
	})
	badOrig := bad.Data()

	res, err := linalg.RepairPSD(bad)
	if err != nil {
		t.Fatalf("RepairPSD(bad) error: %v", err)
	}
	if !slices.Equal(bad.Data(), badOrig) {
		t.Fatal("RepairPSD mutated input matrix")
	}
	if !res.Repaired || res.Method != "eigen_clip" || res.FrobeniusDelta <= 0 || res.MaxAbsDelta <= 0 {
		t.Fatalf("expected active eigen_clip repair with positive deltas, got %+v", res)
	}
	if res.MinEigenvalueBefore >= 0 || res.MinEigenvalueAfter < linalg.DefaultPSDTol {
		t.Fatalf("unexpected eigenvalues before/after: %v -> %v", res.MinEigenvalueBefore, res.MinEigenvalueAfter)
	}

	// Repaired matrix must now pass Cholesky.
	if _, err := linalg.Cholesky(res.Matrix); err != nil {
		t.Fatalf("repaired matrix failed Cholesky: %v", err)
	}

	// Shrinkage toward identity.
	id, _ := linalg.Identity(3)
	shrunk, err := linalg.Shrink(bad, id, 0.5)
	if err != nil {
		t.Fatalf("Shrink error: %v", err)
	}
	v00, _ := shrunk.At(0, 0)
	v01, _ := shrunk.At(0, 1)
	if !stats.AlmostEqual(v00, 1.0, 1e-12, 1e-12) || !stats.AlmostEqual(v01, 0.45, 1e-12, 1e-12) {
		t.Fatalf("Shrink entries = (%v, %v), want (1.0, 0.45)", v00, v01)
	}
	if _, err := linalg.Shrink(bad, id, 1.2); !errors.Is(err, linalg.ErrInvalidParameter) {
		t.Fatalf("Shrink(alpha=1.2) error = %v, want ErrInvalidParameter", err)
	}
}

func TestPSDSquareRootSupportsSingularCorrelation(t *testing.T) {
	a, err := linalg.NewMatrix(2, 2, []float64{1, 1, 1, 1})
	if err != nil {
		t.Fatal(err)
	}
	factor, err := linalg.PSDSquareRoot(a)
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		for j := 0; j < 2; j++ {
			sum := 0.0
			for k := 0; k < 2; k++ {
				x, _ := factor.At(i, k)
				y, _ := factor.At(j, k)
				sum += x * y
			}
			want, _ := a.At(i, j)
			if math.Abs(sum-want) > 1e-10 {
				t.Fatalf("factor covariance [%d,%d]=%g want %g", i, j, sum, want)
			}
		}
	}
	bad, err := linalg.NewMatrix(2, 2, []float64{1, 2, 2, 1})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := linalg.PSDSquareRoot(bad); err == nil {
		t.Fatal("expected non-PSD rejection")
	}
}

func TestCovarianceCorrelationAndQuadraticForm(t *testing.T) {
	t.Parallel()

	// 3 observations, 2 variables:
	// x = [1, 2, 3], y = [2, 4, 6] -> Var(x)=1, Var(y)=4, Cov(x,y)=2, Corr(x,y)=1
	obs, err := linalg.NewMatrix(3, 2, []float64{
		1, 2,
		2, 4,
		3, 6,
	})
	if err != nil {
		t.Fatalf("NewMatrix error: %v", err)
	}
	cov, err := linalg.CovarianceMatrix(obs)
	if err != nil {
		t.Fatalf("CovarianceMatrix error: %v", err)
	}
	c00, _ := cov.At(0, 0)
	c01, _ := cov.At(0, 1)
	c11, _ := cov.At(1, 1)
	if !stats.AlmostEqual(c00, 1, 1e-12, 1e-12) ||
		!stats.AlmostEqual(c01, 2, 1e-12, 1e-12) ||
		!stats.AlmostEqual(c11, 4, 1e-12, 1e-12) {
		t.Fatalf("cov = [%v, %v; ., %v], want [1, 2; ., 4]", c00, c01, c11)
	}

	corr, err := linalg.CorrelationMatrix(cov)
	if err != nil {
		t.Fatalf("CorrelationMatrix error: %v", err)
	}
	r01, _ := corr.At(0, 1)
	if !stats.AlmostEqual(r01, 1.0, 1e-12, 1e-12) {
		t.Fatalf("corr[0,1] = %v, want 1.0", r01)
	}

	// QuadraticForm: w = [0.5, 0.5] -> w^T cov w = 0.25*1 + 2*0.25*2 + 0.25*4 = 2.25
	qf, err := linalg.QuadraticForm([]float64{0.5, 0.5}, cov)
	if err != nil || !stats.AlmostEqual(qf, 2.25, 1e-12, 1e-12) {
		t.Fatalf("QuadraticForm = (%v, %v), want 2.25", qf, err)
	}
}
