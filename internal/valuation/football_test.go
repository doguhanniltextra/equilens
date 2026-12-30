// Copyright 2026 doguhanniltextra
// SPDX-License-Identifier: Apache-2.0

package valuation

import (
	"encoding/json"
	"math"
	"testing"

	"github.com/equilens/equilens/internal/fin"
)

func TestBuildFootballFieldPreservesOrderedMethodMetadata(t *testing.T) {
	low, base, high := 8.0, 12.0, 17.0
	assumptions := map[string]any{"wacc": .1, "terminal_growth": .02}
	warning := fin.Warning{Code: "basis_review", Message: "Check basis", Severity: fin.SeverityWarn}
	methods := []FootballFieldRange{
		{Method: "dcf", Status: "available", Low: &low, Base: &base, High: &high, RangeMeaning: "P10/P50/P90 scenario range", Currency: "USD", InflationBasis: fin.InflationNominal, ValuationDate: "2025-12-31", Provenance: "run-001", Assumptions: assumptions, Warnings: []fin.Warning{warning}},
		{Method: "peers", Status: "unavailable", Currency: "USD", Provenance: "peer set unavailable"},
		{Method: "residual_income", Status: "error", Currency: "USD", Provenance: "input validation failed", Warnings: []fin.Warning{warning}},
	}
	market := &MarketQuote{Price: 10, Currency: "USD", Date: "2025-12-31"}
	field, err := BuildFootballField(methods, market)
	if err != nil {
		t.Fatal(err)
	}
	if len(field.Methods) != 3 || field.Methods[0].Method != "dcf" || field.Methods[1].Method != "peers" || field.Methods[2].Method != "residual_income" {
		t.Fatalf("method order changed: %+v", field.Methods)
	}
	if field.Methods[0].RangeMeaning != "P10/P50/P90 scenario range" || field.Methods[0].Provenance != "run-001" || field.Methods[0].Assumptions["wacc"] != .1 || len(field.Methods[0].Warnings) != 1 {
		t.Fatalf("metadata lost: %+v", field.Methods[0])
	}
	if field.Methods[0].MarketComparison == nil || field.Methods[0].MarketComparison.Status != "comparable" || math.Abs(field.Methods[0].MarketComparison.Upside-.2) > 1e-12 {
		t.Fatalf("market comparison: %+v", field.Methods[0].MarketComparison)
	}
	if field.Methods[1].Base != nil || field.Methods[1].MarketComparison != nil || field.Methods[2].Low != nil {
		t.Fatalf("missing/error methods must remain nil-valued: %+v", field.Methods)
	}
	assumptions["wacc"] = .2
	if field.Methods[0].Assumptions["wacc"] != .1 {
		t.Fatal("output assumptions alias caller map")
	}
	b, err := json.Marshal(field)
	if err != nil {
		t.Fatal(err)
	}
	var roundTrip FootballField
	if err = json.Unmarshal(b, &roundTrip); err != nil {
		t.Fatal(err)
	}
	if len(roundTrip.Methods) != len(field.Methods) || roundTrip.Methods[0].MarketComparison.Status != "comparable" || roundTrip.Methods[1].Status != "unavailable" {
		t.Fatalf("renderer-neutral JSON round trip failed: %+v", roundTrip)
	}
}

func TestFootballFieldMarketIncompatibilityIsVisible(t *testing.T) {
	low, base, high := 10.0, 12.0, 14.0
	makeMethod := func(currency fin.Currency, date fin.Date) FootballFieldRange {
		return FootballFieldRange{Method: "model", Status: "available", Low: &low, Base: &base, High: &high, RangeMeaning: "sensitivity interval", Currency: currency, ValuationDate: date}
	}
	tests := []struct {
		name   string
		method FootballFieldRange
		market MarketQuote
		status string
	}{
		{"currency", makeMethod("EUR", "2025-12-31"), MarketQuote{Price: 10, Currency: "USD", Date: "2025-12-31"}, "currency_mismatch"},
		{"date", makeMethod("USD", "2025-12-30"), MarketQuote{Price: 10, Currency: "USD", Date: "2025-12-31"}, "date_mismatch"},
		{"zero quote", makeMethod("USD", "2025-12-31"), MarketQuote{Price: 0, Currency: "USD", Date: "2025-12-31"}, "zero_market_price"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := BuildFootballField([]FootballFieldRange{tc.method}, &tc.market)
			if err != nil {
				t.Fatal(err)
			}
			if got.Methods[0].MarketComparison.Status != tc.status {
				t.Fatalf("got %+v, want %s", got.Methods[0].MarketComparison, tc.status)
			}
		})
	}
}

func TestFootballFieldRejectsInvalidModelsAndQuotes(t *testing.T) {
	low, base, high := 10.0, 12.0, 14.0
	valid := FootballFieldRange{Method: "model", Status: "available", Low: &low, Base: &base, High: &high, RangeMeaning: "sensitivity", Currency: "USD", ValuationDate: "2025-12-31"}
	badWarn := fin.Warning{Code: "", Message: "missing code", Severity: fin.SeverityWarn}
	badAssumptions := map[string]any{"not_json": func() {}}
	tests := []struct {
		name    string
		methods []FootballFieldRange
		market  *MarketQuote
	}{
		{"no methods", nil, nil},
		{"duplicate normalized method", []FootballFieldRange{valid, {Method: " model ", Status: "unavailable", Currency: "USD"}}, nil},
		{"invalid status", []FootballFieldRange{{Method: "x", Status: "missing", Currency: "USD"}}, nil},
		{"no range meaning", []FootballFieldRange{{Method: "x", Status: "available", Low: &low, Base: &base, High: &high, Currency: "USD"}}, nil},
		{"partial range", []FootballFieldRange{{Method: "x", Status: "available", Low: &low, Base: &base, Currency: "USD", RangeMeaning: "range"}}, nil},
		{"unordered range", []FootballFieldRange{{Method: "x", Status: "available", Low: &base, Base: &low, High: &high, Currency: "USD", RangeMeaning: "range"}}, nil},
		{"numeric placeholder", []FootballFieldRange{{Method: "x", Status: "unavailable", Base: &base, Currency: "USD"}}, nil},
		{"bad warning", []FootballFieldRange{{Method: "x", Status: "unavailable", Currency: "USD", Warnings: []fin.Warning{badWarn}}}, nil},
		{"non-json assumptions", []FootballFieldRange{{Method: "x", Status: "unavailable", Currency: "USD", Assumptions: badAssumptions}}, nil},
		{"bad market price", []FootballFieldRange{valid}, &MarketQuote{Price: math.NaN(), Currency: "USD", Date: "2025-12-31"}},
		{"bad market date", []FootballFieldRange{valid}, &MarketQuote{Price: 10, Currency: "USD", Date: "not-a-date"}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := BuildFootballField(tc.methods, tc.market); err == nil {
				t.Fatal("expected validation error")
			}
		})
	}
}
