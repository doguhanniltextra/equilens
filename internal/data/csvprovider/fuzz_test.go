// Copyright 2026 doguhanniltextra
// SPDX-License-Identifier: Apache-2.0

package csvprovider_test

import (
	"context"
	"strings"
	"testing"

	"github.com/equilens/equilens/internal/data/csvprovider"
)

func FuzzParsePricesCSV(f *testing.F) {
	f.Add("date,open,high,low,close,adj_close,volume\n2026-01-02,9,11,8,10,10,100\n")
	f.Add("date,close\nnot-a-date,NaN\n")
	f.Fuzz(func(t *testing.T, input string) {
		if len(input) > 1<<20 {
			t.Skip()
		}
		_, _ = csvprovider.ParsePricesCSV(context.Background(), strings.NewReader(input))
	})
}

func FuzzParseFundamentalsCSV(f *testing.F) {
	f.Add("ticker,currency,period,end_date,revenue,ebit,net_income\nACME,USD,FY,2025-12-31,100,10,5\n")
	f.Add("ticker,period\n")
	f.Fuzz(func(t *testing.T, input string) {
		if len(input) > 1<<20 {
			t.Skip()
		}
		_, _ = csvprovider.ParseFundamentalsCSV(context.Background(), strings.NewReader(input))
	})
}

func FuzzParseFundamentalsJSON(f *testing.F) {
	f.Add(`{"ticker":"ACME","currency":"USD","periods":[]}`)
	f.Add("[")
	f.Fuzz(func(t *testing.T, input string) {
		if len(input) > 1<<20 {
			t.Skip()
		}
		_, _ = csvprovider.ParseFundamentalsJSON(context.Background(), strings.NewReader(input))
	})
}
