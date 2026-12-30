// Copyright 2026 doguhanniltextra
// SPDX-License-Identifier: Apache-2.0

package valuation

import (
	"context"
	"math"
	"sort"
	"testing"

	"github.com/equilens/equilens/internal/config"
)

// These cases keep the reference arithmetic in the test and use deliberately
// small values so each intermediate result can be checked by hand.
func TestIndependentWACCReference(t *testing.T) {
	got, err := CalculateCostOfCapital(CostOfCapitalInputs{
		RiskFreeRate: .04, EquityRiskPremium: .05, BetaMethod: BetaRaw, Beta: 1.2,
		PreTaxCostOfDebt: .06, TaxRate: .25,
		CapitalMethod: CapitalTarget, TargetDebtToCapital: .4,
	})
	if err != nil {
		t.Fatal(err)
	}
	// Cost of equity = 4% + 1.2*5% = 10%; after-tax debt = 6%*(1-25%)=4.5%.
	// WACC = 60%*10% + 40%*4.5% = 7.8%.
	for name, pair := range map[string][2]float64{
		"cost of equity":      {got.CostOfEquity, .10},
		"after-tax debt cost": {got.AfterTaxCostOfDebt, .045},
		"equity weight":       {got.EquityWeight, .60},
		"debt weight":         {got.DebtWeight, .40},
		"WACC":                {got.WACC, .078},
	} {
		if math.Abs(pair[0]-pair[1]) > 1e-14 {
			t.Errorf("%s = %.16g, want %.16g", name, pair[0], pair[1])
		}
	}
}

func TestIndependentDCFReference(t *testing.T) {
	zero := 0.0
	growth, margin, capex, da := 0.0, .20, .02, .02
	in := DCFInputs{
		Config: config.DCFConfig{
			ForecastYears: 1,
			Drivers: config.DriversConfig{
				RevenueGrowth: config.DriverSpec{Constant: &growth},
				EBITMargin:    config.DriverSpec{Constant: &margin},
				CapexToSales:  config.DriverSpec{Constant: &capex},
				NWCToSales:    config.DriverSpec{Constant: &zero},
				DAToSales:     config.DriverSpec{Constant: &da},
			},
			Terminal: config.TerminalConfig{Method: config.TerminalGordon, Growth: 0},
		},
		CashFlow: CashFlowFCFF, Currency: "USD", BaseRevenue: 100,
		TaxRate: .25, DiscountRate: .10, Debt: 20, Cash: 5, DilutedShares: 10,
	}
	got, err := CalculateDCF(in)
	if err != nil {
		t.Fatal(err)
	}
	// FCFF = 100*.20*(1-.25) + 100*.02 - 100*.02 = 15.
	// TV = 15/.10 = 150; EV = (15+150)/1.10 = 150.
	// Equity = 150 - 20 + 5 = 135; value/share = 135/10 = 13.5.
	for name, pair := range map[string][2]float64{
		"FCFF":                {got.Forecast[0].FCFF, 15},
		"terminal value":      {got.TerminalValue, 150},
		"present value of TV": {got.PresentValueOfTerminal, 150 / 1.1},
		"enterprise value":    {got.Valuation.EnterpriseValue, 150},
		"equity value":        {got.Valuation.EquityValue, 135},
		"per-share value":     {got.Valuation.PerShare, 13.5},
	} {
		if math.Abs(pair[0]-pair[1]) > 1e-12 {
			t.Errorf("%s = %.16g, want %.16g", name, pair[0], pair[1])
		}
	}

	// Mid-year convention discounts this one-year cash flow and its terminal
	// value at exponent 0.5, so the same 165 present-value numerator is divided
	// by sqrt(1.10), rather than by 1.10.
	in.Config.MidYearConvention = true
	midYear, err := CalculateDCF(in)
	if err != nil {
		t.Fatal(err)
	}
	wantMidYearEV := 165 / math.Sqrt(1.1)
	if midYear.Forecast[0].DiscountExponent != .5 || math.Abs(midYear.Valuation.EnterpriseValue-wantMidYearEV) > 1e-12 {
		t.Fatalf("mid-year reference EV %.16g, want %.16g (forecast=%+v)", midYear.Valuation.EnterpriseValue, wantMidYearEV, midYear.Forecast)
	}
}

func TestIndependentResidualIncomeReference(t *testing.T) {
	got, err := CalculateResidualIncome(ResidualIncomeInputs{
		Currency: "USD", OpeningBookValue: 100,
		NetIncome: []float64{12, 14}, Dividends: []float64{2, 3},
		RequiredReturn: .10, TerminalGrowth: .02, DilutedShares: 10,
	})
	if err != nil {
		t.Fatal(err)
	}
	// RI1=12-10=2; BV1=100+12-2=110; RI2=14-11=3.
	// RI3=3*1.02=3.06; TV=3.06/(.10-.02)=38.25.
	// Equity=100+2/1.1+3/1.1^2+38.25/1.1^2; per share divides by 10.
	wantEquity := 100 + 2/1.1 + 3/(1.1*1.1) + 38.25/(1.1*1.1)
	if math.Abs(got.EquityValue-wantEquity) > 1e-12 || math.Abs(got.PerShare-wantEquity/10) > 1e-12 {
		t.Fatalf("residual income value %.16g/share, want %.16g/share", got.PerShare, wantEquity/10)
	}
	wantTrace := map[string]float64{"equity_charge_1": 10, "residual_income_1": 2, "ending_book_value": 121, "terminal_value": 38.25}
	for _, step := range got.Trace {
		if want, ok := wantTrace[step.Name]; ok && math.Abs(step.Value-want) > 1e-12 {
			t.Errorf("trace %s=%.16g, want %.16g", step.Name, step.Value, want)
		}
	}
}

