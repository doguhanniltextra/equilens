// Copyright 2026 doguhanniltextra
// SPDX-License-Identifier: Apache-2.0

package report

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/equilens/equilens/internal/fin"
)

// SchemaVersion identifies the canonical JSON report schema contract.
const SchemaVersion = "1.0.0"

// ErrInvalidFormat is returned when an unknown output format is requested.
var ErrInvalidFormat = errors.New("report: invalid format")

// Format identifies a supported report export format.
type Format string

const (
	FormatTable Format = "table"
	FormatJSON  Format = "json"
	FormatCSV   Format = "csv"
	FormatMD    Format = "md"
	FormatHTML  Format = "html"
)

// Validate checks that f is a supported report format.
func (f Format) Validate() error {
	switch f {
	case FormatTable, FormatJSON, FormatCSV, FormatMD, FormatHTML:
		return nil
	default:
		return fmt.Errorf("%w: %q (use table, json, csv, md, or html)", ErrInvalidFormat, f)
	}
}

// ParseFormat normalizes and validates a format string.
func ParseFormat(s string) (Format, error) {
	f := Format(strings.ToLower(strings.TrimSpace(s)))
	if err := f.Validate(); err != nil {
		return "", err
	}
	return f, nil
}

// Metadata holds audit, provenance, and reproducibility fields.
type Metadata struct {
	Title           string            `json:"title" yaml:"title"`
	RunID           string            `json:"run_id,omitempty" yaml:"run_id,omitempty"`
	Ticker          string            `json:"ticker,omitempty" yaml:"ticker,omitempty"`
	GeneratedAt     time.Time         `json:"generated_at" yaml:"generated_at"`
	SoftwareVersion string            `json:"software_version" yaml:"software_version"`
	ConfigHash      string            `json:"config_hash,omitempty" yaml:"config_hash,omitempty"`
	DataHashes      map[string]string `json:"data_hashes,omitempty" yaml:"data_hashes,omitempty"`
	Seed            uint64            `json:"seed,omitempty" yaml:"seed,omitempty"`
	Workers         int               `json:"workers,omitempty" yaml:"workers,omitempty"`
	BaseCurrency    fin.Currency      `json:"base_currency,omitempty" yaml:"base_currency,omitempty"`
}

