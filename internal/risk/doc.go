// Copyright 2026 doguhanniltextra
// SPDX-License-Identifier: Apache-2.0

// Package risk implements statistical building blocks for portfolio risk analysis:
// simple and log returns, calendar alignment with diagnosed forward-fill, horizon
// aggregation, historical/EWMA/rolling/OHLC volatility estimators, OLS and rolling
// beta with standard error, R², and Student-t confidence intervals, Blume adjustment,
// and sample or Ledoit-Wolf shrunk covariance/correlation matrices with explicit
// PSD-repair diagnostics.
//
// All public functions preserve deterministic ordering (sorted asset tickers and
// ascending calendar dates) and surface data anomalies via explicit errors or
// structured fin.Warning values instead of silently modifying inputs.
package risk
