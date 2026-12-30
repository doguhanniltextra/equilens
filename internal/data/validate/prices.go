// Copyright 2026 doguhanniltextra
// SPDX-License-Identifier: Apache-2.0

package validate

import (
	"fmt"
	"math"
	"sort"
	"time"

	"github.com/equilens/equilens/internal/fin"
	"github.com/equilens/equilens/internal/mathx/stats"
)

const dateLayout = "2006-01-02"

// ValidatePrices runs all enabled price series checks on points without
// mutating the input slice.
func ValidatePrices(source string, points []fin.PricePoint, cfg Config) ValidationResult {
	var res ValidationResult
	sorted, prepIssues := preparePricePoints(source, points)
	for _, issue := range prepIssues {
		res.Add(issue)
	}
	if len(sorted) == 0 {
		return res
	}

	res.Merge(checkPriceGapsSorted(source, sorted, cfg.PriceGaps))
	res.Merge(checkReturnOutliersSorted(source, sorted, cfg.ReturnOutliers))
	res.Merge(checkSplitJumpsSorted(source, sorted, cfg.SplitJumps))
	res.Merge(checkAdjCloseSorted(source, sorted, cfg.AdjClose))
	return res
}

// CheckPriceGaps checks OHLC structural sanity and missing trading days
// according to cfg.Calendar without mutating points.
func CheckPriceGaps(source string, points []fin.PricePoint, cfg PriceGapsConfig) ValidationResult {
	if !cfg.Enabled {
		return ValidationResult{}
	}
	sorted, prepIssues := preparePricePoints(source, points)
	var res ValidationResult
	for _, issue := range prepIssues {
		res.Add(issue)
	}
	res.Merge(checkPriceGapsSorted(source, sorted, cfg))
	return res
}

// CheckReturnOutliers detects daily return outliers whose z-score exceeds
// cfg.ZScoreThreshold using sample mean and standard deviation from
// internal/mathx/stats.
func CheckReturnOutliers(source string, points []fin.PricePoint, cfg ReturnOutliersConfig) ValidationResult {
	if !cfg.Enabled {
		return ValidationResult{}
	}
	sorted, _ := preparePricePoints(source, points)
	return checkReturnOutliersSorted(source, sorted, cfg)
}

// CheckSplitJumps detects single-day split-like price jumps in raw Close and
// compares them against AdjClose continuity.
func CheckSplitJumps(source string, points []fin.PricePoint, cfg SplitJumpsConfig) ValidationResult {
	if !cfg.Enabled {
		return ValidationResult{}
	}
	sorted, _ := preparePricePoints(source, points)
	return checkSplitJumpsSorted(source, sorted, cfg)
}

// CheckAdjCloseConsistency checks that AdjClose is positive when Close is
// positive and that daily AdjClose returns do not diverge erratically from
// Close returns without a split-like adjustment.
func CheckAdjCloseConsistency(source string, points []fin.PricePoint, cfg AdjCloseConfig) ValidationResult {
	if !cfg.Enabled {
		return ValidationResult{}
	}
	sorted, _ := preparePricePoints(source, points)
	return checkAdjCloseSorted(source, sorted, cfg)
}

func preparePricePoints(source string, points []fin.PricePoint) ([]fin.PricePoint, []ValidationIssue) {
	if len(points) == 0 {
		return nil, nil
	}
	out := make([]fin.PricePoint, 0, len(points))
	var issues []ValidationIssue
	for _, p := range points {
		if err := p.Validate(); err != nil {
			issues = append(issues, ValidationIssue{
				Code:        "INVALID_PRICE_POINT",
				Severity:    fin.SeverityError,
				Source:      source,
				Date:        string(p.Date),
				Message:     err.Error(),
				Remediation: "Ensure date uses YYYY-MM-DD and all OHLCV fields are finite and non-negative.",
			})
			continue
		}
		out = append(out, p)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Date < out[j].Date })

	dedup := make([]fin.PricePoint, 0, len(out))
	for i, p := range out {
		if i > 0 && out[i-1].Date == p.Date {
			issues = append(issues, ValidationIssue{
				Code:        "DUPLICATE_PRICE_DATE",
				Severity:    fin.SeverityError,
				Source:      source,
				Field:       "date",
				Date:        string(p.Date),
				Message:     fmt.Sprintf("duplicate price observation for date %s", p.Date),
				Remediation: "Remove or reconcile duplicate records for the same trading date.",
			})
			continue
		}
		dedup = append(dedup, p)
	}
	return dedup, issues
}

