// Copyright 2026 doguhanniltextra
// SPDX-License-Identifier: Apache-2.0

package valuation

import (
	"math"
	"testing"
)

func TestCalculateSimpleMultiples(t *testing.T) {
	price := 100.0
	eps := 10.0
	bvps := 50.0
	negEPS := -5.0

	res, err := CalculateSimpleMultiples(SimpleMultiplesInputs{
		Currency:     "TRY",
		Ticker:       "ACME",
		CurrentPrice: &price,
		EPS:          &eps,
		BVPS:         &bvps,
		PEPeers: []SimpleMultiplePeerInput{
			{Label: "P1", Currency: "TRY", Multiple: 12},
			{Label: "P2", Currency: "TRY", Multiple: 16},
			{Label: "BAD", Currency: "TRY", Multiple: -4},
			{Label: "FX", Currency: "USD", Multiple: 20},
		},
		PBPeers: []SimpleMultiplePeerInput{
			{Label: "SEC", Multiple: 2},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Rows) != 2 {
		t.Fatalf("expected 2 rows, got %d", len(res.Rows))
	}
	pe := res.Rows[0]
	if pe.Status != "ok" || pe.UsedPeerCount != 2 || len(pe.ExcludedPeers) != 2 {
		t.Fatalf("unexpected P/E row: %+v", pe)
	}
	if pe.PeerMedian == nil || math.Abs(*pe.PeerMedian-14) > 1e-12 {
		t.Fatalf("expected P/E median 14, got %+v", pe.PeerMedian)
	}
	if pe.ImpliedPerShare == nil || math.Abs(*pe.ImpliedPerShare-140) > 1e-12 {
		t.Fatalf("expected implied 140, got %+v", pe.ImpliedPerShare)
	}
	if pe.Assessment != "cheaper" {
		t.Fatalf("expected cheaper, got %q", pe.Assessment)
	}

	negRes, err := CalculateSimpleMultiples(SimpleMultiplesInputs{
		Currency: "TRY",
		EPS:      &negEPS,
		PEPeers:  []SimpleMultiplePeerInput{{Label: "P1", Multiple: 10}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if negRes.Rows[0].Status != "not_applicable" {
		t.Fatalf("expected negative EPS to be not_applicable, got %+v", negRes.Rows[0])
	}
}

func TestCalculateDividendIncome(t *testing.T) {
	reqRet := 0.12
	res, err := CalculateDividendIncome(DividendIncomeInputs{
		Currency:         "TRY",
		Shares:           1000,
		CurrentPrice:     50,
		DividendPerShare: 2.5,
		GrowthRate:       0.10,
		TaxRate:          0.10,
		Years:            5,
		RequiredReturn:   &reqRet,
	})
	if err != nil {
		t.Fatal(err)
	}
	if math.Abs(res.DividendYield-0.05) > 1e-12 {
		t.Fatalf("yield=%v want 0.05", res.DividendYield)
	}
	if len(res.Schedule) != 5 {
		t.Fatalf("expected 5 years, got %d", len(res.Schedule))
	}
	if math.Abs(res.Schedule[0].GrossIncome-2500) > 1e-9 || math.Abs(res.Schedule[0].NetIncome-2250) > 1e-9 {
		t.Fatalf("year 1 income unexpected: %+v", res.Schedule[0])
	}
	if res.DDMPerShare == nil || math.Abs(*res.DDMPerShare-(2.5*1.10/0.02)) > 1e-9 {
		t.Fatalf("ddm unexpected: %v", res.DDMPerShare)
	}

	flat, err := CalculateDividendIncome(DividendIncomeInputs{
		Currency:         "USD",
		Shares:           100,
		CurrentPrice:     20,
		DividendPerShare: 1,
		GrowthRate:       0,
		TaxRate:          0,
		Years:            3,
	})
	if err != nil {
		t.Fatal(err)
	}
	if flat.TotalGross != flat.TotalNet || flat.TotalGross != 300 || flat.Schedule[0].GrossIncome != flat.Schedule[2].GrossIncome {
		t.Fatalf("expected flat tax-free dividend schedule, got %+v", flat)
	}

	if _, err := CalculateDividendIncome(DividendIncomeInputs{Currency: "USD", Shares: 10, CurrentPrice: 0, DividendPerShare: 1}); err == nil {
		t.Fatal("expected error for zero price")
	}
	if _, err := CalculateDividendIncome(DividendIncomeInputs{Currency: "USD", Shares: 10, CurrentPrice: 10, DividendPerShare: -1}); err == nil {
		t.Fatal("expected error for negative dividend")
	}
}
