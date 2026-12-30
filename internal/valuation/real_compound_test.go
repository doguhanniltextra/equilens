// Copyright 2026 doguhanniltextra
// SPDX-License-Identifier: Apache-2.0

package valuation

import (
	"math"
	"testing"
)

func TestCalculateRealReturns(t *testing.T) {
	nom := 0.40
	res, err := CalculateRealReturns(RealReturnInputs{
		NominalReturn: &nom,
		Benchmarks: []RealReturnBenchmark{
			{Label: "Inflation", Rate: 0.45},
			{Label: "Same", Rate: 0.40},
			{Label: "USD", Rate: 0.30},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Results) != 3 {
		t.Fatalf("expected 3 benchmark items, got %d", len(res.Results))
	}
	if res.Results[0].Status != "loss" || math.Abs(res.Results[0].RealReturn-((1.40/1.45)-1)) > 1e-12 {
		t.Fatalf("unexpected inflation result: %+v", res.Results[0])
	}
	if res.Results[1].Status != "flat" || res.Results[1].RealReturn != 0 {
		t.Fatalf("expected flat 0 real return, got %+v", res.Results[1])
	}
	if res.Results[2].Status != "gain" || math.Abs(res.Results[2].RealReturn-((1.40/1.30)-1)) > 1e-12 {
		t.Fatalf("unexpected USD result: %+v", res.Results[2])
	}

	if _, err := CalculateRealReturns(RealReturnInputs{NominalReturn: &nom, Benchmarks: []RealReturnBenchmark{{Label: "Bad", Rate: -1}}}); err == nil {
		t.Fatal("expected error for benchmark rate <= -1")
	}
}

func TestCalculateCompoundInterest(t *testing.T) {
	// 0% return must equal initial + monthly * 12 * years.
	flat, err := CalculateCompoundInterest(CompoundInputs{
		Currency:            "TRY",
		InitialAmount:       10000,
		MonthlyContribution: 1000,
		AnnualReturn:        0,
		Years:               5,
	})
	if err != nil {
		t.Fatal(err)
	}
	if flat.FinalBalance != 70000 || flat.TotalContributed != 70000 || flat.TotalEarnings != 0 {
		t.Fatalf("unexpected 0%% compound result: %+v", flat)
	}

	infl := 0.10
	grown, err := CalculateCompoundInterest(CompoundInputs{
		Currency:            "USD",
		InitialAmount:       1000,
		MonthlyContribution: 100,
		AnnualReturn:        0.12,
		Years:               10,
		InflationRate:       &infl,
	})
	if err != nil {
		t.Fatal(err)
	}
	if grown.FinalBalance <= grown.TotalContributed || grown.FinalRealBalance == nil || *grown.FinalRealBalance >= grown.FinalBalance {
		t.Fatalf("unexpected grown compound result: %+v", grown)
	}
	if _, err := CalculateCompoundInterest(CompoundInputs{Currency: "USD", InitialAmount: -1, Years: 5}); err == nil {
		t.Fatal("expected error for negative initial amount")
	}
	if _, err := CalculateCompoundInterest(CompoundInputs{Currency: "USD", InitialAmount: 100, Years: 0}); err == nil {
		t.Fatal("expected error for zero years")
	}
}