func checkPriceGapsSorted(source string, points []fin.PricePoint, cfg PriceGapsConfig) ValidationResult {
	var res ValidationResult
	if !cfg.Enabled {
		return res
	}
	sev := severityOr(cfg.Calendar.Severity, fin.SeverityWarn)

	for _, p := range points {
		if p.Close <= 0 {
			res.Add(ValidationIssue{
				Code:        "NON_POSITIVE_CLOSE",
				Severity:    fin.SeverityError,
				Source:      source,
				Field:       "close",
				Date:        string(p.Date),
				Message:     fmt.Sprintf("close price must be positive, got %.6g", p.Close),
				Remediation: "Verify source close price for this date.",
			})
		}
		if p.High < p.Low {
			res.Add(ValidationIssue{
				Code:        "INVALID_OHLC_RANGE",
				Severity:    fin.SeverityError,
				Source:      source,
				Field:       "high",
				Date:        string(p.Date),
				Message:     fmt.Sprintf("high (%.6g) is less than low (%.6g)", p.High, p.Low),
				Remediation: "Correct inverted high/low prices in the source dataset.",
			})
		} else if p.High > 0 && p.Low > 0 {
			if p.Close < p.Low || p.Close > p.High {
				res.Add(ValidationIssue{
					Code:        "CLOSE_OUTSIDE_RANGE",
					Severity:    sev,
					Source:      source,
					Field:       "close",
					Date:        string(p.Date),
					Message:     fmt.Sprintf("close (%.6g) falls outside [low=%.6g, high=%.6g]", p.Close, p.Low, p.High),
					Remediation: "Verify daily high/low/close consistency.",
				})
			}
			if p.Open > 0 && (p.Open < p.Low || p.Open > p.High) {
				res.Add(ValidationIssue{
					Code:        "OPEN_OUTSIDE_RANGE",
					Severity:    sev,
					Source:      source,
					Field:       "open",
					Date:        string(p.Date),
					Message:     fmt.Sprintf("open (%.6g) falls outside [low=%.6g, high=%.6g]", p.Open, p.Low, p.High),
					Remediation: "Verify daily open/high/low consistency.",
				})
			}
		}
	}

	policy := cfg.Calendar.Policy
	if policy == "" {
		policy = CalendarWeekdays
	}
	if policy == CalendarSkipGapCheck || len(points) < 2 {
		return res
	}

	for i := 1; i < len(points); i++ {
		prevDate, err1 := time.Parse(dateLayout, string(points[i-1].Date))
		currDate, err2 := time.Parse(dateLayout, string(points[i].Date))
		if err1 != nil || err2 != nil {
			continue
		}
		missing := missingTradingDays(prevDate, currDate, cfg.Calendar, policy)
		if len(missing) > cfg.Calendar.MaxAllowedGapDays {
			res.Add(ValidationIssue{
				Code:        "PRICE_GAP",
				Severity:    sev,
				Source:      source,
				Field:       "date",
				Date:        string(points[i].Date),
				Message:     fmt.Sprintf("missing %d expected trading day(s) between %s and %s (first missing: %s)", len(missing), points[i-1].Date, points[i].Date, missing[0]),
				Remediation: "Check whether missing dates are exchange holidays (configure CalendarConfig.Holidays or CalendarCustomTradingDays) or fetch missing bars.",
			})
		}
	}
	return res
}

func missingTradingDays(prev, curr time.Time, cal CalendarConfig, policy CalendarPolicy) []fin.Date {
	var missing []fin.Date
	for d := prev.AddDate(0, 0, 1); d.Before(curr); d = d.AddDate(0, 0, 1) {
		fd := fin.Date(d.Format(dateLayout))
		switch policy {
		case CalendarWeekdays:
			wd := d.Weekday()
			if wd == time.Saturday || wd == time.Sunday {
				continue
			}
			if cal.Holidays != nil && cal.Holidays[fd] {
				continue
			}
			missing = append(missing, fd)
		case CalendarCustomTradingDays:
			if cal.TradingDays != nil && cal.TradingDays[fd] {
				missing = append(missing, fd)
			}
		}
	}
	return missing
}

func checkReturnOutliersSorted(source string, points []fin.PricePoint, cfg ReturnOutliersConfig) ValidationResult {
	var res ValidationResult
	if !cfg.Enabled || len(points) < 2 {
		return res
	}
	threshold := cfg.ZScoreThreshold
	if threshold <= 0 {
		threshold = 4.0
	}
	minObs := cfg.MinObservations
	if minObs <= 0 {
		minObs = 10
	}
	sev := severityOr(cfg.Severity, fin.SeverityWarn)
	field := "close"
	if cfg.UseAdjClose {
		field = "adj_close"
	}

	type retPoint struct {
		date fin.Date
		ret  float64
	}
	var returns []retPoint
	var retValues []float64
	for i := 1; i < len(points); i++ {
		prev := priceValue(points[i-1], cfg.UseAdjClose)
		curr := priceValue(points[i], cfg.UseAdjClose)
		if prev <= 0 || curr <= 0 {
			continue
		}
		r := (curr - prev) / prev
		returns = append(returns, retPoint{date: points[i].Date, ret: r})
		retValues = append(retValues, r)
	}
	if len(retValues) < minObs {
		return res
	}
	mean, err := stats.Mean(retValues)
	if err != nil {
		return res
	}
	sd, err := stats.SampleStdDev(retValues)
	if err != nil || sd == 0 {
		return res
	}
	for _, rp := range returns {
		z := math.Abs(rp.ret-mean) / sd
		if z > threshold {
			res.Add(ValidationIssue{
				Code:        "RETURN_OUTLIER",
				Severity:    sev,
				Source:      source,
				Field:       field,
				Date:        string(rp.date),
				Message:     fmt.Sprintf("daily return %.2f%% has z-score %.2f exceeding threshold %.2f", rp.ret*100, z, threshold),
				Remediation: "Verify whether this move reflects a corporate action, data vendor error, or genuine market shock.",
			})
		}
	}
	return res
}

