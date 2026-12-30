// Copyright 2026 doguhanniltextra
// SPDX-License-Identifier: Apache-2.0

// Package report normalizes valuation, risk, backtest, assumption, trace, and
// audit metadata into a single canonical Report model and renders it consistently
// as table, JSON, CSV, Markdown, and self-contained offline HTML.
//
// Renderers perform no financial calculations and never fabricate missing data:
// unpopulated sections are explicitly reported as unavailable, and all warnings
// and ordered trace steps are preserved across every format.
package report
