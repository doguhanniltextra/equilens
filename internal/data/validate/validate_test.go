// Copyright 2026 doguhanniltextra
// SPDX-License-Identifier: Apache-2.0

package validate_test

import (
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/equilens/equilens/internal/data"
	"github.com/equilens/equilens/internal/data/validate"
	"github.com/equilens/equilens/internal/fin"
)

func makePricePoint(date string, closePx, adjClose float64) fin.PricePoint {
	return fin.PricePoint{
		Date:     fin.Date(date),
		Open:     closePx,
		High:     closePx * 1.01,
		Low:      closePx * 0.99,
		Close:    closePx,
		AdjClose: adjClose,
		Volume:   1000,
	}
}

func makeValidFundamentals() fin.Fundamentals {
	return fin.Fundamentals{
		Ticker:        "SYNTH",
		Currency:      "USD",
		SharesOut:     1_000_000,
		DilutedShares: 1_050_000,
		Inflation:     fin.InflationNominal,
		Periods: []fin.FinancialPeriod{
			{
				FiscalYear: 2024,
				Period: fin.Period{
					Start: time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC),
					End:   time.Date(2024, 12, 31, 0, 0, 0, 0, time.UTC),
					Kind:  "annual",
				},
				PeriodType:        fin.PeriodAnnual,
				Revenue:           50_000_000,
				EBITDA:            12_000_000,
				EBIT:              10_000_000,
				NetIncome:         7_500_000,
				DandA:             2_000_000,
				Cash:              5_000_000,
				Debt:              8_000_000,
				BookValueEquity:   20_000_000,
				DividendsPerShare: 0.50,
			},
		},
	}
}

func TestValidationResultSeverityContract(t *testing.T) {
	var res validate.ValidationResult
	if res.HasErrors() || res.Err() != nil {
		t.Fatalf("empty result should not have errors")
	}

	res.Add(validate.ValidationIssue{
		Code:     "WARN_CODE",
		Severity: fin.SeverityWarn,
		Source:   "SYNTH",
		Message:  "minor warning",
	})
	if res.HasErrors() {
		t.Fatalf("warn-only result must not report HasErrors() == true")
	}
	if res.Err() != nil {
		t.Fatalf("warn-only result Err() must be nil, got %v", res.Err())
	}
	if len(res.Warnings) != 1 || len(res.Issues) != 1 {
		t.Fatalf("expected 1 warning and 1 issue, got %d/%d", len(res.Warnings), len(res.Issues))
	}

	res.Add(validate.ValidationIssue{
		Code:     "ERR_CODE",
		Severity: fin.SeverityError,
		Source:   "SYNTH",
		Message:  "fatal error",
	})
	if !res.HasErrors() {
		t.Fatalf("expected HasErrors() == true after error issue")
	}
	if !errors.Is(res.Err(), data.ErrInvalidData) {
		t.Fatalf("expected Err() to wrap data.ErrInvalidData, got %v", res.Err())
	}
}

func TestValidatePricesDoesNotMutateInput(t *testing.T) {
	pts := []fin.PricePoint{
		makePricePoint("2025-01-03", 102, 102),
		makePricePoint("2025-01-02", 100, 100),
	}
	cfg := validate.DefaultConfig()
	_ = validate.ValidatePrices("SYNTH", pts, cfg)

	if pts[0].Date != "2025-01-03" || pts[1].Date != "2025-01-02" {
		t.Fatalf("ValidatePrices mutated caller slice order: %+v", pts)
	}
}

