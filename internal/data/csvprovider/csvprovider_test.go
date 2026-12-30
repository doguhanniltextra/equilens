// Copyright 2026 doguhanniltextra
// SPDX-License-Identifier: Apache-2.0

package csvprovider_test

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/equilens/equilens/internal/data"
	"github.com/equilens/equilens/internal/data/csvprovider"
	"github.com/equilens/equilens/internal/fin"
)

var _ data.DataProvider = (*csvprovider.Provider)(nil)

func TestProviderFixturesAndRangeFiltering(t *testing.T) {
	t.Parallel()

	fixtures := filepath.Join("..", "..", "..", "testdata", "fixtures")
	p := csvprovider.New(csvprovider.Config{
		PricesFiles: map[string]string{
			"AAA": filepath.Join(fixtures, "aaa_prices.csv"),
		},
		BenchmarkFiles: map[string]string{
			"INDEX": filepath.Join(fixtures, "index_prices.csv"),
		},
		FundamentalsFiles: map[string]string{
			"ACME": filepath.Join(fixtures, "acme.json"),
		},
	})

	ctx := context.Background()
	from := time.Date(2026, 1, 5, 0, 0, 0, 0, time.UTC)
	to := time.Date(2026, 1, 7, 0, 0, 0, 0, time.UTC)

	prices, err := p.Prices(ctx, "aaa", from, to)
	if err != nil {
		t.Fatalf("Prices error: %v", err)
	}
	if len(prices) != 3 || prices[0].Date != "2026-01-05" || prices[2].Date != "2026-01-07" {
		t.Fatalf("unexpected filtered prices: %+v", prices)
	}

	bench, err := p.Benchmark(ctx, "INDEX", time.Time{}, time.Time{})
	if err != nil {
		t.Fatalf("Benchmark error: %v", err)
	}
	if len(bench) != 5 {
		t.Fatalf("expected 5 benchmark points, got %d", len(bench))
	}

	fund, err := p.Fundamentals(ctx, "ACME")
	if err != nil {
		t.Fatalf("Fundamentals error: %v", err)
	}
	if fund.Ticker != "ACME" || fund.Currency != "TRY" || len(fund.Periods) != 2 {
		t.Fatalf("unexpected fundamentals: %+v", fund)
	}

	// Invalid date range.
	if _, err := p.Prices(ctx, "AAA", to, from); !errors.Is(err, data.ErrInvalidDateRange) {
		t.Fatalf("expected ErrInvalidDateRange, got %v", err)
	}

	// Missing ticker.
	if _, err := p.Prices(ctx, "MISSING", from, to); !errors.Is(err, data.ErrNotFound) {
		t.Fatalf("expected ErrNotFound, got %v", err)
	}

	// Cancelled context.
	cctx, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := p.Prices(cctx, "AAA", from, to); !errors.Is(err, context.Canceled) {
		t.Fatalf("expected context.Canceled, got %v", err)
	}
}

