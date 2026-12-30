// Copyright 2026 doguhanniltextra
// SPDX-License-Identifier: Apache-2.0

// Package validate implements non-mutating data quality checks for market
// price series and company fundamentals.
//
// Validation never silently alters, drops, or repairs input records. Instead,
// every anomaly is surfaced as a structured ValidationIssue with a machine-readable
// code, severity (using fin.Severity), source, field, date, human-readable
// message, and suggested remediation.
//
// # CLI and API Severity Behavior
//
// Callers in CLI commands and API handlers must enforce the following contract
// based on ValidationResult:
//   - fin.SeverityError (ValidationResult.HasErrors() == true): aborts the run
//     and returns an error to the caller without proceeding to downstream
//     financial calculations.
//   - fin.SeverityWarn: does not abort the run; warnings are attached to
//     ValidationResult.Warnings and surfaced in the final report or API response.
//   - fin.SeverityInfo: informational notice attached to ValidationResult.Issues
//     (and Warnings if recorded) without aborting the run.
package validate
