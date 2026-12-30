// Copyright 2026 doguhanniltextra
// SPDX-License-Identifier: Apache-2.0

package valuation

import (
	"math"
	"testing"

	"github.com/equilens/equilens/internal/config"
	"github.com/equilens/equilens/internal/fin"
)

func TestAnnualFisherConversionsAndCurrencyRateConversion(t *testing.T) {
	// Annual effective rates: (1+.05)(1+.03)-1 = .0815.
	nominal, err := ConvertRealToNominal(.05, .03)
	if err != nil || math.Abs(nominal-.0815) > 1e-12 {
		t.Fatalf("real to nominal: %g, %v", nominal, err)
	}
	real, err := ConvertNominalToReal(.0815, .03)
	if err != nil || math.Abs(real-.05) > 1e-12 {
		t.Fatalf("nominal to real: %g, %v", real, err)
	}
	converted, err := ConvertNominalCurrencyRate("USD", "TRY", .08, .02, .04)
	want := 1.08*1.04/1.02 - 1
	if err != nil || math.Abs(converted.TargetNominalRate-want) > 1e-12 {
		t.Fatalf("currency conversion: %+v %v", converted, err)
	}
	if len(converted.Trace) != 4 || converted.Trace[1].Value != .02 || converted.Trace[2].Value != .04 {
		t.Fatalf("conversion trace missing inflation provenance: %+v", converted.Trace)
	}
	if _, err := ConvertNominalCurrencyRate("USD", "US", .08, .02, .04); err == nil {
		t.Fatal("expected invalid currency error")
	}
	if _, err := ConvertRealToNominal(math.Inf(1), .02); err == nil {
		t.Fatal("expected non-finite input error")
	}
}

func TestInflationBasisValidationAndHistoricalWarnings(t *testing.T) {
	in := testDCFInputs()
	in.CashFlowBasis = fin.InflationNominal
	in.DiscountBasis = fin.InflationAdjusted
	if _, err := CalculateDCF(in); err == nil {
		t.Fatal("nominal cash flows with real discount rate must be rejected")
	}
	in.DiscountBasis = fin.InflationNominal
	in.HistoricalBasis = fin.InflationAdjustedIAS29
	got, err := CalculateDCF(in)
	if err != nil {
		t.Fatal(err)
	}
	if got.Valuation.InflationBasis != fin.InflationNominal || !hasWarningCode(got.Valuation.Warnings, "inflation_basis_transition") {
		t.Fatalf("basis/warning not carried to result: %+v", got.Valuation)
	}
	in.HistoricalBasis = "unknown"
	if _, err := CalculateDCF(in); err == nil {
		t.Fatal("unknown historical basis must fail validation")
	}
	w := InflationConsistencyWarning("", fin.InflationNominal)
	if w == nil || w.Code != "historical_inflation_basis_unspecified" {
		t.Fatalf("missing historical basis warning: %+v", w)
	}
	if InflationConsistencyWarning(fin.InflationNominal, fin.InflationNominal) != nil {
		t.Fatal("matching historical/forecast basis should not warn")
	}
	r := ValuationResult{Method: "model", Currency: "USD", InflationBasis: "unknown"}
	if err := r.Validate(); err == nil {
		t.Fatal("invalid basis in output must fail validation")
	}
}

func TestRelativeValuationExcludesDifferentInflationBasis(t *testing.T) {
	in := RelativeInputs{Currency: "USD", InflationBasis: fin.InflationNominal, Target: FinancialMetrics{NetIncome: 10, BookValue: 20, Revenue: 100, EBITDA: 15, EBIT: 12}, TargetShares: 10, Multiples: []config.MultipleType{config.MultiplePE}, Peers: []PeerValuationData{{Ticker: "nominal", Currency: "USD", InflationBasis: fin.InflationNominal, Price: 20, Shares: 10, Trailing: FinancialMetrics{NetIncome: 10}}, {Ticker: "restated", Currency: "USD", InflationBasis: fin.InflationAdjustedIAS29, Price: 20, Shares: 10, Trailing: FinancialMetrics{NetIncome: 10}}}}
	got, err := CalculateRelativeValuation(in)
	if err != nil {
		t.Fatal(err)
	}
	if got.InflationBasis != fin.InflationNominal || got.Results[0].PeerCount != 1 || len(got.Results[0].Excluded) != 1 || got.Results[0].Excluded[0].Reason != "inflation basis mismatch" {
		t.Fatalf("relative valuation mixed bases: %+v", got)
	}
	if !hasWarningCode(got.Warnings, "peer_inflation_bases_mixed") {
		t.Fatalf("mixed peer basis warning missing: %+v", got.Warnings)
	}
	in.InflationBasis = ""
	got, err = CalculateRelativeValuation(in)
	if err != nil {
		t.Fatal(err)
	}
	if !hasWarningCode(got.Warnings, "inflation_basis_unspecified") {
		t.Fatalf("unspecified target basis warning missing: %+v", got.Warnings)
	}
}
