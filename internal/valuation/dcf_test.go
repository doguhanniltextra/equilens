// Copyright 2026 doguhanniltextra
// SPDX-License-Identifier: Apache-2.0

package valuation

import (
	"math"
	"testing"

	"github.com/equilens/equilens/internal/config"
	"github.com/equilens/equilens/internal/fin"
)

func TestCalculateDCFClosedFormGordonAndBridge(t *testing.T) {
	cfg := config.DCFConfig{
		ForecastYears: 2,
		Drivers:       config.DriversConfig{RevenueGrowth: config.DriverSpec{Values: []float64{.1, .1}}, EBITMargin: scalar(.2), CapexToSales: scalar(.05), NWCToSales: scalar(.1), DAToSales: scalar(.02)},
		Terminal:      config.TerminalConfig{Method: config.TerminalGordon, Growth: .03},
	}
	got, err := CalculateDCF(DCFInputs{Config: cfg, CashFlow: CashFlowFCFF, Currency: "USD", BaseRevenue: 1000, TaxRate: .25, DiscountRate: .1, Debt: 10, Cash: 2, MinorityInterest: 3, PreferredEquity: 4, NonOperatingAssets: 5, DilutedShares: 2})
	if err != nil {
		t.Fatal(err)
	}
	// FCFFs are 122 and 134.2; TV = 134.2*1.03/(.10-.03).
	wantTV := 134.2 * 1.03 / .07
	wantEV := 122/1.1 + 134.2/(1.1*1.1) + wantTV/(1.1*1.1)
	wantEquity := wantEV - 10 - 3 - 4 + 2 + 5
	if math.Abs(got.Forecast[0].FCFF-122) > 1e-10 || math.Abs(got.Forecast[1].FCFF-134.2) > 1e-10 {
		t.Fatalf("FCFF forecast: %+v", got.Forecast)
	}
	if math.Abs(got.TerminalValue-wantTV) > 1e-9 || math.Abs(got.Valuation.EnterpriseValue-wantEV) > 1e-9 || math.Abs(got.Valuation.EquityValue-wantEquity) > 1e-9 || math.Abs(got.Valuation.PerShare-wantEquity/2) > 1e-9 {
		t.Fatalf("valuation: %+v", got)
	}
	terminalIndex := -1
	for i, step := range got.Valuation.Trace {
		if step.Name == "terminal_value" {
			terminalIndex = i
		}
	}
	if terminalIndex < 0 || terminalIndex+2 >= len(got.Valuation.Trace) || got.Valuation.Trace[terminalIndex+2].Name != "present_value_of_terminal" {
		t.Fatalf("trace order: %+v", got.Valuation.Trace)
	}
}

func TestInternalTraceFreeDCFMatchesPublicValuation(t *testing.T) {
	in := testDCFInputs()
	in.Config.Terminal.Method = config.TerminalBoth
	in.Config.Terminal.ExitMultiple = 7
	public, err := CalculateDCF(in)
	if err != nil {
		t.Fatal(err)
	}
	fast, err := calculateDCF(in, false)
	if err != nil {
		t.Fatal(err)
	}
	if public.Valuation.PerShare != fast.Valuation.PerShare || public.Valuation.EquityValue != fast.Valuation.EquityValue || public.TerminalValue != fast.TerminalValue {
		t.Fatalf("trace-free path changed valuation: public=%+v fast=%+v", public, fast)
	}
	if len(public.Valuation.Trace) == 0 || public.Alternative == nil || len(public.Alternative.Result.Trace) == 0 {
		t.Fatal("public calculation lost audit traces")
	}
	if len(fast.Valuation.Trace) != 0 || fast.Alternative == nil || len(fast.Alternative.Result.Trace) != 0 {
		t.Fatalf("internal summary path retained trace allocations: %+v", fast)
	}
}

func TestCalculateDCFMidYearFadeAndExitMultiple(t *testing.T) {
	cfg := config.DCFConfig{ForecastYears: 1, FadeYears: 1, MidYearConvention: true, Drivers: config.DriversConfig{RevenueGrowth: scalar(.2), EBITMargin: scalar(.2), CapexToSales: scalar(0), NWCToSales: scalar(0)}, Terminal: config.TerminalConfig{Method: config.TerminalExitMultiple, ExitMultiple: 5}}
	got, err := CalculateDCF(DCFInputs{Config: cfg, CashFlow: CashFlowFCFF, Currency: "USD", BaseRevenue: 100, TaxRate: 0, DiscountRate: .1, DilutedShares: 1})
	if err != nil {
		t.Fatal(err)
	}
	if got.Forecast[0].RevenueGrowth != .2 || got.Forecast[1].RevenueGrowth != 0 {
		t.Fatalf("growth fade: %+v", got.Forecast)
	}
	if got.Forecast[0].DiscountExponent != .5 || got.Forecast[1].DiscountExponent != 1.5 {
		t.Fatalf("mid-year exponents: %+v", got.Forecast)
	}
	foundExponent := false
	for _, step := range got.Valuation.Trace {
		if step.Name == "terminal_discount_exponent" && step.Value == 1.5 {
			foundExponent = true
		}
	}
	if !foundExponent {
		t.Fatalf("terminal exponent missing from trace: %+v", got.Valuation.Trace)
	}
}

