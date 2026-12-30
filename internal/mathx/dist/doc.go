// Copyright 2026 doguhanniltextra
// SPDX-License-Identifier: Apache-2.0

// Package dist provides continuous probability distribution helpers (Normal,
// Student-t, and Chi-square) for Equilens valuation, risk, and backtesting.
//
// Parameter and domain policy:
//   - All distribution parameters are validated on construction (StdDev > 0,
//     DoF > 0, finite values); invalid parameters return ErrInvalidParameter or
//     ErrNonFinite.
//   - PDF, CDF, Survival, and InvCDF reject NaN inputs with ErrNonFinite.
//   - InvCDF requires probability p strictly in (0, 1) and returns
//     ErrInvalidParameter outside that interval.
//   - StudentT represents the standard Student-t distribution with variance
//     nu/(nu-2) for nu > 2; SampleStandardized scales variates to unit variance
//     when nu > 2.
package dist
