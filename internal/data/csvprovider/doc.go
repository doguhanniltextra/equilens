// Copyright 2026 doguhanniltextra
// SPDX-License-Identifier: Apache-2.0

// Package csvprovider implements data.DataProvider for offline CSV and JSON
// files supplied by the user or uploaded via the local UI.
//
// CSV price format:
//   - Required header columns (any column order, case-insensitive):
//     date, open, high, low, close, adj_close, volume
//   - date must use YYYY-MM-DD (calendar date, no timezone).
//   - Numeric fields use '.' as the decimal separator and must be finite and
//     non-negative. AdjClose is split- and dividend-adjusted; Close is raw.
//
// CSV fundamentals format:
//   - Required header columns (any column order, case-insensitive):
//     ticker, currency, shares_out, diluted_shares, inflation, fiscal_year,
//     start, end, period_type, revenue, ebitda, ebit, net_income, d_and_a,
//     cap_ex, change_nwc, cash, debt, minority_interest, preferred_equity,
//     book_value_equity, dividends_per_share
//   - start and end use RFC3339 timestamps (or YYYY-MM-DD, interpreted at UTC
//     midnight) with half-open [Start, End) semantics.
//   - Monetary amounts are in currency; shares_out and diluted_shares are
//     total share counts (not thousands or millions).
//
// Ordering, duplicates, and range filtering:
//   - Unsorted input rows are sorted chronologically by date/period.
//   - Duplicate dates or duplicate financial period identities are rejected with
//     data.ErrDuplicateRecord rather than silently merged.
//   - Prices and Benchmark filter inclusively to [from, to] when non-zero.
//
// Data licensing note: Equilens includes only synthetic fixtures; users supply
// their own licensed market or company data at runtime.
package csvprovider
