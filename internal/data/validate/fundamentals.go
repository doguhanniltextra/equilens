// Copyright 2026 doguhanniltextra
// SPDX-License-Identifier: Apache-2.0

package validate

import (
	"fmt"
	"math"

	"github.com/equilens/equilens/internal/fin"
)

// ValidateFundamentals runs all enabled fundamentals sanity checks on f without
// mutating the input struct.
func ValidateFundamentals(source string, f fin.Fundamentals, cfg Config) ValidationResult {
	return CheckFundamentals(source, f, cfg.Fundamentals)
}

// CheckFundamentals checks revenue, balance sheet/equity items, share counts,
// currency, and unit consistency for a single Fundamentals record without
// mutating f.
func CheckFundamentals(source string, f fin.Fundamentals, cfg FundamentalsConfig) ValidationResult {
	var res ValidationResult
	if !cfg.Enabled {
		return res
	}
	if source == "" {
		source = f.Ticker
	}

	sev := severityOr(cfg.Severity, fin.SeverityWarn)
	critSev := sev
	if cfg.ErrorOnCritical {
		critSev = fin.SeverityError
	}

	if err := f.Validate(); err != nil {
		res.Add(ValidationIssue{
			Code:        "INVALID_FUNDAMENTALS",
			Severity:    fin.SeverityError,
			Source:      source,
			Message:     err.Error(),
			Remediation: "Ensure ticker, currency, inflation basis, share counts, and sorted periods are valid.",
		})
	}

	if cfg.ExpectedCurrency != "" && f.Currency != cfg.ExpectedCurrency {
		res.Add(ValidationIssue{
			Code:        "CURRENCY_MISMATCH",
			Severity:    critSev,
			Source:      source,
			Field:       "currency",
			Message:     fmt.Sprintf("currency %q does not match expected %q", f.Currency, cfg.ExpectedCurrency),
			Remediation: "Convert or filter fundamentals to the expected reporting currency.",
		})
	}

	if f.SharesOut <= 0 {
		res.Add(ValidationIssue{
			Code:        "NON_POSITIVE_SHARES_OUT",
			Severity:    critSev,
			Source:      source,
			Field:       "shares_out",
			Message:     fmt.Sprintf("shares_out must be positive, got %.6g", f.SharesOut),
			Remediation: "Provide total basic shares outstanding (not in thousands or millions).",
		})
	}
	if f.DilutedShares > 0 && f.SharesOut > 0 && f.DilutedShares < f.SharesOut {
		res.Add(ValidationIssue{
			Code:        "DILUTED_SHARES_LT_BASIC",
			Severity:    sev,
			Source:      source,
			Field:       "diluted_shares",
			Message:     fmt.Sprintf("diluted_shares (%.6g) is less than shares_out (%.6g)", f.DilutedShares, f.SharesOut),
			Remediation: "Verify basic and diluted share counts use the same unit scale.",
		})
	}

	for _, p := range f.Periods {
		dateLabel := p.Period.End.UTC().Format(dateLayout)
		if p.Period.End.IsZero() {
			dateLabel = fmt.Sprintf("FY%d", p.FiscalYear)
		}

		if p.Revenue < 0 {
			res.Add(ValidationIssue{
				Code:        "NEGATIVE_REVENUE",
				Severity:    sev,
				Source:      source,
				Field:       "revenue",
				Date:        dateLabel,
				Message:     fmt.Sprintf("negative revenue %.6g in FY%d (%s)", p.Revenue, p.FiscalYear, p.PeriodType),
				Remediation: "Confirm whether negative revenue reflects an accounting restatement or sign error.",
			})
		}

		if p.Cash < 0 {
			res.Add(ValidationIssue{
				Code:        "NEGATIVE_CASH",
				Severity:    critSev,
				Source:      source,
				Field:       "cash",
				Date:        dateLabel,
				Message:     fmt.Sprintf("negative cash %.6g in FY%d (%s)", p.Cash, p.FiscalYear, p.PeriodType),
				Remediation: "Cash and equivalents cannot be negative; check overdraft classification or sign.",
			})
		}

		if p.Debt < 0 {
			res.Add(ValidationIssue{
				Code:        "NEGATIVE_DEBT",
				Severity:    critSev,
				Source:      source,
				Field:       "debt",
				Date:        dateLabel,
				Message:     fmt.Sprintf("negative debt %.6g in FY%d (%s)", p.Debt, p.FiscalYear, p.PeriodType),
				Remediation: "Total debt must be non-negative; verify balance sheet mapping.",
			})
		}

		if p.MinorityInterest < 0 {
			res.Add(ValidationIssue{
				Code:        "NEGATIVE_MINORITY_INTEREST",
				Severity:    sev,
				Source:      source,
				Field:       "minority_interest",
				Date:        dateLabel,
				Message:     fmt.Sprintf("negative minority interest %.6g in FY%d (%s)", p.MinorityInterest, p.FiscalYear, p.PeriodType),
				Remediation: "Verify non-controlling interest sign convention.",
			})
		}

		if p.PreferredEquity < 0 {
			res.Add(ValidationIssue{
				Code:        "NEGATIVE_PREFERRED_EQUITY",
				Severity:    critSev,
				Source:      source,
				Field:       "preferred_equity",
				Date:        dateLabel,
				Message:     fmt.Sprintf("negative preferred equity %.6g in FY%d (%s)", p.PreferredEquity, p.FiscalYear, p.PeriodType),
				Remediation: "Preferred equity must be non-negative.",
			})
		}

		if p.BookValueEquity < 0 {
			bookSev := sev
			if !cfg.AllowNegativeBookEquity {
				bookSev = critSev
			}
			res.Add(ValidationIssue{
				Code:        "NEGATIVE_BOOK_EQUITY",
				Severity:    bookSev,
				Source:      source,
				Field:       "book_value_equity",
				Date:        dateLabel,
				Message:     fmt.Sprintf("negative book value of equity %.6g in FY%d (%s)", p.BookValueEquity, p.FiscalYear, p.PeriodType),
				Remediation: "Verify whether accumulated deficit/buybacks explain negative book equity or if liabilities/assets were swapped.",
			})
		}

		if p.DividendsPerShare < 0 {
			res.Add(ValidationIssue{
				Code:        "NEGATIVE_DIVIDENDS_PER_SHARE",
				Severity:    critSev,
				Source:      source,
				Field:       "dividends_per_share",
				Date:        dateLabel,
				Message:     fmt.Sprintf("negative dividends_per_share %.6g in FY%d (%s)", p.DividendsPerShare, p.FiscalYear, p.PeriodType),
				Remediation: "Dividends per share must be non-negative.",
			})
		}

		if p.DandA >= 0 && p.EBIT > p.EBITDA && (p.EBIT != 0 || p.EBITDA != 0) {
			res.Add(ValidationIssue{
				Code:        "EBIT_EXCEEDS_EBITDA",
				Severity:    sev,
				Source:      source,
				Field:       "ebit",
				Date:        dateLabel,
				Message:     fmt.Sprintf("EBIT (%.6g) exceeds EBITDA (%.6g) with non-negative D&A (%.6g)", p.EBIT, p.EBITDA, p.DandA),
				Remediation: "Check D&A sign and EBIT/EBITDA field mapping.",
			})
		}

		// Unit scale consistency heuristic: total dividends paid = DPS * SharesOut
		// should not dwarf positive revenue by orders of magnitude (which commonly
		// indicates shares are in raw units while statements are in millions/thousands).
		if p.DividendsPerShare > 0 && f.SharesOut > 0 && p.Revenue > 0 {
			totalDividends := p.DividendsPerShare * f.SharesOut
			if totalDividends > p.Revenue*10 {
				res.Add(ValidationIssue{
					Code:        "UNIT_SCALE_SUSPECT",
					Severity:    sev,
					Source:      source,
					Field:       "shares_out",
					Date:        dateLabel,
					Message:     fmt.Sprintf("implied total dividends (%.6g) exceed 10x revenue (%.6g); possible unit mismatch between shares_out and monetary fields", totalDividends, p.Revenue),
					Remediation: "Ensure monetary fields and share counts use consistent raw units (not mixed millions/raw).",
				})
			}
		}
	}

	return res
}

