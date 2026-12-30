// Copyright 2026 doguhanniltextra
// SPDX-License-Identifier: Apache-2.0

package rng_test

import (
	"sync"
	"testing"

	"github.com/equilens/equilens/internal/mathx/rng"
	"github.com/equilens/equilens/internal/mathx/stats"
)

func TestDeriveChunkSeedDeterminismAndIndependence(t *testing.T) {
	t.Parallel()

	a1, a2 := rng.DeriveChunkSeed(42, 7)
	b1, b2 := rng.DeriveChunkSeed(42, 7)
	if a1 != b1 || a2 != b2 {
		t.Fatalf("DeriveChunkSeed not deterministic: (%d,%d) != (%d,%d)", a1, a2, b1, b2)
	}

	c1, c2 := rng.DeriveChunkSeed(42, 8)
	if a1 == c1 && a2 == c2 {
		t.Fatal("distinct chunk indices produced identical seeds")
	}

	d1, d2 := rng.DeriveChunkSeed(43, 7)
	if a1 == d1 && a2 == d2 {
		t.Fatal("distinct master seeds produced identical seeds")
	}
}

func TestChunkStreamWorkerOrderIndependence(t *testing.T) {
	t.Parallel()

	const (
		masterSeed uint64 = 123456
		numChunks         = 8
		draws             = 50
	)

	// Sequential baseline.
	seq := make([][]float64, numChunks)
	for c := 0; c < numChunks; c++ {
		s := rng.NewChunkStream(masterSeed, uint64(c))
		seq[c] = make([]float64, draws)
		for i := 0; i < draws; i++ {
			if i%2 == 0 {
				seq[c][i] = s.Float64()
			} else {
				seq[c][i] = s.NormFloat64()
			}
		}
	}

	// Parallel execution in reverse/arbitrary goroutine scheduling.
	par := make([][]float64, numChunks)
	var wg sync.WaitGroup
	for c := numChunks - 1; c >= 0; c-- {
		wg.Add(1)
		go func(chunk int) {
			defer wg.Done()
			s := rng.NewChunkStream(masterSeed, uint64(chunk))
			out := make([]float64, draws)
			for i := 0; i < draws; i++ {
				if i%2 == 0 {
					out[i] = s.Float64()
				} else {
					out[i] = s.NormFloat64()
				}
			}
			par[chunk] = out
		}(c)
	}
	wg.Wait()

	for c := 0; c < numChunks; c++ {
		for i := 0; i < draws; i++ {
			if seq[c][i] != par[c][i] {
				t.Fatalf("chunk %d draw %d mismatch: seq=%v par=%v", c, i, seq[c][i], par[c][i])
			}
		}
	}
}

func TestStreamMomentsAndRange(t *testing.T) {
	t.Parallel()

	const n = 20000
	s := rng.NewStream(99)

	var unifAcc, normAcc stats.Welford
	for i := 0; i < n; i++ {
		u := s.Float64()
		if u < 0 || u >= 1 {
			t.Fatalf("Float64 out of [0,1): %v", u)
		}
		if err := unifAcc.Add(u); err != nil {
			t.Fatalf("unifAcc.Add error: %v", err)
		}
		if err := normAcc.Add(s.NormFloat64()); err != nil {
			t.Fatalf("normAcc.Add error: %v", err)
		}
	}

	uMean, _ := unifAcc.Mean()
	uVar, _ := unifAcc.SampleVariance()
	if !stats.AlmostEqual(uMean, 0.5, 0.02, 0) {
		t.Fatalf("uniform mean = %v, want ~0.5", uMean)
	}
	if !stats.AlmostEqual(uVar, 1.0/12.0, 0.01, 0) {
		t.Fatalf("uniform var = %v, want ~0.0833", uVar)
	}

	nMean, _ := normAcc.Mean()
	nVar, _ := normAcc.SampleVariance()
	if !stats.AlmostEqual(nMean, 0.0, 0.03, 0) {
		t.Fatalf("normal mean = %v, want ~0.0", nMean)
	}
	if !stats.AlmostEqual(nVar, 1.0, 0.04, 0) {
		t.Fatalf("normal var = %v, want ~1.0", nVar)
	}
}
