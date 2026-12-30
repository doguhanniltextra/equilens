// Copyright 2026 doguhanniltextra
// SPDX-License-Identifier: Apache-2.0

package validate

import (
	"fmt"
	"strings"

	"github.com/equilens/equilens/internal/data"
	"github.com/equilens/equilens/internal/fin"
)

// ValidationIssue describes a single data quality finding without mutating the
// underlying dataset.
type ValidationIssue struct {
	Code        string       `json:"code" yaml:"code"`
	Severity    fin.Severity `json:"severity" yaml:"severity"`
	Source      string       `json:"source,omitempty" yaml:"source,omitempty"`
	Field       string       `json:"field,omitempty" yaml:"field,omitempty"`
	Date        string       `json:"date,omitempty" yaml:"date,omitempty"`
	Message     string       `json:"message" yaml:"message"`
	Remediation string       `json:"remediation,omitempty" yaml:"remediation,omitempty"`
}

// ValidationResult aggregates structured issues and fin.Warning entries
// produced by one or more validation checks.
type ValidationResult struct {
	Warnings []fin.Warning     `json:"warnings,omitempty" yaml:"warnings,omitempty"`
	Issues   []ValidationIssue `json:"issues,omitempty" yaml:"issues,omitempty"`
}

// Add appends issue to Issues and records a corresponding fin.Warning in
// Warnings.
func (r *ValidationResult) Add(issue ValidationIssue) {
	r.Issues = append(r.Issues, issue)
	r.Warnings = append(r.Warnings, fin.Warning{
		Code:     issue.Code,
		Message:  formatWarningMessage(issue),
		Severity: issue.Severity,
	})
}

// Merge appends all issues and warnings from other into r.
func (r *ValidationResult) Merge(other ValidationResult) {
	r.Issues = append(r.Issues, other.Issues...)
	r.Warnings = append(r.Warnings, other.Warnings...)
}

// HasErrors reports whether any recorded issue or warning has
// fin.SeverityError. Per CLI/API policy, callers must abort the run when
// HasErrors returns true.
func (r ValidationResult) HasErrors() bool {
	for _, issue := range r.Issues {
		if issue.Severity == fin.SeverityError {
			return true
		}
	}
	for _, w := range r.Warnings {
		if w.Severity == fin.SeverityError {
			return true
		}
	}
	return false
}

// Errors returns only the issues with fin.SeverityError.
func (r ValidationResult) Errors() []ValidationIssue {
	var out []ValidationIssue
	for _, issue := range r.Issues {
		if issue.Severity == fin.SeverityError {
			out = append(out, issue)
		}
	}
	return out
}

// Err returns nil if HasErrors is false, or an error wrapping
// data.ErrInvalidData summarizing the error-level issues.
func (r ValidationResult) Err() error {
	errs := r.Errors()
	if len(errs) == 0 {
		return nil
	}
	msgs := make([]string, 0, len(errs))
	for _, e := range errs {
		msgs = append(msgs, formatWarningMessage(e))
	}
	return fmt.Errorf("%w: %s", data.ErrInvalidData, strings.Join(msgs, "; "))
}

func formatWarningMessage(issue ValidationIssue) string {
	var prefix []string
	if issue.Source != "" {
		prefix = append(prefix, issue.Source)
	}
	if issue.Date != "" {
		prefix = append(prefix, issue.Date)
	}
	if issue.Field != "" {
		prefix = append(prefix, issue.Field)
	}
	if len(prefix) == 0 {
		return issue.Message
	}
	return fmt.Sprintf("[%s] %s", strings.Join(prefix, " "), issue.Message)
}

// CalendarPolicy controls how missing dates are detected in a price series.
type CalendarPolicy string

const (
	// CalendarWeekdays expects every Monday-Friday date between the first and
	// last observation, excluding any configured Holidays.
	CalendarWeekdays CalendarPolicy = "weekdays"

	// CalendarCustomTradingDays expects every date in CalendarConfig.TradingDays
	// that falls strictly between the first and last observation.
	CalendarCustomTradingDays CalendarPolicy = "custom_trading_days"

	// CalendarSkipGapCheck disables missing-date gap detection entirely.
	CalendarSkipGapCheck CalendarPolicy = "skip_gap_check"
)