func TestCalculateDFCFFeGordon(t *testing.T) {
	cfg := config.DCFConfig{ForecastYears: 1, Drivers: config.DriversConfig{RevenueGrowth: scalar(0), EBITMargin: scalar(.2), CapexToSales: scalar(0), NWCToSales: scalar(0)}, Terminal: config.TerminalConfig{Method: config.TerminalGordon, Growth: 0}}
	got, err := CalculateDCF(DCFInputs{Config: cfg, CashFlow: CashFlowFCFE, Currency: "USD", BaseRevenue: 100, TaxRate: .25, CostOfEquity: .1, Interest: []float64{2}, NetBorrowing: []float64{3}, DilutedShares: 2})
	if err != nil {
		t.Fatal(err)
	}
	if got.Forecast[0].FCFE != 16.5 || got.Valuation.EnterpriseValue != 0 || math.Abs(got.Valuation.EquityValue-165) > 1e-10 || math.Abs(got.Valuation.PerShare-82.5) > 1e-10 {
		t.Fatalf("FCFE valuation: %+v", got)
	}
}

func TestCalculateDCFBothAndWarnings(t *testing.T) {
	gdp, roic, reinvest := .02, .1, .1
	cfg := config.DCFConfig{ForecastYears: 1, Drivers: config.DriversConfig{RevenueGrowth: scalar(.1), EBITMargin: scalar(.2), CapexToSales: scalar(.02), NWCToSales: scalar(.05), DAToSales: scalar(.01)}, Terminal: config.TerminalConfig{Method: config.TerminalBoth, Growth: .04, ExitMultiple: 8}}
	got, err := CalculateDCF(DCFInputs{Config: cfg, CashFlow: CashFlowFCFF, Currency: "USD", BaseRevenue: 100, TaxRate: .2, DiscountRate: .1, DilutedShares: 10, LongRunGDPGrowth: &gdp, ROIC: &roic, ReinvestmentRate: &reinvest})
	if err != nil {
		t.Fatal(err)
	}
	if got.Alternative == nil || got.Alternative.Method != "exit_multiple" {
		t.Fatalf("alternative missing: %+v", got)
	}
	if len(got.Valuation.Warnings) < 2 || got.Valuation.Warnings[0].Severity != fin.SeverityWarn {
		t.Fatalf("warnings: %+v", got.Valuation.Warnings)
	}
}

func TestCalculateDCFRejectsInvalidInputs(t *testing.T) {
	base := DCFInputs{Config: config.DCFConfig{ForecastYears: 1, Drivers: config.DriversConfig{RevenueGrowth: scalar(0), EBITMargin: scalar(.2), CapexToSales: scalar(0), NWCToSales: scalar(0)}, Terminal: config.TerminalConfig{Method: config.TerminalGordon, Growth: .1}}, CashFlow: CashFlowFCFF, Currency: "USD", BaseRevenue: 100, DiscountRate: .1, DilutedShares: 1}
	if _, err := CalculateDCF(base); err == nil {
		t.Fatal("expected WACC <= g failure")
	}
	base.Config.Terminal.Growth = 0
	base.DilutedShares = 0
	if _, err := CalculateDCF(base); err == nil {
		t.Fatal("expected invalid share count")
	}
	base.DilutedShares = 1
	base.Config.Drivers.RevenueGrowth = config.DriverSpec{Values: []float64{0, 0}}
	if _, err := CalculateDCF(base); err == nil {
		t.Fatal("expected driver length error")
	}
	base.Config.Drivers.RevenueGrowth = scalar(0)
	base.BaseRevenue = math.Inf(1)
	if _, err := CalculateDCF(base); err == nil {
		t.Fatal("expected non-finite input error")
	}
	base.BaseRevenue = 100
	base.CashFlow = CashFlowFCFE
	base.Config.Terminal.Method = config.TerminalExitMultiple
	if _, err := CalculateDCF(base); err == nil {
		t.Fatal("expected unsupported FCFE exit multiple error")
	}
	base.CashFlow = CashFlowFCFF
	if _, err := CalculateDCF(base); err == nil {
		t.Fatal("expected exit multiple validation error")
	}
}

