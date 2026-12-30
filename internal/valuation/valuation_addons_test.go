// Copyright 2026 doguhanniltextra
// SPDX-License-Identifier: Apache-2.0

package valuation

import (
	"context"
	"math"
	"testing"

	"github.com/equilens/equilens/internal/config"
	"github.com/equilens/equilens/internal/fin"
)

func TestDDMModelsAndResidualIncome(t *testing.T) {
	in := DDMInputs{Currency: "USD", D0: 2, RequiredReturn: .1, TerminalGrowth: .04, DilutedShares: 10}
	got, err := CalculateGordonDDM(in)
	if err != nil || math.Abs(got.PerShare-2*1.04/.06) > 1e-12 {
		t.Fatalf("Gordon: %+v, %v", got, err)
	}
	in.Dividends = []float64{2.2, 2.4}
	got, err = CalculateTwoStageDDM(in)
	want := 2.2/1.1 + 2.4/1.21 + (2.4*1.04/.06)/1.21
	if err != nil || math.Abs(got.PerShare-want) > 1e-12 {
		t.Fatalf("two-stage: %+v, want %v, err %v", got, want, err)
	}
	in.HighGrowth, in.LowGrowth, in.HalfLife = .12, .04, 5
	got, err = CalculateHModelDDM(in)
	if err != nil || math.Abs(got.PerShare-(2*1.04+2*5*.08)/.06) > 1e-12 {
		t.Fatalf("H-model: %+v, %v", got, err)
	}
	ri, err := CalculateResidualIncome(ResidualIncomeInputs{Currency: "USD", OpeningBookValue: 100, NetIncome: []float64{12, 14}, Dividends: []float64{2, 3}, RequiredReturn: .1, TerminalGrowth: .02, DilutedShares: 10, CleanSurplusTolerance: 0, ReportedEndingBookValue: ptrFloat(122)})
	if err != nil {
		t.Fatal(err)
	}
	if ri.PerShare <= 0 || !hasWarningCode(ri.Warnings, "clean_surplus_mismatch") {
		t.Fatalf("residual income result/warnings: %+v", ri)
	}
	if _, err := CalculateGordonDDM(DDMInputs{Currency: "USD", CashFlowBasis: fin.InflationNominal, DiscountBasis: fin.InflationAdjusted, D0: 1, RequiredReturn: .1, TerminalGrowth: .02, DilutedShares: 1}); err == nil {
		t.Fatal("expected basis mismatch error")
	}
}

func TestInflationConversionsAndFootballField(t *testing.T) {
	n, err := ConvertRealToNominal(.05, .03)
	if err != nil || math.Abs(n-.0815) > 1e-12 {
		t.Fatalf("Fisher nominal %v %v", n, err)
	}
	r, err := ConvertNominalToReal(n, .03)
	if err != nil || math.Abs(r-.05) > 1e-12 {
		t.Fatalf("Fisher real %v %v", r, err)
	}
	c, err := ConvertNominalCurrencyRate("USD", "EUR", .08, .02, .04)
	if err != nil || c.TargetNominalRate <= .08 {
		t.Fatalf("currency conversion %+v %v", c, err)
	}
	date := fin.Date("2025-12-31")
	lo, base, hi := 10.0, 12.0, 15.0
	field, err := BuildFootballField([]FootballFieldRange{{Method: "dcf", Status: "available", Low: &lo, Base: &base, High: &hi, RangeMeaning: "sensitivity", Currency: "USD", ValuationDate: date}, {Method: "missing", Status: "unavailable", Currency: "USD"}}, &MarketQuote{Price: 10, Currency: "USD", Date: date})
	if err != nil || field.Methods[0].MarketComparison.Status != "comparable" || field.Methods[1].Base != nil {
		t.Fatalf("football field %+v %v", field, err)
	}
	if _, err = BuildFootballField([]FootballFieldRange{{Method: "bad", Status: "available", Low: &lo, Base: &base, High: &hi, Currency: "USD"}}, nil); err == nil {
		t.Fatal("expected missing range meaning error")
	}
}