// CalendarConfig configures missing-date gap detection.
type CalendarConfig struct {
	// Policy selects the trading calendar rule. Defaults to CalendarWeekdays.
	Policy CalendarPolicy

	// TradingDays is the explicit set of expected trading dates used when
	// Policy is CalendarCustomTradingDays.
	TradingDays map[fin.Date]bool

	// Holidays is an optional set of non-trading dates excluded when Policy is
	// CalendarWeekdays.
	Holidays map[fin.Date]bool

	// MaxAllowedGapDays is the maximum number of consecutive missing trading
	// days allowed before an issue is emitted (0 flags any missing trading day).
	MaxAllowedGapDays int

	// Severity overrides the severity of gap issues (defaults to fin.SeverityWarn).
	Severity fin.Severity
}

// PriceGapsConfig configures price gap and OHLC structural checks.
type PriceGapsConfig struct {
	Enabled  bool
	Calendar CalendarConfig
}

// ReturnOutliersConfig configures z-score return outlier detection.
type ReturnOutliersConfig struct {
	Enabled         bool
	ZScoreThreshold float64      // Default: 4.0
	MinObservations int          // Default: 10
	UseAdjClose     bool         // Default: false (uses Close)
	Severity        fin.Severity // Default: fin.SeverityWarn
}

// SplitJumpsConfig configures split-like single-day price jump detection.
type SplitJumpsConfig struct {
	Enabled      bool
	MinJumpRatio float64      // Default: 1.8 (flags >= 1.8x or <= 1/1.8x)
	AdjTolerance float64      // Default: 0.10 (10% difference between Close and AdjClose returns)
	Severity     fin.Severity // Default: fin.SeverityWarn
}

// AdjCloseConfig configures adjusted-close vs close consistency checks.
type AdjCloseConfig struct {
	Enabled            bool
	MaxDailyDivergence float64      // Default: 0.15 (max |ret_adj - ret_close| when no split jump)
	Severity           fin.Severity // Default: fin.SeverityWarn
}

// FundamentalsConfig configures fundamentals sanity checks.
type FundamentalsConfig struct {
	Enabled                  bool
	ExpectedCurrency         fin.Currency // Optional; if non-empty, checks Currency == ExpectedCurrency
	AllowNegativeBookEquity  bool         // Default: true (emits warn if false or warn-level check)
	MaxShareCountChangeRatio float64      // Default: 0.50 (50% change across snapshots/periods)
	Severity                 fin.Severity // Default: fin.SeverityWarn
	ErrorOnCritical          bool         // Default: true (invalid currency, negative cash/debt/shares -> error)
}

// Config holds the configuration for the full validation pipeline.
type Config struct {
	PriceGaps      PriceGapsConfig
	ReturnOutliers ReturnOutliersConfig
	SplitJumps     SplitJumpsConfig
	AdjClose       AdjCloseConfig
	Fundamentals   FundamentalsConfig
}

// DefaultConfig returns a Config with sensible defaults for all checks.
func DefaultConfig() Config {
	return Config{
		PriceGaps: PriceGapsConfig{
			Enabled: true,
			Calendar: CalendarConfig{
				Policy:   CalendarWeekdays,
				Severity: fin.SeverityWarn,
			},
		},
		ReturnOutliers: ReturnOutliersConfig{
			Enabled:         true,
			ZScoreThreshold: 4.0,
			MinObservations: 10,
			Severity:        fin.SeverityWarn,
		},
		SplitJumps: SplitJumpsConfig{
			Enabled:      true,
			MinJumpRatio: 1.8,
			AdjTolerance: 0.10,
			Severity:     fin.SeverityWarn,
		},
		AdjClose: AdjCloseConfig{
			Enabled:            true,
			MaxDailyDivergence: 0.15,
			Severity:           fin.SeverityWarn,
		},
		Fundamentals: FundamentalsConfig{
			Enabled:                  true,
			AllowNegativeBookEquity:  true,
			MaxShareCountChangeRatio: 0.50,
			Severity:                 fin.SeverityWarn,
			ErrorOnCritical:          true,
		},
	}
}