func TestCalendarPolicies(t *testing.T) {
	// 2025-01-01 is Wednesday (New Year's Day), 2025-01-02 is Thursday,
	// 2025-01-03 is Friday, 2025-01-04/05 is weekend, 2025-01-06 is Monday.
	ptsWithHolidayGap := []fin.PricePoint{
		makePricePoint("2024-12-31", 100, 100),
		makePricePoint("2025-01-02", 101, 101),
		makePricePoint("2025-01-03", 102, 102),
		makePricePoint("2025-01-06", 103, 103),
	}

	// Default Weekdays flags 2025-01-01 as missing, but does NOT flag weekend 01-04/05.
	res := validate.CheckPriceGaps("SYNTH", ptsWithHolidayGap, validate.PriceGapsConfig{
		Enabled:  true,
		Calendar: validate.CalendarConfig{Policy: validate.CalendarWeekdays},
	})
	if len(res.Issues) != 1 || res.Issues[0].Code != "PRICE_GAP" {
		t.Fatalf("expected 1 PRICE_GAP for 2025-01-01, got %+v", res.Issues)
	}

	// With Holidays configured, 2025-01-01 is not flagged.
	res = validate.CheckPriceGaps("SYNTH", ptsWithHolidayGap, validate.PriceGapsConfig{
		Enabled: true,
		Calendar: validate.CalendarConfig{
			Policy:   validate.CalendarWeekdays,
			Holidays: map[fin.Date]bool{"2025-01-01": true},
		},
	})
	if len(res.Issues) != 0 {
		t.Fatalf("expected 0 issues with holiday excluded, got %+v", res.Issues)
	}

	// CustomTradingDays: only flags dates in TradingDays.
	res = validate.CheckPriceGaps("SYNTH", ptsWithHolidayGap, validate.PriceGapsConfig{
		Enabled: true,
		Calendar: validate.CalendarConfig{
			Policy: validate.CalendarCustomTradingDays,
			TradingDays: map[fin.Date]bool{
				"2024-12-31": true,
				"2025-01-02": true,
				"2025-01-03": true,
				"2025-01-06": true,
			},
		},
	})
	if len(res.Issues) != 0 {
		t.Fatalf("expected 0 issues for CustomTradingDays matching dataset, got %+v", res.Issues)
	}

	// SkipGapCheck: skips missing date detection completely.
	res = validate.CheckPriceGaps("SYNTH", ptsWithHolidayGap, validate.PriceGapsConfig{
		Enabled:  true,
		Calendar: validate.CalendarConfig{Policy: validate.CalendarSkipGapCheck},
	})
	if len(res.Issues) != 0 {
		t.Fatalf("expected 0 issues for SkipGapCheck, got %+v", res.Issues)
	}
}

func TestReturnOutliers(t *testing.T) {
	// Build 15 trading days with ~1% daily moves and one 50% spike.
	var pts []fin.PricePoint
	base := time.Date(2025, 1, 2, 0, 0, 0, 0, time.UTC)
	px := 100.0
	for i := 0; i < 15; i++ {
		d := base.AddDate(0, 0, i).Format("2006-01-02")
		if i == 10 {
			px *= 1.50
		} else if i > 0 {
			px *= 1.005
		}
		pts = append(pts, makePricePoint(d, px, px))
	}

	res := validate.CheckReturnOutliers("SYNTH", pts, validate.ReturnOutliersConfig{
		Enabled:         true,
		ZScoreThreshold: 3.0,
		MinObservations: 10,
	})
	if len(res.Issues) != 1 || res.Issues[0].Code != "RETURN_OUTLIER" {
		t.Fatalf("expected 1 RETURN_OUTLIER, got %+v", res.Issues)
	}
	if res.Issues[0].Date != "2025-01-12" {
		t.Fatalf("expected outlier on 2025-01-12, got %s", res.Issues[0].Date)
	}
}

