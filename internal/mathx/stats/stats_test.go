// Copyright 2026 doguhanniltextra
// SPDX-License-Identifier: Apache-2.0

package stats_test

import (
	"errors"
	"math"
	"slices"
	"testing"

	"github.com/equilens/equilens/internal/mathx/stats"
)

func TestSumAndMeanNumericalStability(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name     string
		xs       []float64
		wantSum  float64
		wantMean float64
		wantErr  error
	}{
		{
			name:     "catastrophic cancellation",
			xs:       []float64{1e16, 1, 1, 1, -1e16},
			wantSum:  3,
			wantMean: 0.6,
		},
		{
			name:     "simple integers",
			xs:       []float64{2, 4, 4, 4, 5, 5, 7, 9},
			wantSum:  40,
			wantMean: 5,
		},
		{
			name:     "single element",
			xs:       []float64{-42.5},
			wantSum:  -42.5,
			wantMean: -42.5,
		},
		{
			name:    "nan rejected",
			xs:      []float64{1, math.NaN(), 2},
			wantErr: stats.ErrNonFinite,
		},
		{
			name:    "inf rejected",
			xs:      []float64{1, math.Inf(1)},
			wantErr: stats.ErrNonFinite,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			gotSum, err := stats.Sum(tc.xs)
			if !errors.Is(err, tc.wantErr) {
				t.Fatalf("Sum() error = %v, want %v", err, tc.wantErr)
			}
			if tc.wantErr == nil && !stats.AlmostEqual(gotSum, tc.wantSum, 1e-12, 1e-12) {
				t.Fatalf("Sum() = %v, want %v", gotSum, tc.wantSum)
			}

			gotMean, err := stats.Mean(tc.xs)
			if !errors.Is(err, tc.wantErr) {
				t.Fatalf("Mean() error = %v, want %v", err, tc.wantErr)
			}
			if tc.wantErr == nil && !stats.AlmostEqual(gotMean, tc.wantMean, 1e-12, 1e-12) {
				t.Fatalf("Mean() = %v, want %v", gotMean, tc.wantMean)
			}
		})
	}

	// Empty slice contract: Sum returns 0, Mean returns ErrEmptyInput.
	if s, err := stats.Sum(nil); err != nil || s != 0 {
		t.Fatalf("Sum(nil) = (%v, %v), want (0, nil)", s, err)
	}
	if _, err := stats.Mean(nil); !errors.Is(err, stats.ErrEmptyInput) {
		t.Fatalf("Mean(nil) error = %v, want ErrEmptyInput", err)
	}

	// Overflowing Sum vs scaled Mean on extreme finite values.
	extreme := []float64{1e308, 1e308}
	if _, err := stats.Sum(extreme); !errors.Is(err, stats.ErrNonFinite) {
		t.Fatalf("Sum(extreme) error = %v, want ErrNonFinite", err)
	}
	if m, err := stats.Mean(extreme); err != nil || !stats.AlmostEqual(m, 1e308, 0, 1e-12) {
		t.Fatalf("Mean(extreme) = (%v, %v), want (1e308, nil)", m, err)
	}
}

func TestVarianceAndStdDev(t *testing.T) {
	t.Parallel()

	// Reference dataset: [2, 4, 4, 4, 5, 5, 7, 9]
	xs := []float64{2, 4, 4, 4, 5, 5, 7, 9}
	sv, err := stats.SampleVariance(xs)
	if err != nil || !stats.AlmostEqual(sv, 32.0/7.0, 1e-12, 1e-12) {
		t.Fatalf("SampleVariance = (%v, %v), want %v", sv, err, 32.0/7.0)
	}
	pv, err := stats.PopulationVariance(xs)
	if err != nil || !stats.AlmostEqual(pv, 4.0, 1e-12, 1e-12) {
		t.Fatalf("PopulationVariance = (%v, %v), want 4.0", pv, err)
	}
	ssd, err := stats.SampleStdDev(xs)
	if err != nil || !stats.AlmostEqual(ssd, math.Sqrt(32.0/7.0), 1e-12, 1e-12) {
		t.Fatalf("SampleStdDev = (%v, %v)", ssd, err)
	}
	psd, err := stats.PopulationStdDev(xs)
	if err != nil || !stats.AlmostEqual(psd, 2.0, 1e-12, 1e-12) {
		t.Fatalf("PopulationStdDev = (%v, %v), want 2.0", psd, err)
	}

	// Large mean, small variance (breaks naive single-pass E[X^2] - E[X]^2).
	shifted := []float64{1e9 + 1, 1e9 + 2, 1e9 + 3}
	svShifted, err := stats.SampleVariance(shifted)
	if err != nil || !stats.AlmostEqual(svShifted, 1.0, 1e-12, 1e-12) {
		t.Fatalf("SampleVariance(shifted) = (%v, %v), want 1.0", svShifted, err)
	}

	// Constant series -> exact zero variance.
	constant := []float64{7.5, 7.5, 7.5, 7.5}
	if v, err := stats.SampleVariance(constant); err != nil || v != 0 {
		t.Fatalf("SampleVariance(constant) = (%v, %v), want (0, nil)", v, err)
	}

	// Edge cases: empty and single element.
	if _, err := stats.SampleVariance(nil); !errors.Is(err, stats.ErrEmptyInput) {
		t.Fatalf("SampleVariance(nil) error = %v, want ErrEmptyInput", err)
	}
	if _, err := stats.SampleVariance([]float64{5}); !errors.Is(err, stats.ErrInsufficientData) {
		t.Fatalf("SampleVariance([5]) error = %v, want ErrInsufficientData", err)
	}
	if v, err := stats.PopulationVariance([]float64{5}); err != nil || v != 0 {
		t.Fatalf("PopulationVariance([5]) = (%v, %v), want (0, nil)", v, err)
	}
}