// CheckFundamentalsSeries validates each snapshot in snapshots and additionally
// checks cross-snapshot currency, inflation basis, and share count continuity.
func CheckFundamentalsSeries(source string, snapshots []fin.Fundamentals, cfg FundamentalsConfig) ValidationResult {
	var res ValidationResult
	if !cfg.Enabled || len(snapshots) == 0 {
		return res
	}
	sev := severityOr(cfg.Severity, fin.SeverityWarn)
	critSev := sev
	if cfg.ErrorOnCritical {
		critSev = fin.SeverityError
	}
	maxShareChange := cfg.MaxShareCountChangeRatio
	if maxShareChange <= 0 {
		maxShareChange = 0.50
	}

	baseCurrency := snapshots[0].Currency
	baseInflation := snapshots[0].Inflation

	for i, f := range snapshots {
		res.Merge(CheckFundamentals(source, f, cfg))
		if i == 0 {
			continue
		}
		if f.Currency != baseCurrency {
			res.Add(ValidationIssue{
				Code:        "CURRENCY_INCONSISTENCY",
				Severity:    critSev,
				Source:      source,
				Field:       "currency",
				Message:     fmt.Sprintf("snapshot %d currency %q differs from baseline %q", i, f.Currency, baseCurrency),
				Remediation: "Normalize all snapshots to a single reporting currency.",
			})
		}
		if f.Inflation != baseInflation {
			res.Add(ValidationIssue{
				Code:        "INFLATION_BASIS_INCONSISTENCY",
				Severity:    sev,
				Source:      source,
				Field:       "inflation",
				Message:     fmt.Sprintf("snapshot %d inflation basis %q differs from baseline %q", i, f.Inflation, baseInflation),
				Remediation: "Avoid mixing nominal and inflation-adjusted statements in one series.",
			})
		}
		prevShares := snapshots[i-1].SharesOut
		if prevShares > 0 && f.SharesOut > 0 {
			changeRatio := math.Abs(f.SharesOut-prevShares) / prevShares
			if changeRatio > maxShareChange {
				res.Add(ValidationIssue{
					Code:        "SHARE_COUNT_DISCONTINUITY",
					Severity:    sev,
					Source:      source,
					Field:       "shares_out",
					Message:     fmt.Sprintf("shares_out changed by %.1f%% (%.6g -> %.6g) between snapshots %d and %d", changeRatio*100, prevShares, f.SharesOut, i-1, i),
					Remediation: "Verify whether a stock split, reverse split, or unit scale change occurred.",
				})
			}
		}
	}
	return res
}