func TestSplitJumpsAndAdjCloseConsistency(t *testing.T) {
	// Case 1: Raw close drops 50% (2:1 split) while AdjClose stays continuous.
	ptsSplitAdjusted := []fin.PricePoint{
		makePricePoint("2025-01-02", 200, 100),
		makePricePoint("2025-01-03", 100, 100),
	}
	splitRes := validate.CheckSplitJumps("SYNTH", ptsSplitAdjusted, validate.DefaultConfig().SplitJumps)
	if len(splitRes.Issues) != 1 || splitRes.Issues[0].Code != "SPLIT_JUMP_RAW_CLOSE" {
		t.Fatalf("expected SPLIT_JUMP_RAW_CLOSE, got %+v", splitRes.Issues)
	}
	adjRes := validate.CheckAdjCloseConsistency("SYNTH", ptsSplitAdjusted, validate.DefaultConfig().AdjClose)
	if len(adjRes.Issues) != 0 {
		t.Fatalf("expected 0 adj_close divergence issues on valid split, got %+v", adjRes.Issues)
	}

	// Case 2: Both Close and AdjClose jump 2x (unadjusted split).
	ptsUnadjusted := []fin.PricePoint{
		makePricePoint("2025-01-02", 100, 100),
		makePricePoint("2025-01-03", 200, 200),
	}
	splitRes2 := validate.CheckSplitJumps("SYNTH", ptsUnadjusted, validate.DefaultConfig().SplitJumps)
	if len(splitRes2.Issues) != 1 || splitRes2.Issues[0].Code != "SPLIT_LIKE_JUMP" {
		t.Fatalf("expected SPLIT_LIKE_JUMP, got %+v", splitRes2.Issues)
	}

	// Case 3: AdjClose diverges from Close without a split jump.
	ptsDiverge := []fin.PricePoint{
		makePricePoint("2025-01-02", 100, 100),
		makePricePoint("2025-01-03", 101, 140),
	}
	adjRes2 := validate.CheckAdjCloseConsistency("SYNTH", ptsDiverge, validate.DefaultConfig().AdjClose)
	if len(adjRes2.Issues) != 1 || adjRes2.Issues[0].Code != "ADJ_CLOSE_DIVERGENCE" {
		t.Fatalf("expected ADJ_CLOSE_DIVERGENCE, got %+v", adjRes2.Issues)
	}
}

func TestFundamentalsSanityAndSeries(t *testing.T) {
	f := makeValidFundamentals()
	cfg := validate.DefaultConfig().Fundamentals

	clean := validate.CheckFundamentals("SYNTH", f, cfg)
	if len(clean.Issues) != 0 {
		t.Fatalf("expected clean fundamentals to have 0 issues, got %+v", clean.Issues)
	}

	// Introduce multiple anomalies without mutating original f.
	bad := makeValidFundamentals()
	bad.Periods = append([]fin.FinancialPeriod(nil), bad.Periods...)
	bad.Periods[0].Revenue = -100
	bad.Periods[0].Cash = -50
	bad.Periods[0].BookValueEquity = -10
	bad.DilutedShares = bad.SharesOut - 100

	res := validate.CheckFundamentals("SYNTH", bad, cfg)
	if !res.HasErrors() {
		t.Fatalf("expected HasErrors() == true for negative cash")
	}

	codes := make(map[string]bool)
	for _, iss := range res.Issues {
		codes[iss.Code] = true
	}
	for _, want := range []string{"NEGATIVE_REVENUE", "NEGATIVE_CASH", "NEGATIVE_BOOK_EQUITY", "DILUTED_SHARES_LT_BASIC"} {
		if !codes[want] {
			t.Errorf("missing expected issue code %s; got %+v", want, res.Issues)
		}
	}

	// Series checks: share count discontinuity + currency inconsistency.
	f2 := makeValidFundamentals()
	f2.Currency = "EUR"
	f2.SharesOut = 3_000_000
	f2.DilutedShares = 3_100_000

	seriesRes := validate.CheckFundamentalsSeries("SYNTH", []fin.Fundamentals{f, f2}, cfg)
	if !seriesRes.HasErrors() {
		t.Fatalf("expected error on currency inconsistency across series")
	}
	seriesCodes := make(map[string]bool)
	for _, iss := range seriesRes.Issues {
		seriesCodes[iss.Code] = true
	}
	if !seriesCodes["CURRENCY_INCONSISTENCY"] || !seriesCodes["SHARE_COUNT_DISCONTINUITY"] {
		t.Fatalf("expected CURRENCY_INCONSISTENCY and SHARE_COUNT_DISCONTINUITY, got %+v", seriesRes.Issues)
	}
}

func TestValidationConcurrentSafety(t *testing.T) {
	pts := []fin.PricePoint{
		makePricePoint("2025-01-02", 100, 100),
		makePricePoint("2025-01-03", 101, 101),
		makePricePoint("2025-01-06", 102, 102),
	}
	f := makeValidFundamentals()
	cfg := validate.DefaultConfig()

	var wg sync.WaitGroup
	for i := 0; i < 16; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			r1 := validate.ValidatePrices("SYNTH", pts, cfg)
			r2 := validate.ValidateFundamentals("SYNTH", f, cfg)
			if r1.HasErrors() || r2.HasErrors() {
				t.Errorf("unexpected errors in concurrent validation")
			}
		}()
	}
	wg.Wait()
}
