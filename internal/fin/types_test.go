// Copyright 2026 doguhanniltextra
// SPDX-License-Identifier: Apache-2.0

package fin

import (
	"encoding/json"
	"math"
	"reflect"
	"testing"
	"time"
)

func TestMoneyJSONRoundTripAndValidation(t *testing.T) {
	in := Money{Amount: 123.45, Currency: Currency("USD")}
	data, err := json.Marshal(in)
	if err != nil {
		t.Fatal(err)
	}
	var got Money
	if err := json.Unmarshal(data, &got); err != nil {
		t.Fatal(err)
	}
	if got != in {
		t.Fatalf("round trip = %#v, want %#v", got, in)
	}
	if err := got.Validate(); err != nil {
		t.Fatal(err)
	}
	if (Money{Amount: math.NaN(), Currency: "USD"}).Validate() == nil {
		t.Fatal("NaN amount accepted")
	}
	if (Money{Amount: 1, Currency: "usd"}).Validate() == nil {
		t.Fatal("lowercase currency accepted")
	}
}

func TestRatePeriodAndFiniteValidation(t *testing.T) {
	if err := (Rate{Value: .12, Period: RatePeriodAnnual}).Validate(); err != nil {
		t.Fatal(err)
	}
	if err := (Rate{Value: .12, Period: RatePeriodMonthly}).Validate(); err != nil {
		t.Fatal(err)
	}
	for _, value := range []float64{math.NaN(), math.Inf(1), math.Inf(-1)} {
		if (Rate{Value: value, Period: RatePeriodAnnual}).Validate() == nil {
			t.Fatalf("accepted %v", value)
		}
	}
	if (Rate{Value: .12}).Validate() == nil {
		t.Fatal("missing period accepted")
	}
}

func TestPeriodHalfOpenValidationAndStableKey(t *testing.T) {
	start := time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC)
	end := time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC)
	p := Period{Start: start, End: end, Kind: "fiscal_year"}
	if err := p.Validate(); err != nil {
		t.Fatal(err)
	}
	if p.Key() != "2024-01-01T00:00:00Z/2025-01-01T00:00:00Z/fiscal_year" {
		t.Fatalf("unexpected key %q", p.Key())
	}
	if (Period{Start: end, End: start}).Validate() == nil {
		t.Fatal("reversed period accepted")
	}
}

func TestPriceSeriesCopiesSortsAndRejectsDuplicates(t *testing.T) {
	day1 := Date("2024-01-02")
	day2 := Date("2024-01-03")
	a := PricePoint{Date: day1, Open: 1, High: 2, Low: 1, Close: 2, AdjClose: 1.8, Volume: 10}
	b := a
	b.Date = day2
	input := []PricePoint{b, a}
	series, err := NewPriceSeries(input)
	if err != nil {
		t.Fatal(err)
	}
	input[0].Close = 999
	got := []PricePoint(series)
	if len(got) != 2 || got[0].Date != day1 || got[0].Close != 2 {
		t.Fatalf("series did not copy/sort: %#v", got)
	}
	if _, err := NewPriceSeries([]PricePoint{a, a}); err == nil {
		t.Fatal("duplicate date accepted")
	}
	if (PricePoint{Date: "2024-02-30"}).Validate() == nil {
		t.Fatal("invalid calendar date accepted")
	}
	data, err := json.Marshal(a)
	if err != nil {
		t.Fatal(err)
	}
	var decoded PricePoint
	if err := json.Unmarshal(data, &decoded); err != nil {
		t.Fatal(err)
	}
	if decoded != a {
		t.Fatalf("price point round trip = %#v, want %#v", decoded, a)
	}
}

func TestFundamentalsNormalizesAndRejectsDuplicateIntervals(t *testing.T) {
	period1 := FinancialPeriod{FiscalYear: 2024, Period: Period{Start: utc(2023, 1, 1), End: utc(2024, 1, 1)}, PeriodType: PeriodAnnual, Revenue: 10}
	period2 := FinancialPeriod{FiscalYear: 2023, Period: Period{Start: utc(2022, 1, 1), End: utc(2023, 1, 1)}, PeriodType: PeriodAnnual, Revenue: 8}
	f := Fundamentals{Ticker: "ABC", Currency: "USD", Periods: []FinancialPeriod{period1, period2}, SharesOut: 100, DilutedShares: 105, Inflation: InflationNominal}
	normalized, err := f.Normalize()
	if err != nil {
		t.Fatal(err)
	}
	if normalized.Periods[0].FiscalYear != 2023 || f.Periods[0].FiscalYear != 2024 {
		t.Fatalf("normalization failed or mutated input: %#v", normalized.Periods)
	}
	if err := normalized.Validate(); err != nil {
		t.Fatal(err)
	}
	duplicate := f
	duplicate.Periods = []FinancialPeriod{period1, period1}
	if _, err := duplicate.Normalize(); err == nil {
		t.Fatal("duplicate interval accepted")
	}
}

func TestInflationAndSeverityRejectUnknownJSONValues(t *testing.T) {
	for _, input := range []string{`"unknown"`, `""`} {
		var basis InflationBasis
		if err := json.Unmarshal([]byte(input), &basis); err == nil {
			t.Fatalf("accepted inflation basis %s", input)
		}
	}
	var severity Severity
	if err := json.Unmarshal([]byte(`"fatal"`), &severity); err == nil {
		t.Fatal("accepted unsupported severity")
	}
	for _, value := range []Severity{SeverityInfo, SeverityWarn, SeverityError} {
		data, err := json.Marshal(value)
		if err != nil {
			t.Fatal(err)
		}
		var got Severity
		if err := json.Unmarshal(data, &got); err != nil {
			t.Fatal(err)
		}
		if got != value {
			t.Fatalf("got %q, want %q", got, value)
		}
	}
}

func TestPositionAndWarningValidation(t *testing.T) {
	weight := .25
	position := Position{AssetID: "ACME", Quantity: -10, Weight: &weight, Currency: "USD"}
	if err := position.Validate(); err != nil {
		t.Fatal(err)
	}
	if err := (Warning{Code: "DATA_GAP", Message: "missing day", Severity: SeverityWarn}).Validate(); err != nil {
		t.Fatal(err)
	}
	if err := (Warning{Code: "DATA_GAP", Message: "missing day"}).Validate(); err == nil {
		t.Fatal("zero severity accepted")
	}
}

func TestFinancialPeriodJSONRoundTripPreservesFields(t *testing.T) {
	in := FinancialPeriod{FiscalYear: 2025, Period: Period{Start: utc(2024, 4, 1), End: utc(2025, 4, 1), Kind: "fiscal_year"}, PeriodType: PeriodAnnual, Revenue: 100, EBITDA: 20, EBIT: 15, NetIncome: 10, DandA: 4, CapEx: 5, ChangeNWC: -2, Cash: 12, Debt: 8, MinorityInterest: 1, PreferredEquity: 2, BookValueEquity: 30, DividendsPerShare: 1.5}
	data, err := json.Marshal(in)
	if err != nil {
		t.Fatal(err)
	}
	var got FinancialPeriod
	if err := json.Unmarshal(data, &got); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, in) {
		t.Fatalf("round trip mismatch:\n got %#v\nwant %#v", got, in)
	}
}

func utc(year int, month time.Month, day int) time.Time {
	return time.Date(year, month, day, 0, 0, 0, 0, time.UTC)
}
