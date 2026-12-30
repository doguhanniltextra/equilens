// Copyright 2026 doguhanniltextra
// SPDX-License-Identifier: Apache-2.0

package valuation

import (
	"math"
	"testing"
)

func TestCalculateCostOfCapitalManual(t *testing.T) {
	got, err := CalculateCostOfCapital(CostOfCapitalInputs{
		RiskFreeRate: .04, EquityRiskPremium: .06, CountryRiskPremium: .01, SizePremium: .005,
		PreTaxCostOfDebt: .08, TaxRate: .25, BetaMethod: BetaRaw, Beta: 1.2,
		CapitalMethod: CapitalTarget, TargetDebtToCapital: .3,
	})
	if err != nil {
		t.Fatal(err)
	}
	// Ke = .04 + 1.2*.06 + .01 + .005 = .127; Kd after tax = .06.
	// WACC = .7*.127 + .3*.06 = .1069.
	if math.Abs(got.CostOfEquity-.127) > 1e-12 || got.CountryRiskPremium != .01 || math.Abs(got.AfterTaxCostOfDebt-.06) > 1e-12 || math.Abs(got.WACC-.1069) > 1e-12 {
		t.Fatalf("unexpected result: %+v", got)
	}
	if len(got.Trace) != 7 || got.Trace[1].Name != "country_risk_premium" || got.Trace[len(got.Trace)-1].Name != "wacc" {
		t.Fatalf("trace order: %+v", got.Trace)
	}
}

func TestCapitalWeightBoundariesAndMarketWeights(t *testing.T) {
	for _, tc := range []struct {
		name string
		debt float64
		want float64
	}{{"all equity", 0, 0}, {"all debt", 1, 1}} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := CalculateCostOfCapital(CostOfCapitalInputs{BetaMethod: BetaRaw, CapitalMethod: CapitalTarget, TargetDebtToCapital: tc.debt})
			if err != nil {
				t.Fatal(err)
			}
			if got.DebtWeight != tc.want {
				t.Fatalf("debt weight=%g", got.DebtWeight)
			}
		})
	}
	got, err := CalculateCostOfCapital(CostOfCapitalInputs{BetaMethod: BetaRaw, CapitalMethod: CapitalMarket, MarketDebt: 25, MarketEquity: 75})
	if err != nil {
		t.Fatal(err)
	}
	if got.DebtWeight != .25 || got.EquityWeight != .75 {
		t.Fatalf("weights: %+v", got)
	}
}

func TestPeerBetaAndTerminalSpread(t *testing.T) {
	got, err := CalculateCostOfCapital(CostOfCapitalInputs{BetaMethod: BetaPeer, Beta: 1.5, PeerDebtToEquity: 1, PeerTaxRate: .2, TaxRate: .25, ReleverBeta: true, CapitalMethod: CapitalTarget, TargetDebtToCapital: .4})
	if err != nil {
		t.Fatal(err)
	}
	// Unlevered = 1.5/(1+.8)=.83333; target D/E=.4/.6; re-levered=1.25.
	if math.Abs(got.AdjustedBeta-1.25) > 1e-12 {
		t.Fatalf("beta=%g", got.AdjustedBeta)
	}
	if err := ValidateTerminalSpread(.10, .03); err != nil {
		t.Fatal(err)
	}
	if err := ValidateTerminalSpread(.03, .03); err == nil {
		t.Fatal("expected WACC <= g error")
	}
}

func TestCostOfCapitalRejectsInvalidInputs(t *testing.T) {
	inputs := CostOfCapitalInputs{BetaMethod: BetaRaw, CapitalMethod: CapitalTarget, TargetDebtToCapital: .5}
	inputs.TaxRate = 1.1
	if _, err := CalculateCostOfCapital(inputs); err == nil {
		t.Fatal("expected invalid tax error")
	}
	inputs.TaxRate = 0
	inputs.Beta = math.NaN()
	if _, err := CalculateCostOfCapital(inputs); err == nil {
		t.Fatal("expected non-finite beta error")
	}
}
