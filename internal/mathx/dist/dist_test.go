// Copyright 2026 doguhanniltextra
// SPDX-License-Identifier: Apache-2.0

package dist_test

import (
	"errors"
	"math"
	"testing"

	"github.com/equilens/equilens/internal/mathx/dist"
	"github.com/equilens/equilens/internal/mathx/rng"
	"github.com/equilens/equilens/internal/mathx/stats"
)

func TestNormalReferenceAndMoments(t *testing.T) {
	t.Parallel()

	n, err := dist.NewNormal(2.0, 3.0)
	if err != nil {
		t.Fatalf("NewNormal error: %v", err)
	}

	pdf, err := n.PDF(2.0)
	if err != nil || !stats.AlmostEqual(pdf, 1.0/(3.0*math.Sqrt(2.0*math.Pi)), 1e-12, 1e-12) {
		t.Fatalf("Normal.PDF(mean) = (%v, %v)", pdf, err)
	}
	cdf, err := n.CDF(2.0)
	if err != nil || !stats.AlmostEqual(cdf, 0.5, 1e-12, 1e-12) {
		t.Fatalf("Normal.CDF(mean) = (%v, %v), want 0.5", cdf, err)
	}

	std, _ := dist.NewNormal(0, 1)
	z95, err := std.InvCDF(0.95)
	if err != nil || !stats.AlmostEqual(z95, 1.6448536269514722, 1e-12, 1e-12) {
		t.Fatalf("Normal.InvCDF(0.95) = (%v, %v)", z95, err)
	}
	for _, p := range []float64{0.001, 0.05, 0.25, 0.5, 0.75, 0.95, 0.999} {
		q, err := n.InvCDF(p)
		if err != nil {
			t.Fatalf("InvCDF(%v) error: %v", p, err)
		}
		gotP, _ := n.CDF(q)
		if !stats.AlmostEqual(gotP, p, 1e-12, 1e-12) {
			t.Fatalf("CDF(InvCDF(%v)) = %v", p, gotP)
		}
	}

	// Empirical moments with fixed seed.
	src := rng.NewStream(101)
	var acc stats.Welford
	for i := 0; i < 20000; i++ {
		_ = acc.Add(n.Sample(src))
	}
	m, _ := acc.Mean()
	sd, _ := acc.SampleStdDev()
	if !stats.AlmostEqual(m, 2.0, 0.1, 0) || !stats.AlmostEqual(sd, 3.0, 0.1, 0) {
		t.Fatalf("Normal empirical mean/sd = (%v, %v), want ~(2.0, 3.0)", m, sd)
	}
}

func TestStudentTReferenceAndMoments(t *testing.T) {
	t.Parallel()

	// Student-t with DoF=5.
	st, err := dist.NewStudentT(5)
	if err != nil {
		t.Fatalf("NewStudentT error: %v", err)
	}
	if cdf, _ := st.CDF(0); !stats.AlmostEqual(cdf, 0.5, 1e-12, 1e-12) {
		t.Fatalf("StudentT.CDF(0) = %v, want 0.5", cdf)
	}
	// Two-sided 95% critical value for df=5 is 2.570581835636314 (CDF(2.570581835636314) = 0.975).
	q, err := st.InvCDF(0.975)
	if err != nil || !stats.AlmostEqual(q, 2.570581835636314, 1e-10, 1e-10) {
		t.Fatalf("StudentT(5).InvCDF(0.975) = (%v, %v), want 2.570581835636314", q, err)
	}
	for _, p := range []float64{0.01, 0.1, 0.5, 0.9, 0.99} {
		x, _ := st.InvCDF(p)
		gotP, _ := st.CDF(x)
		if !stats.AlmostEqual(gotP, p, 1e-11, 1e-11) {
			t.Fatalf("StudentT CDF(InvCDF(%v)) = %v", p, gotP)
		}
	}

	// Empirical variance of standard t(5) is 5/(5-2) = 5/3; standardized t(5) is 1.0.
	src := rng.NewStream(202)
	var accRaw, accStd stats.Welford
	for i := 0; i < 30000; i++ {
		_ = accRaw.Add(st.Sample(src))
		v, err := st.SampleStandardized(src)
		if err != nil {
			t.Fatalf("SampleStandardized error: %v", err)
		}
		_ = accStd.Add(v)
	}
	varRaw, _ := accRaw.SampleVariance()
	varStd, _ := accStd.SampleVariance()
	if !stats.AlmostEqual(varRaw, 5.0/3.0, 0.15, 0) {
		t.Fatalf("StudentT(5) empirical var = %v, want ~1.667", varRaw)
	}
	if !stats.AlmostEqual(varStd, 1.0, 0.1, 0) {
		t.Fatalf("StudentT(5) standardized var = %v, want ~1.0", varStd)
	}

	// DoF <= 2 cannot be standardized to unit variance.
	st2, _ := dist.NewStudentT(2)
	if _, err := st2.SampleStandardized(src); !errors.Is(err, dist.ErrInvalidParameter) {
		t.Fatalf("SampleStandardized(df=2) error = %v, want ErrInvalidParameter", err)
	}
}