func checkSplitJumpsSorted(source string, points []fin.PricePoint, cfg SplitJumpsConfig) ValidationResult {
	var res ValidationResult
	if !cfg.Enabled || len(points) < 2 {
		return res
	}
	minRatio := cfg.MinJumpRatio
	if minRatio <= 1.0 {
		minRatio = 1.8
	}
	adjTol := cfg.AdjTolerance
	if adjTol <= 0 {
		adjTol = 0.10
	}
	sev := severityOr(cfg.Severity, fin.SeverityWarn)

	for i := 1; i < len(points); i++ {
		prev := points[i-1]
		curr := points[i]
		if prev.Close <= 0 || curr.Close <= 0 {
			continue
		}
		ratio := curr.Close / prev.Close
		invRatio := prev.Close / curr.Close
		if ratio < minRatio && invRatio < minRatio {
			continue
		}

		if prev.AdjClose > 0 && curr.AdjClose > 0 {
			adjRet := (curr.AdjClose - prev.AdjClose) / prev.AdjClose
			if math.Abs(adjRet) <= adjTol {
				res.Add(ValidationIssue{
					Code:        "SPLIT_JUMP_RAW_CLOSE",
					Severity:    fin.SeverityInfo,
					Source:      source,
					Field:       "close",
					Date:        string(curr.Date),
					Message:     fmt.Sprintf("raw close jumped %.2fx (%.4g -> %.4g) while adj_close remained continuous (%.2f%%)", ratio, prev.Close, curr.Close, adjRet*100),
					Remediation: "Use adj_close for return calculations; raw close reflects a split or consolidation.",
				})
				continue
			}
		}

		res.Add(ValidationIssue{
			Code:        "SPLIT_LIKE_JUMP",
			Severity:    sev,
			Source:      source,
			Field:       "close",
			Date:        string(curr.Date),
			Message:     fmt.Sprintf("split-like single-day jump of %.2fx (%.4g -> %.4g)", ratio, prev.Close, curr.Close),
			Remediation: "Confirm whether an unadjusted stock split or reverse split occurred on this date.",
		})
	}
	return res
}

func checkAdjCloseSorted(source string, points []fin.PricePoint, cfg AdjCloseConfig) ValidationResult {
	var res ValidationResult
	if !cfg.Enabled || len(points) == 0 {
		return res
	}
	maxDiv := cfg.MaxDailyDivergence
	if maxDiv <= 0 {
		maxDiv = 0.15
	}
	sev := severityOr(cfg.Severity, fin.SeverityWarn)

	for _, p := range points {
		if p.Close > 0 && p.AdjClose <= 0 {
			res.Add(ValidationIssue{
				Code:        "ADJ_CLOSE_NON_POSITIVE",
				Severity:    sev,
				Source:      source,
				Field:       "adj_close",
				Date:        string(p.Date),
				Message:     fmt.Sprintf("adj_close (%.6g) must be positive when close (%.6g) is positive", p.AdjClose, p.Close),
				Remediation: "Populate adj_close or verify upstream dividend/split adjustment.",
			})
		}
	}

	for i := 1; i < len(points); i++ {
		prev := points[i-1]
		curr := points[i]
		if prev.Close <= 0 || curr.Close <= 0 || prev.AdjClose <= 0 || curr.AdjClose <= 0 {
			continue
		}
		rawRet := (curr.Close - prev.Close) / prev.Close
		adjRet := (curr.AdjClose - prev.AdjClose) / prev.AdjClose
		// When raw close has a large split-like move (>= 1.8x or <= 1/1.8x),
		// adj_close is expected to diverge from raw close.
		ratio := curr.Close / prev.Close
		if ratio >= 1.8 || ratio <= 1.0/1.8 {
			continue
		}
		if diff := math.Abs(adjRet - rawRet); diff > maxDiv {
			res.Add(ValidationIssue{
				Code:        "ADJ_CLOSE_DIVERGENCE",
				Severity:    sev,
				Source:      source,
				Field:       "adj_close",
				Date:        string(curr.Date),
				Message:     fmt.Sprintf("adj_close return (%.2f%%) diverges from close return (%.2f%%) by %.2f%% without a split", adjRet*100, rawRet*100, diff*100),
				Remediation: "Inspect dividend/split adjustment factors between these two dates.",
			})
		}
	}
	return res
}

func priceValue(p fin.PricePoint, useAdj bool) float64 {
	if useAdj {
		return p.AdjClose
	}
	return p.Close
}

func severityOr(s, fallback fin.Severity) fin.Severity {
	if s.Validate() == nil {
		return s
	}
	return fallback
}
