// Copyright 2026 doguhanniltextra
// SPDX-License-Identifier: Apache-2.0

// Package linalg provides dense matrix, covariance, Cholesky factorization,
// symmetry/PSD validation, and transparent PSD repair primitives for Equilens.
//
// Design rules:
//   - All matrix and vector inputs are validated for dimensions and finiteness;
//     NaN and ±Inf values are rejected with ErrNonFinite.
//   - Symmetry tolerance (DefaultSymmetryTol = 1e-10) and PSD eigenvalue/pivot
//     thresholds (DefaultPSDTol = 1e-12) are centralized and documented.
//   - Cholesky, RepairPSD, and Shrink never mutate their input Matrix.
//   - PSD repair is never silent: RepairPSD returns a PSDRepairResult
//     reporting the method used, whether repair occurred, and the Frobenius and
//     max-element deltas so callers can emit domain warnings.
package linalg
