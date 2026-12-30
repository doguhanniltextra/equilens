// Copyright 2026 doguhanniltextra
// SPDX-License-Identifier: Apache-2.0

package valuation

import (
	"fmt"
	"math"
	"strings"

	"github.com/equilens/equilens/internal/fin"
)

// ValuationResult is the common output contract for valuation methods. Values
// are denominated in Currency; Trace and Warnings retain calculation order.
type ValuationResult struct {
	Method          string             `json:"method" yaml:"method"`
	EnterpriseValue float64            `json:"enterprise_value" yaml:"enterprise_value"`
	EquityValue     float64            `json:"equity_value" yaml:"equity_value"`
	PerShare        float64            `json:"per_share" yaml:"per_share"`
	Currency        fin.Currency       `json:"currency" yaml:"currency"`
	InflationBasis  fin.InflationBasis `json:"inflation_basis,omitempty" yaml:"inflation_basis,omitempty"`
	Assumptions     map[string]any     `json:"assumptions,omitempty" yaml:"assumptions,omitempty"`
	Trace           []fin.TraceStep    `json:"trace" yaml:"trace"`
	Warnings        []fin.Warning      `json:"warnings,omitempty" yaml:"warnings,omitempty"`
}

// Validate checks required identity, finite outputs and ordered trace/warning
// entries. It does not impose method-specific valuation identities.
func (r ValuationResult) Validate() error {
	if strings.TrimSpace(r.Method) == "" {
		return fmt.Errorf("%w: method is required", fin.ErrInvalidValue)
	}
	if err := r.Currency.Validate(); err != nil {
		return err
	}
	if r.InflationBasis != "" {
		if err := r.InflationBasis.Validate(); err != nil {
			return err
		}
	}
	for _, field := range []struct {
		name  string
		value float64
	}{{"enterprise value", r.EnterpriseValue}, {"equity value", r.EquityValue}, {"per-share value", r.PerShare}} {
		if math.IsNaN(field.value) || math.IsInf(field.value, 0) {
			return fmt.Errorf("%w: %s must be finite", fin.ErrInvalidValue, field.name)
		}
	}
	for i, step := range r.Trace {
		if strings.TrimSpace(step.Name) == "" || strings.TrimSpace(step.Description) == "" || math.IsNaN(step.Value) || math.IsInf(step.Value, 0) {
			return fmt.Errorf("%w: invalid trace step %d", fin.ErrInvalidValue, i)
		}
	}
	for i, warning := range r.Warnings {
		if err := warning.Validate(); err != nil {
			return fmt.Errorf("warning %d: %w", i, err)
		}
	}
	return nil
}
