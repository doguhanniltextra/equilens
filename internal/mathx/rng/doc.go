// Copyright 2026 doguhanniltextra
// SPDX-License-Identifier: Apache-2.0

// Package rng provides deterministic, splittable random number streams for
// Equilens Monte Carlo simulations and statistical tests.
//
// Determinism and version guarantee (v1):
//   - Per-chunk seeds are derived from (masterSeed, chunkIndex) via SplitMix64
//     mixing, independent of goroutine count or worker scheduling order.
//   - Each Stream is backed by Go's math/rand/v2 PCG generator seeded with the
//     derived 128-bit state, and uses a self-contained Box-Muller transform for
//     NormFloat64.
//   - For a fixed masterSeed, chunkIndex, and draw sequence, outputs are
//     reproducible across worker counts and supported platforms.
//
// A Stream is not safe for concurrent use by multiple goroutines; each worker
// or chunk must use its own Stream.
package rng
