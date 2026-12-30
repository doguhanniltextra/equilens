// Copyright 2026 doguhanniltextra
// SPDX-License-Identifier: Apache-2.0

package valuation

import (
	"math"
	"testing"

	"github.com/equilens/equilens/internal/config"
	"github.com/equilens/equilens/internal/fin"
)

func TestCalculateCAGR(t *testing.T) {
	cagr, err := CalculateCAGR(100, 121, 2)
	if err != nil {
		t.Fatal(err)
	}
	if math.Abs(cagr-0.10) > 1e-12 {
		t.Fatalf("got %v, want 0.10", cagr)
	}
	zeroEnd, err := CalculateCAGR(100, 0, 5)
	if err != nil || zeroEnd != -1 {
		t.Fatalf("zero end: got (%v, %v), want (-1, nil)", zeroEnd, err)
	}
	for _, tc := range [][3]float64{{0, 100, 2}, {-10, 100, 2}, {100, -1, 2}, {100, 200, 0}, {math.NaN(), 100, 2}} {
		if _, err := CalculateCAGR(tc[0], tc[1], tc[2]); err == nil {
			t.Fatalf("expected error for %v", tc)
		}
	}
}

func TestSolveCompoundGoalMonthlyContribution(t *testing.T) {
	years := 10
	inf := 0.03
	res, err := SolveCompoundGoal(CompoundGoalInputs{
		Currency:      "USD",
		TargetBalance: 100_000,
		InitialAmount: 10_000,
		AnnualReturn:  0.07,
		Years:         &years,
	})
	if err != nil {
		t.Fatal(err)
	}
	if res.Mode != "monthly_contribution" || res.RequiredMonthlyContribution == nil {
		t.Fatalf("unexpected mode/output: %+v", res)
	}
	// Verify round-trip via CalculateCompoundInterest.
	check, err := CalculateCompoundInterest(CompoundInputs{
		Currency:            "USD",
		InitialAmount:       10_000,
		MonthlyContribution: *res.RequiredMonthlyContribution,
		AnnualReturn:        0.07,
		Years:               years,
	})
	if err != nil {
		t.Fatal(err)
	}
	if math.Abs(check.FinalBalance-100_000) > 1e-6 {
		t.Fatalf("round-trip final balance=%v want 100000", check.FinalBalance)
	}

	// Real target adjusts nominal target by (1+inf)^years.
	realRes, err := SolveCompoundGoal(CompoundGoalInputs{
		Currency:      "USD",
		TargetBalance: 100_000,
		TargetIsReal:  true,
		InitialAmount: 10_000,
		AnnualReturn:  0.07,
		InflationRate: &inf,
		Years:         &years,
	})
	if err != nil {
		t.Fatal(err)
	}
	wantNom := 100_000 * math.Pow(1+inf, float64(years))
	if math.Abs(realRes.EffectiveNominalTarget-wantNom) > 1e-6 {
		t.Fatalf("effective nominal=%v want %v", realRes.EffectiveNominalTarget, wantNom)
	}
	if *realRes.RequiredMonthlyContribution <= *res.RequiredMonthlyContribution {
		t.Fatalf("real target should require higher contribution than nominal")
	}

	// Zero-rate case.
	zeroRes, err := SolveCompoundGoal(CompoundGoalInputs{
		Currency:      "USD",
		TargetBalance: 12_000,
		InitialAmount: 0,
		AnnualReturn:  0,
		Years:         &years,
	})
	if err != nil {
		t.Fatal(err)
	}
	if math.Abs(*zeroRes.RequiredMonthlyContribution-100) > 1e-9 {
		t.Fatalf("zero-rate pmt=%v want 100", *zeroRes.RequiredMonthlyContribution)
	}
}

func TestSolveCompoundGoalYears(t *testing.T) {
	pmt := 500.0
	res, err := SolveCompoundGoal(CompoundGoalInputs{
		Currency:            "USD",
		TargetBalance:       50_000,
		InitialAmount:       10_000,
		AnnualReturn:        0.08,
		MonthlyContribution: &pmt,
	})
	if err != nil {
		t.Fatal(err)
	}
	if res.Mode != "years" || res.RequiredMonths == nil || res.RequiredYears == nil {
		t.Fatalf("unexpected result: %+v", res)
	}
	if res.ProjectedFinalBalance < 50_000 {
		t.Fatalf("projected balance %v below target", res.ProjectedFinalBalance)
	}
	if math.Abs(*res.RequiredYears-float64(*res.RequiredMonths)/12.0) > 1e-12 {
		t.Fatalf("required years/months mismatch: %+v", res)
	}

	// Validation: neither or both set, or real without inflation.
	y := 5
	if _, err := SolveCompoundGoal(CompoundGoalInputs{Currency: "USD", TargetBalance: 1000}); err == nil {
		t.Fatal("expected error when neither years nor monthly_contribution is set")
	}
	if _, err := SolveCompoundGoal(CompoundGoalInputs{Currency: "USD", TargetBalance: 1000, Years: &y, MonthlyContribution: &pmt}); err == nil {
		t.Fatal("expected error when both years and monthly_contribution are set")
	}
	if _, err := SolveCompoundGoal(CompoundGoalInputs{Currency: "USD", TargetBalance: 1000, TargetIsReal: true, Years: &y}); err == nil {
		t.Fatal("expected error when target_is_real without inflation_rate")
	}
}