func scalar(value float64) config.DriverSpec { return config.DriverSpec{Constant: &value} }

func TestCalculateMarginOfSafety(t *testing.T) {
	t.Run("undervalued", func(t *testing.T) {
		got, err := CalculateMarginOfSafety(120, 100, "USD")
		if err != nil {
			t.Fatal(err)
		}
		if got.Status != MarginOfSafetyUndervalued {
			t.Fatalf("status=%q want %q", got.Status, MarginOfSafetyUndervalued)
		}
		if math.Abs(got.UpsidePct-0.20) > 1e-12 {
			t.Fatalf("upside=%v want 0.20", got.UpsidePct)
		}
		if got.MarginOfSafetyPct == nil || math.Abs(*got.MarginOfSafetyPct-(20.0/120.0)) > 1e-12 {
			t.Fatalf("margin_of_safety=%v want %v", got.MarginOfSafetyPct, 20.0/120.0)
		}
	})

	t.Run("equal price is zero and fair", func(t *testing.T) {
		got, err := CalculateMarginOfSafety(100, 100, "TRY")
		if err != nil {
			t.Fatal(err)
		}
		if got.Status != MarginOfSafetyFair {
			t.Fatalf("status=%q want %q", got.Status, MarginOfSafetyFair)
		}
		if got.UpsidePct != 0 || got.MarginOfSafetyPct == nil || *got.MarginOfSafetyPct != 0 {
			t.Fatalf("expected zero ratios, got %+v", got)
		}
	})

	t.Run("overvalued", func(t *testing.T) {
		got, err := CalculateMarginOfSafety(80, 100, "USD")
		if err != nil {
			t.Fatal(err)
		}
		if got.Status != MarginOfSafetyOvervalued {
			t.Fatalf("status=%q want %q", got.Status, MarginOfSafetyOvervalued)
		}
		if math.Abs(got.UpsidePct-(-0.20)) > 1e-12 {
			t.Fatalf("upside=%v want -0.20", got.UpsidePct)
		}
		if got.MarginOfSafetyPct == nil || math.Abs(*got.MarginOfSafetyPct-(-0.25)) > 1e-12 {
			t.Fatalf("margin_of_safety=%v want -0.25", got.MarginOfSafetyPct)
		}
	})

	t.Run("non-positive fair value omits mos pct", func(t *testing.T) {
		got, err := CalculateMarginOfSafety(0, 50, "USD")
		if err != nil {
			t.Fatal(err)
		}
		if got.Status != MarginOfSafetyOvervalued || got.MarginOfSafetyPct != nil || got.UpsidePct != -1 {
			t.Fatalf("unexpected non-positive fair value result: %+v", got)
		}
	})

	t.Run("invalid current price rejected", func(t *testing.T) {
		for _, price := range []float64{0, -10, math.NaN(), math.Inf(1), math.Inf(-1)} {
			if _, err := CalculateMarginOfSafety(100, price, "USD"); err == nil {
				t.Fatalf("expected error for current price %v", price)
			}
		}
	})
}

func TestCalculateDCFWithOptionalCurrentPrice(t *testing.T) {
	in := testDCFInputs()
	withoutPrice, err := CalculateDCF(in)
	if err != nil {
		t.Fatal(err)
	}
	if withoutPrice.MarginOfSafety != nil {
		t.Fatalf("expected nil margin of safety when current price omitted, got %+v", withoutPrice.MarginOfSafety)
	}

	price := withoutPrice.Valuation.PerShare * 0.8
	in.CurrentPrice = &price
	withPrice, err := CalculateDCF(in)
	if err != nil {
		t.Fatal(err)
	}
	if withPrice.MarginOfSafety == nil || withPrice.MarginOfSafety.Status != MarginOfSafetyUndervalued {
		t.Fatalf("expected undervalued margin of safety, got %+v", withPrice.MarginOfSafety)
	}
	if math.Abs(withPrice.MarginOfSafety.UpsidePct-0.25) > 1e-12 {
		t.Fatalf("upside=%v want 0.25", withPrice.MarginOfSafety.UpsidePct)
	}
	if withPrice.MarginOfSafety.MarginOfSafetyPct == nil || math.Abs(*withPrice.MarginOfSafety.MarginOfSafetyPct-0.20) > 1e-12 {
		t.Fatalf("mos=%v want 0.20", withPrice.MarginOfSafety.MarginOfSafetyPct)
	}
	if withPrice.Valuation.PerShare != withoutPrice.Valuation.PerShare {
		t.Fatalf("current price must not change DCF per-share value")
	}

	badPrice := -5.0
	in.CurrentPrice = &badPrice
	if _, err := CalculateDCF(in); err == nil {
		t.Fatal("expected error for negative current_price")
	}
}