func TestParsePricesCSVAndJSONParityAndErrors(t *testing.T) {
	t.Parallel()

	ctx := context.Background()

	// Unsorted CSV with reordered columns -> sorted chronologically.
	csvInput := "volume,date,close,adj_close,open,high,low\n" +
		"150,2026-01-05,12,12,11,13,10\n" +
		"100,2026-01-02,10,10,9,11,8\n"
	sCSV, err := csvprovider.ParsePricesCSV(ctx, strings.NewReader(csvInput))
	if err != nil {
		t.Fatalf("ParsePricesCSV error: %v", err)
	}
	if len(sCSV) != 2 || sCSV[0].Date != "2026-01-02" || sCSV[1].Date != "2026-01-05" {
		t.Fatalf("expected sorted prices, got %+v", sCSV)
	}

	jsonInput := `[
		{"date":"2026-01-05","open":11,"high":13,"low":10,"close":12,"adj_close":12,"volume":150},
		{"date":"2026-01-02","open":9,"high":11,"low":8,"close":10,"adj_close":10,"volume":100}
	]`
	sJSON, err := csvprovider.ParsePricesJSON(ctx, strings.NewReader(jsonInput))
	if err != nil {
		t.Fatalf("ParsePricesJSON error: %v", err)
	}
	if len(sJSON) != len(sCSV) || sJSON[0] != sCSV[0] || sJSON[1] != sCSV[1] {
		t.Fatalf("CSV/JSON price parity mismatch:\ncsv:  %+v\njson: %+v", sCSV, sJSON)
	}

	// Duplicate date rejected.
	dupCSV := "date,open,high,low,close,adj_close,volume\n2026-01-02,10,11,9,10,10,100\n2026-01-02,10,11,9,10,10,100\n"
	if _, err := csvprovider.ParsePricesCSV(ctx, strings.NewReader(dupCSV)); !errors.Is(err, data.ErrDuplicateRecord) {
		t.Fatalf("expected ErrDuplicateRecord, got %v", err)
	}

	// Missing required column rejected.
	missingCol := "date,open,high,low,close,volume\n2026-01-02,10,11,9,10,100\n"
	if _, err := csvprovider.ParsePricesCSV(ctx, strings.NewReader(missingCol)); !errors.Is(err, data.ErrInvalidData) {
		t.Fatalf("expected ErrInvalidData for missing column, got %v", err)
	}

	// Negative price / NaN / bad date rejected.
	for _, bad := range []string{
		"date,open,high,low,close,adj_close,volume\n2026-01-02,-1,11,9,10,10,100\n",
		"date,open,high,low,close,adj_close,volume\n2026-01-02,NaN,11,9,10,10,100\n",
		"date,open,high,low,close,adj_close,volume\n2026/01/02,10,11,9,10,10,100\n",
	} {
		if _, err := csvprovider.ParsePricesCSV(ctx, strings.NewReader(bad)); !errors.Is(err, data.ErrInvalidData) {
			t.Fatalf("expected ErrInvalidData for %q, got %v", bad, err)
		}
	}
}

func TestParseFundamentalsCSVAndValidation(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	csvFund := "ticker,currency,shares_out,diluted_shares,inflation,fiscal_year,start,end,period_type,revenue,ebitda,ebit,net_income,d_and_a,cap_ex,change_nwc,cash,debt,minority_interest,preferred_equity,book_value_equity,dividends_per_share\n" +
		"ACME,USD,1000,1050,nominal,2025,2025-01-01,2026-01-01,annual,500,100,80,60,20,25,5,50,100,0,0,300,1.5\n" +
		"ACME,USD,1000,1050,nominal,2024,2024-01-01,2025-01-01,annual,450,90,72,54,18,20,4,40,110,0,0,260,1.2\n"

	f, err := csvprovider.ParseFundamentalsCSV(ctx, strings.NewReader(csvFund))
	if err != nil {
		t.Fatalf("ParseFundamentalsCSV error: %v", err)
	}
	if f.Ticker != "ACME" || f.Inflation != fin.InflationNominal || len(f.Periods) != 2 || f.Periods[0].FiscalYear != 2024 {
		t.Fatalf("unexpected normalized fundamentals: %+v", f)
	}

	// Duplicate period rejected.
	dupFund := "ticker,currency,shares_out,diluted_shares,inflation,fiscal_year,start,end,period_type,revenue,ebitda,ebit,net_income,d_and_a,cap_ex,change_nwc,cash,debt,minority_interest,preferred_equity,book_value_equity,dividends_per_share\n" +
		"ACME,USD,1000,1050,nominal,2025,2025-01-01,2026-01-01,annual,500,100,80,60,20,25,5,50,100,0,0,300,1.5\n" +
		"ACME,USD,1000,1050,nominal,2025,2025-01-01,2026-01-01,annual,500,100,80,60,20,25,5,50,100,0,0,300,1.5\n"
	if _, err := csvprovider.ParseFundamentalsCSV(ctx, strings.NewReader(dupFund)); !errors.Is(err, data.ErrDuplicateRecord) {
		t.Fatalf("expected ErrDuplicateRecord for duplicate period, got %v", err)
	}
}