func TestSensitivityScenarioAndMonteCarloDeterminism(t *testing.T) {
	dcf := testDCFInputs()
	grid, err := CalculateSensitivityGrid(context.Background(), dcf, config.SensitivityGrid{X: "wacc", Y: "terminal_growth", XStep: .01, YStep: .01, Steps: 1}, 2)
	if err != nil || len(grid.Cells) != 3 || len(grid.Cells[0]) != 3 || grid.Cells[1][1].PerShare == nil {
		t.Fatalf("grid: %+v %v", grid, err)
	}
	scenarios, err := CalculateScenarios(context.Background(), dcf, []Scenario{{Name: "bear", Weight: .25, Assumptions: map[string]float64{"wacc": .12}}, {Name: "base", Weight: .75}}, 2)
	if err != nil || len(scenarios.Scenarios) != 2 || scenarios.ExpectedPerShare == nil {
		t.Fatalf("scenarios: %+v %v", scenarios, err)
	}
	mean, sd := .1, .01
	cfg := config.MonteCarloValuationConfig{Simulations: 512, MaxRejectionRate: .2, Distributions: map[string]config.DistributionSpec{"wacc": {Dist: config.DistNormal, Mean: &mean, SD: &sd}}}
	a, err := CalculateMonteCarloDCF(context.Background(), MonteCarloInputs{DCF: dcf, Config: cfg, Seed: 42, Workers: 1, RetainSamples: true})
	if err != nil {
		t.Fatal(err)
	}
	b, err := CalculateMonteCarloDCF(context.Background(), MonteCarloInputs{DCF: dcf, Config: cfg, Seed: 42, Workers: 4, RetainSamples: true})
	if err != nil {
		t.Fatal(err)
	}
	if a.Summary != b.Summary || len(a.Samples) != len(b.Samples) {
		t.Fatalf("worker-dependent summaries: %+v %+v", a.Summary, b.Summary)
	}
	for i := range a.Samples {
		if a.Samples[i] != b.Samples[i] {
			t.Fatalf("worker-dependent sample %d", i)
		}
	}
	summary1, err := CalculateMonteCarloDCF(context.Background(), MonteCarloInputs{DCF: dcf, Config: cfg, Seed: 42, Workers: 1})
	if err != nil {
		t.Fatal(err)
	}
	summary4, err := CalculateMonteCarloDCF(context.Background(), MonteCarloInputs{DCF: dcf, Config: cfg, Seed: 42, Workers: 4})
	if err != nil {
		t.Fatal(err)
	}
	if summary1.Summary != summary4.Summary || summary1.Samples != nil || summary4.Samples != nil || summary1.Summary.QuantileMethod != "histogram" {
		t.Fatalf("summary-only results differ by worker count or retain paths: %v vs %v", summary1.Summary, summary4.Summary)
	}
	if _, err := CalculateMonteCarloDCF(context.Background(), MonteCarloInputs{DCF: dcf, Config: config.MonteCarloValuationConfig{Simulations: 1, Distributions: map[string]config.DistributionSpec{"wacc": {Dist: "unknown"}}}}); err == nil {
		t.Fatal("expected unsupported distribution error")
	}
}

func TestRelativeValuationReportsExcludedPeers(t *testing.T) {
	in := RelativeInputs{Currency: "USD", Target: FinancialMetrics{NetIncome: 10, BookValue: 20, Revenue: 100, EBITDA: 15, EBIT: 12}, TargetShares: 10, Multiples: []config.MultipleType{config.MultiplePE}, Peers: []PeerValuationData{{Ticker: "A", Currency: "USD", Price: 20, Shares: 10, Trailing: FinancialMetrics{NetIncome: 10}}, {Ticker: "B", Currency: "EUR", Price: 20, Shares: 10, Trailing: FinancialMetrics{NetIncome: 10}}}}
	got, err := CalculateRelativeValuation(in)
	if err != nil {
		t.Fatal(err)
	}
	if got.Results[0].PeerCount != 1 || len(got.Results[0].Excluded) != 1 || got.Results[0].P50 == nil {
		t.Fatalf("relative result: %+v", got)
	}
}

func ptrFloat(v float64) *float64 { return &v }
func hasWarningCode(ws []fin.Warning, code string) bool {
	for _, w := range ws {
		if w.Code == code {
			return true
		}
	}
	return false
}
func testDCFInputs() DCFInputs {
	return DCFInputs{Config: config.DCFConfig{ForecastYears: 2, Drivers: config.DriversConfig{RevenueGrowth: config.DriverSpec{Constant: ptrFloat(.05)}, EBITMargin: config.DriverSpec{Constant: ptrFloat(.2)}, CapexToSales: config.DriverSpec{Constant: ptrFloat(.02)}, NWCToSales: config.DriverSpec{Constant: ptrFloat(.03)}}, Terminal: config.TerminalConfig{Method: config.TerminalGordon, Growth: .02}}, CashFlow: CashFlowFCFF, Currency: "USD", BaseRevenue: 100, TaxRate: .2, DiscountRate: .1, DilutedShares: 10}
}
