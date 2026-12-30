// Copyright 2026 doguhanniltextra
// SPDX-License-Identifier: Apache-2.0

package portfolio

import (
	"math"
	"testing"
)

func TestAnalyzeConcentration(t *testing.T) {
	// 10 equal stocks -> no warning.
	equal := make([]ConcentrationPosition, 10)
	for i := range equal {
		equal[i] = ConcentrationPosition{Ticker: string(rune('A' + i)), Weight: 0.1}
	}
	okRes, err := AnalyzeConcentration(equal)
	if err != nil {
		t.Fatal(err)
	}
	if okRes.Status != "ok" || len(okRes.Warnings) != 0 {
		t.Fatalf("expected ok with no warnings, got %+v", okRes)
	}

	// Single stock -> 100% critical.
	single, err := AnalyzeConcentration([]ConcentrationPosition{{Ticker: "ACME", Weight: 1}})
	if err != nil {
		t.Fatal(err)
	}
	if single.Status != "critical" || math.Abs(single.MaxWeight-1) > 1e-12 || len(single.Warnings) == 0 {
		t.Fatalf("expected critical single-stock warning, got %+v", single)
	}

	// 40% top stock -> warn.
	warnRes, err := AnalyzeConcentration([]ConcentrationPosition{
		{Ticker: "AAA", Weight: 0.4},
		{Ticker: "BBB", Weight: 0.3},
		{Ticker: "CCC", Weight: 0.3},
	})
	if err != nil {
		t.Fatal(err)
	}
	if warnRes.Status != "warn" || warnRes.TopTicker != "AAA" {
		t.Fatalf("expected warn for 40%% position, got %+v", warnRes)
	}
}