// SortedDataHashes returns DataHashes keys and values in deterministic key order.
func (m Metadata) SortedDataHashes() [][2]string {
	if len(m.DataHashes) == 0 {
		return nil
	}
	keys := make([]string, 0, len(m.DataHashes))
	for k := range m.DataHashes {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	out := make([][2]string, len(keys))
	for i, k := range keys {
		out[i] = [2]string{k, m.DataHashes[k]}
	}
	return out
}

// Assumption documents one model input and its provenance source.
type Assumption struct {
	Name   string `json:"name" yaml:"name"`
	Value  string `json:"value" yaml:"value"`
	Unit   string `json:"unit,omitempty" yaml:"unit,omitempty"`
	Source string `json:"source,omitempty" yaml:"source,omitempty"`
}

// MetricRow is a single labeled scalar observation inside a report section.
type MetricRow struct {
	Label    string `json:"label" yaml:"label"`
	Value    string `json:"value" yaml:"value"`
	Unit     string `json:"unit,omitempty" yaml:"unit,omitempty"`
	Currency string `json:"currency,omitempty" yaml:"currency,omitempty"`
	Date     string `json:"date,omitempty" yaml:"date,omitempty"`
	Ticker   string `json:"ticker,omitempty" yaml:"ticker,omitempty"`
}

// TableData holds rectangular tabular data (e.g. DCF breakdown, grids, VaR table).
type TableData struct {
	Columns []string   `json:"columns" yaml:"columns"`
	Rows    [][]string `json:"rows" yaml:"rows"`
}

// BarItem represents a simple visual bar (for football field or risk contributions).
type BarItem struct {
	Label string  `json:"label" yaml:"label"`
	Low   float64 `json:"low" yaml:"low"`
	Mid   float64 `json:"mid" yaml:"mid"`
	High  float64 `json:"high" yaml:"high"`
	Unit  string  `json:"unit,omitempty" yaml:"unit,omitempty"`
}

// Section represents one named section of the normalized report.
// When Available is false, renderers display UnavailableReason explicitly
// instead of omitting or fabricating data.
type Section struct {
	ID                string      `json:"id" yaml:"id"`
	Title             string      `json:"title" yaml:"title"`
	Available         bool        `json:"available" yaml:"available"`
	UnavailableReason string      `json:"unavailable_reason,omitempty" yaml:"unavailable_reason,omitempty"`
	Note              string      `json:"note,omitempty" yaml:"note,omitempty"`
	Metrics           []MetricRow `json:"metrics,omitempty" yaml:"metrics,omitempty"`
	Table             *TableData  `json:"table,omitempty" yaml:"table,omitempty"`
	Bars              []BarItem   `json:"bars,omitempty" yaml:"bars,omitempty"`
}

// Report is the canonical, format-independent report model matching MAIN.md §18.
type Report struct {
	SchemaVersion    string          `json:"schema_version" yaml:"schema_version"`
	Metadata         Metadata        `json:"metadata" yaml:"metadata"`
	ExecutiveSummary Section         `json:"executive_summary" yaml:"executive_summary"`
	Assumptions      []Assumption    `json:"assumptions,omitempty" yaml:"assumptions,omitempty"`
	FootballField    Section         `json:"football_field" yaml:"football_field"`
	DCFBreakdown     Section         `json:"dcf_breakdown" yaml:"dcf_breakdown"`
	Sensitivity      Section         `json:"sensitivity" yaml:"sensitivity"`
	MonteCarlo       Section         `json:"monte_carlo" yaml:"monte_carlo"`
	RiskDashboard    Section         `json:"risk_dashboard" yaml:"risk_dashboard"`
	Backtest         Section         `json:"backtest" yaml:"backtest"`
	Trace            []fin.TraceStep `json:"trace,omitempty" yaml:"trace,omitempty"`
	Warnings         []fin.Warning   `json:"warnings,omitempty" yaml:"warnings,omitempty"`
	Limitations      []string        `json:"limitations,omitempty" yaml:"limitations,omitempty"`
	ExtraSections    []Section       `json:"extra_sections,omitempty" yaml:"extra_sections,omitempty"`
}

func unavailableSection(id, title string) Section {
	return Section{
		ID:                id,
		Title:             title,
		Available:         false,
		UnavailableReason: "data not provided for this run",
	}
}

// NewReport creates a canonical Report with all MAIN.md §18 sections initialized
// as explicitly unavailable until populated by callers.
func NewReport(meta Metadata) *Report {
	if meta.GeneratedAt.IsZero() {
		meta.GeneratedAt = time.Now().UTC()
	} else {
		meta.GeneratedAt = meta.GeneratedAt.UTC()
	}
	return &Report{
		SchemaVersion:    SchemaVersion,
		Metadata:         meta,
		ExecutiveSummary: unavailableSection("executive_summary", "Executive Summary"),
		FootballField:    unavailableSection("football_field", "Football Field Valuation"),
		DCFBreakdown:     unavailableSection("dcf_breakdown", "DCF Breakdown"),
		Sensitivity:      unavailableSection("sensitivity", "Sensitivity & Scenario Analysis"),
		MonteCarlo:       unavailableSection("monte_carlo", "Monte Carlo Distribution"),
		RiskDashboard:    unavailableSection("risk_dashboard", "Risk Dashboard (VaR / ES / Drawdown / Attribution)"),
		Backtest:         unavailableSection("backtest", "VaR Backtest"),
	}
}

// Sections returns all report sections in canonical display order.
func (r *Report) Sections() []Section {
	out := []Section{
		r.ExecutiveSummary,
		r.FootballField,
		r.DCFBreakdown,
		r.Sensitivity,
		r.MonteCarlo,
		r.RiskDashboard,
		r.Backtest,
	}
	out = append(out, r.ExtraSections...)
	return out
}

// JSONHash returns the hex SHA-256 hash of the canonical JSON representation.
func (r *Report) JSONHash() (string, error) {
	b, err := RenderJSON(r)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:]), nil
}
