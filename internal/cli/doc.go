// Copyright 2026 doguhanniltextra
// SPDX-License-Identifier: Apache-2.0

// Package cli implements the Equilens command-line interface as a thin
// orchestration layer over config, data, valuation, risk, portfolio, and report.
//
// Core calculation packages never import this package. Stdout carries only the
// requested output format (table, json, csv, md, html), while stderr carries
// errors, verbose diagnostics, and warnings.
package cli
