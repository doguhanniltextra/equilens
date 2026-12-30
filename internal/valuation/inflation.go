// Copyright 2026 doguhanniltextra
// SPDX-License-Identifier: Apache-2.0

package valuation

import (
	"fmt"

	"github.com/equilens/equilens/internal/fin"
)

// ConvertRealToNominal applies the annual effective-rate Fisher relation. Both
// inputs are annual effective decimal rates; no continuous compounding is used:
// (1 + nominal) = (1 + real) × (1 + inflation).
func ConvertRealToNominal(realRate, inflation float64) (float64, error) {
	if !finite(realRate) || !finite(inflation) || realRate <= -1 || inflation <= -1 {
		return 0, invalidDCF("real rate and inflation must be finite and > -1")
	}
	nominal := (1+realRate)*(1+inflation) - 1
	if !finite(nominal) {
		return 0, invalidDCF("nominal rate conversion is not finite")
	}
	return nominal, nil
}

// ConvertNominalToReal applies the inverse annual effective-rate Fisher relation.
func ConvertNominalToReal(nominalRate, inflation float64) (float64, error) {
	if !finite(nominalRate) || !finite(inflation) || nominalRate <= -1 || inflation <= -1 {
		return 0, invalidDCF("nominal rate and inflation must be finite and > -1")
	}
	real := (1+nominalRate)/(1+inflation) - 1
	if !finite(real) {
		return 0, invalidDCF("real rate conversion is not finite")
	}
	return real, nil
}

// CurrencyRateConversion reports a nominal discount-rate conversion between
// currencies using target/source inflation differentials. It does not convert
// cash flows, estimate inflation or add country risk premium.
type CurrencyRateConversion struct {
	SourceCurrency    fin.Currency    `json:"source_currency"`
	TargetCurrency    fin.Currency    `json:"target_currency"`
	SourceNominalRate float64         `json:"source_nominal_rate"`
	SourceInflation   float64         `json:"source_inflation"`
	TargetInflation   float64         `json:"target_inflation"`
	TargetNominalRate float64         `json:"target_nominal_rate"`
	Trace             []fin.TraceStep `json:"trace"`
}

// ConvertNominalCurrencyRate converts an annual effective nominal rate from a source
// currency to a target currency with (1+rT)=(1+rS)(1+piT)/(1+piS).
func ConvertNominalCurrencyRate(source, target fin.Currency, rate, sourceInflation, targetInflation float64) (CurrencyRateConversion, error) {
	if err := source.Validate(); err != nil {
		return CurrencyRateConversion{}, err
	}
	if err := target.Validate(); err != nil {
		return CurrencyRateConversion{}, err
	}
	for _, v := range []float64{rate, sourceInflation, targetInflation} {
		if !finite(v) || v <= -1 {
			return CurrencyRateConversion{}, invalidDCF("nominal rate and inflation assumptions must be finite and > -1")
		}
	}
	converted := (1+rate)*(1+targetInflation)/(1+sourceInflation) - 1
	if !finite(converted) {
		return CurrencyRateConversion{}, invalidDCF("currency rate conversion is not finite")
	}
	trace := []fin.TraceStep{{Name: "source_nominal_rate", Description: "Nominal rate in source currency", Formula: "r_source", Value: rate, Unit: "annual decimal"}, {Name: "source_inflation", Description: "Source-currency inflation assumption", Formula: "pi_source", Value: sourceInflation, Unit: "annual decimal"}, {Name: "target_inflation", Description: "Target-currency inflation assumption", Formula: "pi_target", Value: targetInflation, Unit: "annual decimal"}, {Name: "target_nominal_rate", Description: "Inflation-differential converted nominal rate", Formula: "(1 + r_source) × (1 + pi_target) / (1 + pi_source) - 1", Value: converted, Unit: "annual decimal"}}
	return CurrencyRateConversion{SourceCurrency: source, TargetCurrency: target, SourceNominalRate: rate, SourceInflation: sourceInflation, TargetInflation: targetInflation, TargetNominalRate: converted, Trace: trace}, nil
}

// ValidateRateBasis requires valid, matching cash-flow and discount-rate bases.
func ValidateRateBasis(cashFlowBasis, discountBasis fin.InflationBasis) error {
	if err := cashFlowBasis.Validate(); err != nil {
		return err
	}
	if err := discountBasis.Validate(); err != nil {
		return err
	}
	if cashFlowBasis != discountBasis {
		return fmt.Errorf("%w: cash-flow basis %q does not match discount-rate basis %q", fin.ErrInvalidValue, cashFlowBasis, discountBasis)
	}
	return nil
}

// ValidateOptionalRateBasis preserves compatibility for callers without basis
// metadata while rejecting partially specified or conflicting bases.
func ValidateOptionalRateBasis(cashFlowBasis, discountBasis fin.InflationBasis) error {
	if cashFlowBasis == "" && discountBasis == "" {
		return nil
	}
	return ValidateRateBasis(cashFlowBasis, discountBasis)
}

// InflationConsistencyWarning reports when historical inputs and forecast
// assumptions use different explicitly identified price bases.
func InflationConsistencyWarning(history, forecast fin.InflationBasis) *fin.Warning {
	if history == "" && forecast == "" || history != "" && forecast != "" && history == forecast {
		return nil
	}
	if history == "" {
		return &fin.Warning{Code: "historical_inflation_basis_unspecified", Message: "Historical statement inflation basis is unspecified", Severity: fin.SeverityWarn}
	}
	if forecast == "" {
		return &fin.Warning{Code: "forecast_inflation_basis_unspecified", Message: "Forecast inflation basis is unspecified", Severity: fin.SeverityWarn}
	}
	return &fin.Warning{Code: "inflation_basis_transition", Message: fmt.Sprintf("Historical basis %q differs from forecast basis %q; confirm historical values were consistently restated", history, forecast), Severity: fin.SeverityWarn}
}