func TestChiSquareReferenceAndMoments(t *testing.T) {
	t.Parallel()

	// ChiSquare(1) critical value 3.841458820694124 -> survival p-value = 0.05.
	cs1, err := dist.NewChiSquare(1)
	if err != nil {
		t.Fatalf("NewChiSquare error: %v", err)
	}
	pval, err := cs1.Survival(3.841458820694124)
	if err != nil || !stats.AlmostEqual(pval, 0.05, 1e-11, 1e-11) {
		t.Fatalf("ChiSquare(1).Survival(3.841459) = (%v, %v), want 0.05", pval, err)
	}

	// ChiSquare(4) -> mean 4, variance 8; also test a < 1 gamma branch (df=1 -> a=0.5).
	cs4, _ := dist.NewChiSquare(4)
	src := rng.NewStream(303)
	var acc1, acc4 stats.Welford
	for i := 0; i < 20000; i++ {
		_ = acc1.Add(cs1.Sample(src))
		_ = acc4.Add(cs4.Sample(src))
	}
	m1, _ := acc1.Mean()
	m4, _ := acc4.Mean()
	v4, _ := acc4.SampleVariance()
	if !stats.AlmostEqual(m1, 1.0, 0.06, 0) {
		t.Fatalf("ChiSquare(1) empirical mean = %v, want ~1.0", m1)
	}
	if !stats.AlmostEqual(m4, 4.0, 0.1, 0) || !stats.AlmostEqual(v4, 8.0, 0.3, 0) {
		t.Fatalf("ChiSquare(4) empirical mean/var = (%v, %v), want ~(4, 8)", m4, v4)
	}
}

func TestInvalidParametersAndNaN(t *testing.T) {
	t.Parallel()

	if _, err := dist.NewNormal(0, 0); !errors.Is(err, dist.ErrInvalidParameter) {
		t.Fatalf("NewNormal(0,0) error = %v", err)
	}
	if _, err := dist.NewNormal(math.NaN(), 1); !errors.Is(err, dist.ErrNonFinite) {
		t.Fatalf("NewNormal(NaN,1) error = %v", err)
	}
	if _, err := dist.NewStudentT(-1); !errors.Is(err, dist.ErrInvalidParameter) {
		t.Fatalf("NewStudentT(-1) error = %v", err)
	}
	if _, err := dist.NewChiSquare(0); !errors.Is(err, dist.ErrInvalidParameter) {
		t.Fatalf("NewChiSquare(0) error = %v", err)
	}

	n, _ := dist.NewNormal(0, 1)
	if _, err := n.PDF(math.NaN()); !errors.Is(err, dist.ErrNonFinite) {
		t.Fatalf("Normal.PDF(NaN) error = %v", err)
	}
	if _, err := n.InvCDF(1.0); !errors.Is(err, dist.ErrInvalidParameter) {
		t.Fatalf("Normal.InvCDF(1.0) error = %v", err)
	}
	if _, err := n.InvCDF(0.0); !errors.Is(err, dist.ErrInvalidParameter) {
		t.Fatalf("Normal.InvCDF(0.0) error = %v", err)
	}
}
