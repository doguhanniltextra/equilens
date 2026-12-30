// Copyright 2026 doguhanniltextra
// SPDX-License-Identifier: Apache-2.0

package portfolio

import (
	"math"
	"testing"
)

func TestCalculatePnL(t *testing.T) {
	res, err := CalculatePnL("TRY", []PnLLotInput{
		{Ticker: "acme", Currency: "TRY", Quantity: 10, BuyPrice: 100, Commission: 10, CurrentPrice: 130},
		{Ticker: "ACME", Currency: "TRY", Quantity: 10, BuyPrice: 120, Commission: 10, CurrentPrice: 130},
		{Ticker: "BETA", Currency: "TRY", Quantity: 5, BuyPrice: 50, Commission: 0, CurrentPrice: 40},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Positions) != 2 {
		t.Fatalf("expected 2 positions, got %d", len(res.Positions))
	}
	acme := res.Positions[0]
	if acme.Ticker != "ACME" || acme.Quantity != 20 || acme.LotCount != 2 {
		t.Fatalf("unexpected ACME summary: %+v", acme)
	}
	if math.Abs(acme.TotalCost-2220) > 1e-9 || math.Abs(acme.AverageCost-111) > 1e-9 {
		t.Fatalf("unexpected ACME cost: %+v", acme)
	}
	if math.Abs(acme.MarketValue-2600) > 1e-9 || math.Abs(acme.PnL-380) > 1e-9 {
		t.Fatalf("unexpected ACME pnl: %+v", acme)
	}
	if math.Abs(res.TotalCost-2470) > 1e-9 || math.Abs(res.TotalMarketValue-2800) > 1e-9 || math.Abs(res.TotalPnL-330) > 1e-9 {
		t.Fatalf("unexpected portfolio total: %+v", res)
	}

	// Mixed currencies must be rejected.
	if _, err := CalculatePnL("TRY", []PnLLotInput{
		{Ticker: "ACME", Currency: "USD", Quantity: 1, BuyPrice: 10, CurrentPrice: 12},
	}); err == nil {
		t.Fatal("expected currency mismatch error")
	}

	// Zero cost must not divide by zero.
	freeRes, err := CalculatePnL("USD", []PnLLotInput{
		{Ticker: "FREE", Currency: "USD", Quantity: 1, BuyPrice: 0, CurrentPrice: 10},
	})
	if err != nil {
		t.Fatal(err)
	}
	if freeRes.Positions[0].PnLPct != nil || freeRes.TotalPnLPct != nil {
		t.Fatalf("expected nil pnl_pct for zero cost, got %+v", freeRes)
	}
}
