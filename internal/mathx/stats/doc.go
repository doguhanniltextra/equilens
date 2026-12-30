// Copyright 2026 doguhanniltextra
// SPDX-License-Identifier: Apache-2.0

// Package stats provides numerically stable, finance-agnostic statistical
// primitives for Equilens valuation, risk, portfolio, and simulation packages.
//
// The package uses only the Go standard library and carries no financial domain
// or transport dependencies. All inputs are validated for finiteness: NaN and
// ±Inf values are rejected with ErrNonFinite rather than silently skipped or
// propagated.
//
// Conventions:
//   - Summation uses Neumaier's improved Kahan-Babuška compensated summation.
//   - SampleVariance and SampleStdDev use Bessel's correction (divisor n-1,
//     requiring n >= 2). PopulationVariance and PopulationStdDev use divisor n
//     (requiring n >= 1).
//   - Quantile and Percentile use Hyndman & Fan Type 7 linear interpolation
//     (matching R type=7 and NumPy's default linear method) without mutating
//     the caller's slice.
//   - Skewness computes the bias-corrected Fisher-Pearson sample skewness G1
//     (requiring n >= 3). ExcessKurtosis computes the bias-corrected sample
//     excess kurtosis G2, where a normal distribution has value 0 (requiring
//     n >= 4).
//   - AlmostEqual compares floats using |a - b| <= max(absTol, relTol * max(|a|, |b|)).
package stats