func TestIndependentGordonDDMReference(t *testing.T) {
	got, err := CalculateGordonDDM(DDMInputs{
		Currency: "USD", D0: 2, RequiredReturn: .10,
		TerminalGrowth: .04, DilutedShares: 10,
	})
	if err != nil {
		t.Fatal(err)
	}
	// Next dividend is 2.08; the capitalization spread is 6%; value/share=34.6667.
	want := 2.08 / .06
	if math.Abs(got.PerShare-want) > 1e-12 || math.Abs(got.EquityValue-want*10) > 1e-12 {
		t.Fatalf("Gordon DDM = %.16g/share, want %.16g", got.PerShare, want)
	}
}

func TestIndependentPEMultipleReference(t *testing.T) {
	got, err := CalculateRelativeValuation(RelativeInputs{
		Currency: "USD", Target: FinancialMetrics{NetIncome: 10}, TargetShares: 10,
		Multiples: []config.MultipleType{config.MultiplePE},
		Peers:     []PeerValuationData{{Ticker: "PEER", Currency: "USD", Price: 20, Shares: 10, Trailing: FinancialMetrics{NetIncome: 10}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	// Peer market cap 20*10=200; P/E=200/10=20x.
	// Applying 20x to target net income 10 gives equity 200, or 20/share.
	r := got.Results[0]
	if r.SelectedMultiple == nil || r.P50 == nil || math.Abs(*r.SelectedMultiple-20) > 1e-12 || math.Abs(*r.P50-20) > 1e-12 {
		t.Fatalf("P/E reference result: %+v", r)
	}
}

func TestIndependentEVEBITDAMultipleReference(t *testing.T) {
	got, err := CalculateRelativeValuation(RelativeInputs{
		Currency: "USD", Target: FinancialMetrics{EBITDA: 20}, TargetShares: 10,
		TargetDebt: 30, TargetCash: 10,
		Multiples: []config.MultipleType{config.MultipleEVEBITDA},
		Peers: []PeerValuationData{{
			Ticker: "PEER", Currency: "USD", Price: 20, Shares: 10,
			Debt: 50, Cash: 10, MinorityInterest: 5, PreferredEquity: 5,
			Trailing: FinancialMetrics{EBITDA: 20},
		}},
	})
	if err != nil {
		t.Fatal(err)
	}
	// Peer EV=(20*10)+50+5+5-10=250; EV/EBITDA=12.5x.
	// Target EV=12.5*20=250; equity=250-30+10=230; per-share=23.
	r := got.Results[0]
	if r.SelectedMultiple == nil || r.P50 == nil || math.Abs(*r.SelectedMultiple-12.5) > 1e-12 || math.Abs(*r.P50-23) > 1e-12 {
		t.Fatalf("EV/EBITDA reference result: %+v", r)
	}
}

func TestMonteCarloSummaryAgainstIndependentPathArithmetic(t *testing.T) {
	dcf := testDCFInputs()
	mean, sd, market := .10, .01, 15.0
	cfg := config.MonteCarloValuationConfig{
		Simulations: 1024, MaxRejectionRate: .2,
		Distributions: map[string]config.DistributionSpec{
			"wacc": {Dist: config.DistNormal, Mean: &mean, SD: &sd},
		},
	}
	got, err := CalculateMonteCarloDCF(context.Background(), MonteCarloInputs{
		DCF: dcf, Config: cfg, Seed: 0x51A7, Workers: 3,
		MarketPrice: &market, RetainSamples: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	// Recompute summaries directly from the returned paths using only the test's
	// own two-pass arithmetic and sort; do not call production stats helpers.
	paths := append([]float64(nil), got.Samples...)
	if len(paths) != cfg.Simulations {
		t.Fatalf("retained %d paths, want %d", len(paths), cfg.Simulations)
	}
	sum := 0.0
	above := 0
	for _, value := range paths {
		sum += value
		if value > market {
			above++
		}
	}
	refMean := sum / float64(len(paths))
	squares := 0.0
	for _, value := range paths {
		delta := value - refMean
		squares += delta * delta
	}
	refStdDev := math.Sqrt(squares / float64(len(paths)-1))
	sort.Float64s(paths)
	quantile := func(p float64) float64 {
		h := float64(len(paths)-1) * p
		lo := int(math.Floor(h))
		fraction := h - float64(lo)
		if lo+1 == len(paths) {
			return paths[lo]
		}
		return paths[lo] + fraction*(paths[lo+1]-paths[lo])
	}
	for name, pair := range map[string][2]float64{
		"mean":   {got.Summary.Mean, refMean},
		"stddev": {got.Summary.StdDev, refStdDev},
		"P5":     {got.Summary.P5, quantile(.05)},
		"P25":    {got.Summary.P25, quantile(.25)},
		"median": {got.Summary.Median, quantile(.5)},
		"P75":    {got.Summary.P75, quantile(.75)},
		"P95":    {got.Summary.P95, quantile(.95)},
	} {
		if math.Abs(pair[0]-pair[1]) > 1e-11*math.Max(1, math.Abs(pair[1])) {
			t.Errorf("Monte Carlo %s %.16g, independently recomputed %.16g", name, pair[0], pair[1])
		}
	}
	wantProbability := float64(above) / float64(len(got.Samples))
	if got.Summary.ProbabilityAboveMarket == nil || *got.Summary.ProbabilityAboveMarket != wantProbability {
		t.Errorf("market exceedance probability %v, independently counted %.16g", got.Summary.ProbabilityAboveMarket, wantProbability)
	}
}
