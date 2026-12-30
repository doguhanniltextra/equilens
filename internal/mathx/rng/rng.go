// Copyright 2026 doguhanniltextra
// SPDX-License-Identifier: Apache-2.0

package rng

import (
	"math"
	"math/rand/v2"
)

const goldenGamma uint64 = 0x9e3779b97f4a7c15

// DeriveChunkSeed deterministically derives a 128-bit PCG seed pair (s1, s2)
// from a master seed and chunk index using SplitMix64 mixing.
func DeriveChunkSeed(masterSeed, chunkIndex uint64) (uint64, uint64) {
	x := masterSeed ^ splitMix64(chunkIndex+goldenGamma)
	s1 := splitMix64(x)
	s2 := splitMix64(x + goldenGamma)
	return s1, s2
}

func splitMix64(z uint64) uint64 {
	z += goldenGamma
	z = (z ^ (z >> 30)) * 0xbf58476d1ce4e5b9
	z = (z ^ (z >> 27)) * 0x94d049bb133111eb
	return z ^ (z >> 31)
}

// Stream is an independent, deterministic pseudo-random number stream.
type Stream struct {
	pcg       *rand.PCG
	hasSpare  bool
	spareNorm float64
}

// NewChunkStream creates a deterministic Stream for the given masterSeed and chunkIndex.
func NewChunkStream(masterSeed, chunkIndex uint64) *Stream {
	s1, s2 := DeriveChunkSeed(masterSeed, chunkIndex)
	return &Stream{
		pcg: rand.NewPCG(s1, s2),
	}
}

// NewStream creates a deterministic Stream from a single seed.
func NewStream(seed uint64) *Stream {
	return NewChunkStream(seed, 0)
}

// Uint64 returns a uniformly distributed 64-bit unsigned integer.
func (s *Stream) Uint64() uint64 {
	return s.pcg.Uint64()
}

// Float64 returns a uniformly distributed float64 in [0.0, 1.0).
func (s *Stream) Float64() float64 {
	// Use top 53 bits to form an IEEE-754 float64 in [0, 1), matching Go's standard mapping.
	return float64(s.pcg.Uint64()>>11) / (1 << 53)
}

// NormFloat64 returns a standard normal N(0, 1) variate using the Box-Muller transform.
func (s *Stream) NormFloat64() float64 {
	if s.hasSpare {
		s.hasSpare = false
		return s.spareNorm
	}
	var u1 float64
	for {
		u1 = s.Float64()
		if u1 > 0 {
			break
		}
	}
	u2 := s.Float64()
	r := math.Sqrt(-2.0 * math.Log(u1))
	theta := 2.0 * math.Pi * u2
	s.spareNorm = r * math.Sin(theta)
	s.hasSpare = true
	return r * math.Cos(theta)
}