func TestDividendIncomeDRIPYieldOnCostAndWarnings(t *testing.T) {
	noDRIP, err := CalculateDividendIncome(DividendIncomeInputs{
		Currency:         "TRY",
		Shares:           100,
		CurrentPrice:     50,
		DividendPerShare: 5,
		GrowthRate:       0,
		TaxRate:          0.10,
		Years:            3,
	})
	if err != nil {
		t.Fatal(err)
	}
	drip, err := CalculateDividendIncome(DividendIncomeInputs{
		Currency:          "TRY",
		Shares:            100,
		CurrentPrice:      50,
		DividendPerShare:  5,
		GrowthRate:        0,
		TaxRate:           0.10,
		Years:             3,
		ReinvestDividends: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if drip.TotalNet <= noDRIP.TotalNet {
		t.Fatalf("DRIP total net %v should exceed non-DRIP %v", drip.TotalNet, noDRIP.TotalNet)
	}
	// Year 1 YoC equals initial gross yield for both.
	if math.Abs(drip.Schedule[0].YieldOnCost-0.10) > 1e-12 {
		t.Fatalf("year 1 YoC=%v want 0.10", drip.Schedule[0].YieldOnCost)
	}
	// Year 2 YoC with DRIP compounds by (1 + netYield) = 1.09.
	if math.Abs(drip.Schedule[1].YieldOnCost-0.10*1.09) > 1e-12 {
		t.Fatalf("year 2 DRIP YoC=%v want %v", drip.Schedule[1].YieldOnCost, 0.10*1.09)
	}

	// Payout sustainability warnings.
	lowEPS := 4.0
	highPayout, err := CalculateDividendIncome(DividendIncomeInputs{
		Currency:          "USD",
		Shares:            10,
		CurrentPrice:      100,
		DividendPerShare:  5,
		NetIncomePerShare: &lowEPS,
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(highPayout.Warnings) != 1 || highPayout.Warnings[0].Code != "dividend_high_payout" {
		t.Fatalf("expected dividend_high_payout warning, got %+v", highPayout.Warnings)
	}

	negEPS := -2.0
	negWarn, err := CalculateDividendIncome(DividendIncomeInputs{
		Currency:          "USD",
		Shares:            10,
		CurrentPrice:      100,
		DividendPerShare:  1,
		NetIncomePerShare: &negEPS,
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(negWarn.Warnings) != 1 || negWarn.Warnings[0].Code != "dividend_negative_earnings" {
		t.Fatalf("expected dividend_negative_earnings warning, got %+v", negWarn.Warnings)
	}
}

func TestRealReturnsAnnualized(t *testing.T) {
	nom := 0.21
	res0, err := CalculateRealReturns(RealReturnInputs{
		NominalReturn: &nom,
		Benchmarks:    []RealReturnBenchmark{{Label: "CPI", Rate: 0.10}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if res0.AnnualizedNominalReturn != nil || res0.Results[0].AnnualizedRealReturn != nil {
		t.Fatalf("expected nil annualized fields when Years==0, got %+v", res0)
	}

	res2, err := CalculateRealReturns(RealReturnInputs{
		NominalReturn: &nom,
		Years:         2,
		Benchmarks:    []RealReturnBenchmark{{Label: "CPI", Rate: 0.10}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if res2.AnnualizedNominalReturn == nil || math.Abs(*res2.AnnualizedNominalReturn-0.10) > 1e-12 {
		t.Fatalf("ann nominal=%v want 0.10", res2.AnnualizedNominalReturn)
	}
	if res2.Results[0].AnnualizedRealReturn == nil {
		t.Fatal("expected annualized real return")
	}
	wantAnnReal := math.Pow(1.21/1.10, 0.5) - 1
	if math.Abs(*res2.Results[0].AnnualizedRealReturn-wantAnnReal) > 1e-12 {
		t.Fatalf("ann real=%v want %v", *res2.Results[0].AnnualizedRealReturn, wantAnnReal)
	}

	if _, err := CalculateRealReturns(RealReturnInputs{NominalReturn: &nom, Years: -1, Benchmarks: []RealReturnBenchmark{{Rate: 0.1}}}); err == nil {
		t.Fatal("expected error for negative years")
	}
}

func TestSimpleMultiplesExtendedAndPercentiles(t *testing.T) {
	price := 100.0
	ebit := 10.0
	sales := 50.0
	res, err := CalculateSimpleMultiples(SimpleMultiplesInputs{
		Currency:        "TRY",
		CurrentPrice:    &price,
		EBITPerShare:    &ebit,
		SalesPerShare:   &sales,
		NetDebtPerShare: 20,
		EVEBITPeers: []SimpleMultiplePeerInput{
			{Label: "A", Multiple: 8},
			{Label: "B", Multiple: 10},
			{Label: "C", Multiple: 12},
			{Label: "D", Multiple: 14},
			{Label: "E", Multiple: 16},
		},
		EVSalesPeers: []SimpleMultiplePeerInput{
			{Label: "A", Multiple: 2},
			{Label: "B", Multiple: 3},
			{Label: "C", Multiple: 4},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Rows) != 2 {
		t.Fatalf("expected 2 rows, got %d", len(res.Rows))
	}
	evEbit := res.Rows[0]
	if evEbit.Type != SimpleMultipleEVEBIT || evEbit.Status != "ok" {
		t.Fatalf("unexpected ev_ebit row: %+v", evEbit)
	}
	if evEbit.PeerP25 == nil || math.Abs(*evEbit.PeerP25-10) > 1e-12 {
		t.Fatalf("ev_ebit P25=%v want 10", evEbit.PeerP25)
	}
	if evEbit.PeerMedian == nil || math.Abs(*evEbit.PeerMedian-12) > 1e-12 {
		t.Fatalf("ev_ebit median=%v want 12", evEbit.PeerMedian)
	}
	if evEbit.PeerP75 == nil || math.Abs(*evEbit.PeerP75-14) > 1e-12 {
		t.Fatalf("ev_ebit P75=%v want 14", evEbit.PeerP75)
	}
	// implied = 12 * 10 - 20 = 100
	if evEbit.ImpliedPerShare == nil || math.Abs(*evEbit.ImpliedPerShare-100) > 1e-12 {
		t.Fatalf("ev_ebit implied=%v want 100", evEbit.ImpliedPerShare)
	}

	evSales := res.Rows[1]
	if evSales.Type != SimpleMultipleEVSales || evSales.Status != "ok" {
		t.Fatalf("unexpected ev_sales row: %+v", evSales)
	}
	// implied = 3 * 50 - 20 = 130
	if evSales.ImpliedPerShare == nil || math.Abs(*evSales.ImpliedPerShare-130) > 1e-12 {
		t.Fatalf("ev_sales implied=%v want 130", evSales.ImpliedPerShare)
	}
}

func TestFootballFieldRangeAdapters(t *testing.T) {
	date := fin.Date("2025-12-31")
	dcfRes := DCFResult{
		Valuation: ValuationResult{
			Method:         "dcf",
			PerShare:       100,
			Currency:       "USD",
			InflationBasis: fin.InflationNominal,
			Assumptions:    map[string]any{"wacc": 0.1},
		},
		Alternative: &DCFAlternative{
			Method: "exit_multiple",
			Result: ValuationResult{PerShare: 120},
		},
	}
	dcfRange := RangeFromDCF("dcf", dcfRes, date, "dcf-run-1")
	if dcfRange.Status != "available" || *dcfRange.Low != 100 || *dcfRange.Base != 100 || *dcfRange.High != 120 {
		t.Fatalf("unexpected dcf range: %+v", dcfRange)
	}

	mcRange := RangeFromMonteCarlo("mc", MonteCarloResult{
		Summary: MonteCarloSummary{Count: 1000, P25: 90, P50: 105, P75: 125},
	}, "USD", fin.InflationNominal, date, "mc-run-1")
	if mcRange.Status != "available" || *mcRange.Low != 90 || *mcRange.Base != 105 || *mcRange.High != 125 {
		t.Fatalf("unexpected mc range: %+v", mcRange)
	}
	mcEmpty := RangeFromMonteCarlo("mc_empty", MonteCarloResult{}, "USD", fin.InflationNominal, date, "none")
	if mcEmpty.Status != "unavailable" || mcEmpty.Low != nil {
		t.Fatalf("expected unavailable mc range, got %+v", mcEmpty)
	}

	p25, p50, p75 := 80.0, 95.0, 110.0
	relRange := RangeFromRelative("rel_pe", RelativeResult{
		Currency:       "USD",
		InflationBasis: fin.InflationNominal,
		Results: []RelativeMultipleResult{
			{Type: config.MultiplePE, Status: "ok", P25: &p25, P50: &p50, P75: &p75},
		},
	}, config.MultiplePE, date, "rel-run-1")
	if relRange.Status != "available" || *relRange.Low != 80 || *relRange.Base != 95 || *relRange.High != 110 {
		t.Fatalf("unexpected rel range: %+v", relRange)
	}

	ddmRange := RangeFromDDM("ddm", ValuationResult{
		Method:         "ddm_gordon",
		PerShare:       88,
		Currency:       "USD",
		InflationBasis: fin.InflationNominal,
	}, date, "ddm-run-1")
	if ddmRange.Status != "available" || *ddmRange.Low != 88 || *ddmRange.Base != 88 || *ddmRange.High != 88 {
		t.Fatalf("unexpected ddm range: %+v", ddmRange)
	}

	field, err := BuildFootballField([]FootballFieldRange{dcfRange, mcRange, mcEmpty, relRange, ddmRange}, &MarketQuote{
		Price: 100, Currency: "USD", Date: date,
	})
	if err != nil {
		t.Fatalf("BuildFootballField rejected adapted ranges: %v", err)
	}
	if len(field.Methods) != 5 {
		t.Fatalf("expected 5 methods, got %d", len(field.Methods))
	}
}
