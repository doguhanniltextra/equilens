// Copyright 2026 doguhanniltextra
// SPDX-License-Identifier: Apache-2.0

// Package fin contains transport-neutral financial domain types shared by
// Equilens data, valuation, risk, and portfolio packages.
//
// The package describes values and their units. It does not perform financial
// calculations, load files, make network requests, or depend on CLI, API, UI,
// authentication, or reporting packages. Callers validate values at input
// boundaries with the provided Validate methods and constructors.
// No generic result aggregate is defined: valuation and risk results have
// different domain fields, while TraceStep and Warning are their shared
// building blocks.
//
// JSON field names are fixed by json tags. YAML field names are fixed by yaml
// tags for callers that choose a YAML codec; this package deliberately does
// not select or depend on one. YAML callers must run Validate after decoding,
// since arbitrary YAML codecs do not necessarily invoke JSON enum checks.
// time.Time values use Go's RFC3339-compatible
// JSON representation. PricePoint dates are date-only YYYY-MM-DD values;
// Period boundaries are instants with a half-open [Start, End) meaning.
package fin
