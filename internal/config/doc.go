// Copyright 2026 doguhanniltextra
// SPDX-License-Identifier: Apache-2.0

// Package config defines typed configuration schemas, enumerations,
// non-shared default constructors, and structured validation error types for
// Equilens valuation runs, risk runs, and server deployments.
//
// Conventions:
//   - All rates, growth assumptions, margins, confidence levels, and portfolio
//     weights are expressed as decimal fractions (for example, 0.30 means 30%).
//   - Default constructors (DefaultValuationConfig, DefaultRiskRunConfig,
//     DefaultServerConfig) return fresh copies on every call and never share
//     mutable global slices or maps across runs.
//   - Strict YAML loading, unknown-field rejection, line/column reporting, and
//     cross-field validation (such as WACC > g, weights summing to 1, and
//     loopback-only binding when auth.mode is "none") are enforced at load time
//     by the config loader.
package config