func TestSkewnessAndExcessKurtosis(t *testing.T) {
	t.Parallel()

	// Symmetric series has zero skewness.
	sym := []float64{1, 2, 3, 4, 5}
	sk, err := stats.Skewness(sym)
	if err != nil || !stats.AlmostEqual(sk, 0, 1e-12, 1e-12) {
		t.Fatalf("Skewness(sym) = (%v, %v), want 0", sk, err)
	}

	// Hand-calculated / Python-verified reference: [1, 2, 2, 3, 10]
	// Mean = 3.6, SampleVariance = 13.3, G1 = 2.0286991020803327, G2 = 4.272146531742891
	skewed := []float64{1, 2, 2, 3, 10}
	gotSk, err := stats.Skewness(skewed)
	if err != nil || !stats.AlmostEqual(gotSk, 2.0286991020803327, 1e-11, 1e-11) {
		t.Fatalf("Skewness(skewed) = (%v, %v), want 2.0286991020803327", gotSk, err)
	}
	gotKurt, err := stats.ExcessKurtosis(skewed)
	if err != nil || !stats.AlmostEqual(gotKurt, 4.272146531742891, 1e-11, 1e-11) {
		t.Fatalf("ExcessKurtosis(skewed) = (%v, %v), want 4.272146531742891", gotKurt, err)
	}

	// Constant series -> ErrZeroVariance.
	constant := []float64{3, 3, 3, 3}
	if _, err := stats.Skewness(constant); !errors.Is(err, stats.ErrZeroVariance) {
		t.Fatalf("Skewness(constant) error = %v, want ErrZeroVariance", err)
	}
	if _, err := stats.ExcessKurtosis(constant); !errors.Is(err, stats.ErrZeroVariance) {
		t.Fatalf("ExcessKurtosis(constant) error = %v, want ErrZeroVariance", err)
	}

	// Insufficient data.
	if _, err := stats.Skewness([]float64{1, 2}); !errors.Is(err, stats.ErrInsufficientData) {
		t.Fatalf("Skewness(len 2) error = %v, want ErrInsufficientData", err)
	}
	if _, err := stats.ExcessKurtosis([]float64{1, 2, 3}); !errors.Is(err, stats.ErrInsufficientData) {
		t.Fatalf("ExcessKurtosis(len 3) error = %v, want ErrInsufficientData", err)
	}
}

func TestWelfordMatchesBatchAndMerge(t *testing.T) {
	t.Parallel()

	xs := []float64{12.5, 14.0, 9.5, 10.2, 18.8, 11.1, 13.3, 15.7}

	var w stats.Welford
	if err := w.AddSlice(xs); err != nil {
		t.Fatalf("AddSlice error = %v", err)
	}

	// Split into two chunks and merge.
	var w1, w2 stats.Welford
	for _, x := range xs[:3] {
		if err := w1.Add(x); err != nil {
			t.Fatalf("w1.Add error = %v", err)
		}
	}
	for _, x := range xs[3:] {
		if err := w2.Add(x); err != nil {
			t.Fatalf("w2.Add error = %v", err)
		}
	}
	if err := w1.Merge(w2); err != nil {
		t.Fatalf("w1.Merge error = %v", err)
	}

	batchMean, _ := stats.Mean(xs)
	batchSV, _ := stats.SampleVariance(xs)
	batchPV, _ := stats.PopulationVariance(xs)

	for _, acc := range []stats.Welford{w, w1} {
		if acc.Count() != len(xs) {
			t.Fatalf("Count = %d, want %d", acc.Count(), len(xs))
		}
		m, _ := acc.Mean()
		sv, _ := acc.SampleVariance()
		pv, _ := acc.PopulationVariance()
		mn, _ := acc.Min()
		mx, _ := acc.Max()
		if !stats.AlmostEqual(m, batchMean, 1e-12, 1e-12) {
			t.Fatalf("Welford Mean = %v, batch = %v", m, batchMean)
		}
		if !stats.AlmostEqual(sv, batchSV, 1e-12, 1e-12) {
			t.Fatalf("Welford SampleVariance = %v, batch = %v", sv, batchSV)
		}
		if !stats.AlmostEqual(pv, batchPV, 1e-12, 1e-12) {
			t.Fatalf("Welford PopulationVariance = %v, batch = %v", pv, batchPV)
		}
		if mn != 9.5 || mx != 18.8 {
			t.Fatalf("Min/Max = (%v, %v), want (9.5, 18.8)", mn, mx)
		}
	}

	// Failed Add must not corrupt state.
	beforeCount := w.Count()
	beforeMean, _ := w.Mean()
	if err := w.Add(math.NaN()); !errors.Is(err, stats.ErrNonFinite) {
		t.Fatalf("Add(NaN) error = %v, want ErrNonFinite", err)
	}
	afterMean, _ := w.Mean()
	if w.Count() != beforeCount || afterMean != beforeMean {
		t.Fatalf("Welford state mutated after failed Add")
	}

	// Empty Welford error parity with batch.
	var empty stats.Welford
	if _, err := empty.Mean(); !errors.Is(err, stats.ErrEmptyInput) {
		t.Fatalf("empty.Mean error = %v, want ErrEmptyInput", err)
	}
	if err := empty.Add(10); err != nil {
		t.Fatalf("empty.Add(10) error = %v", err)
	}
	if _, err := empty.SampleVariance(); !errors.Is(err, stats.ErrInsufficientData) {
		t.Fatalf("len-1 SampleVariance error = %v, want ErrInsufficientData", err)
	}
}

