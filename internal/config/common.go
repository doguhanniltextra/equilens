// Copyright 2026 doguhanniltextra
// SPDX-License-Identifier: Apache-2.0

package config

import (
	"fmt"

	"github.com/equilens/equilens/internal/fin"
)

// OutputFormat identifies a supported report output format.
type OutputFormat string

const (
	OutputTable OutputFormat = "table"
	OutputJSON  OutputFormat = "json"
	OutputCSV   OutputFormat = "csv"
	OutputMD    OutputFormat = "md"
	OutputHTML  OutputFormat = "html"
)

// Validate checks whether f is a supported output format.
func (f OutputFormat) Validate() error {
	switch f {
	case OutputTable, OutputJSON, OutputCSV, OutputMD, OutputHTML:
		return nil
	default:
		return fmt.Errorf("%w: unknown output format %q", ErrInvalidConfig, f)
	}
}

// RunConfig holds shared execution metadata for valuation and risk runs.
type RunConfig struct {
	Name          string       `json:"name,omitempty" yaml:"name,omitempty"`
	ValuationDate fin.Date     `json:"valuation_date,omitempty" yaml:"valuation_date,omitempty"`
	Currency      fin.Currency `json:"currency,omitempty" yaml:"currency,omitempty"`
	Seed          uint64       `json:"seed" yaml:"seed"`
	Workers       int          `json:"workers" yaml:"workers"`
}

// OutputConfig controls report output formats and target directory.
type OutputConfig struct {
	Formats   []OutputFormat `json:"formats" yaml:"formats"`
	Directory string         `json:"directory" yaml:"directory"`
}