func TestQuantilesAndNonMutation(t *testing.T) {
	t.Parallel()

	orig := []float64{50, 10, 40, 20, 30}
	xs := slices.Clone(orig)

	q0, err := stats.Quantile(xs, 0)
	if err != nil || q0 != 10 {
		t.Fatalf("Quantile(0) = (%v, %v), want 10", q0, err)
	}
	q25, err := stats.Percentile(xs, 25)
	if err != nil || q25 != 20 {
		t.Fatalf("Percentile(25) = (%v, %v), want 20", q25, err)
	}
	med, err := stats.Median(xs)
	if err != nil || med != 30 {
		t.Fatalf("Median = (%v, %v), want 30", med, err)
	}
	iqr, err := stats.IQR(xs)
	if err != nil || iqr != 20 {
		t.Fatalf("IQR = (%v, %v), want 20", iqr, err)
	}
	if !slices.Equal(xs, orig) {
		t.Fatalf("input slice was mutated: got %v, want %v", xs, orig)
	}

	// Even-length interpolation (Hyndman & Fan Type 7).
	even := []float64{40, 10, 30, 20}
	if q, err := stats.Quantile(even, 0.25); err != nil || !stats.AlmostEqual(q, 17.5, 1e-12, 1e-12) {
		t.Fatalf("Quantile(even, 0.25) = (%v, %v), want 17.5", q, err)
	}
	if m, err := stats.Median(even); err != nil || !stats.AlmostEqual(m, 25.0, 1e-12, 1e-12) {
		t.Fatalf("Median(even) = (%v, %v), want 25.0", m, err)
	}
	if i, err := stats.IQR(even); err != nil || !stats.AlmostEqual(i, 15.0, 1e-12, 1e-12) {
		t.Fatalf("IQR(even) = (%v, %v), want 15.0", i, err)
	}

	// TrimmedMean.
	withOutlier := []float64{100, 2, 1, 4, 3}
	tm, err := stats.TrimmedMean(withOutlier, 0.2)
	if err != nil || !stats.AlmostEqual(tm, 3.0, 1e-12, 1e-12) {
		t.Fatalf("TrimmedMean = (%v, %v), want 3.0", tm, err)
	}

	// Invalid parameters.
	if _, err := stats.Quantile(xs, -0.01); !errors.Is(err, stats.ErrInvalidParameter) {
		t.Fatalf("Quantile(-0.01) error = %v, want ErrInvalidParameter", err)
	}
	if _, err := stats.Percentile(xs, 100.1); !errors.Is(err, stats.ErrInvalidParameter) {
		t.Fatalf("Percentile(100.1) error = %v, want ErrInvalidParameter", err)
	}
	if _, err := stats.TrimmedMean(xs, 0.5); !errors.Is(err, stats.ErrInvalidParameter) {
		t.Fatalf("TrimmedMean(0.5) error = %v, want ErrInvalidParameter", err)
	}
}

func TestAlmostEqual(t *testing.T) {
	t.Parallel()

	if !stats.AlmostEqual(1.0, 1.0+1e-10, 1e-9, 0) {
		t.Fatal("expected absolute tolerance match")
	}
	if !stats.AlmostEqual(1e9, 1e9+1, 0, 1e-8) {
		t.Fatal("expected relative tolerance match")
	}
	if stats.AlmostEqual(math.NaN(), math.NaN(), 1e-6, 1e-6) {
		t.Fatal("NaN must never equal NaN")
	}
	if !stats.AlmostEqual(math.Inf(1), math.Inf(1), 1e-9, 1e-9) {
		t.Fatal("+Inf should equal +Inf")
	}
	if stats.AlmostEqual(math.Inf(1), math.Inf(-1), 1e-9, 1e-9) {
		t.Fatal("+Inf must not equal -Inf")
	}
	if stats.AlmostEqual(1.0, 1.0, -1e-9, 0) {
		t.Fatal("negative tolerance must return false")
	}
}
