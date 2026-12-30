// Copyright 2026 doguhanniltextra
// SPDX-License-Identifier: Apache-2.0

package valuation

import (
	"fmt"
	"math"

	"github.com/equilens/equilens/internal/fin"
)

// BetaMethod identifies the treatment applied to an equity beta.
type BetaMethod string

const (
	BetaRaw   BetaMethod = "raw"
	BetaBlume BetaMethod = "blume"
	BetaPeer  BetaMethod = "peer"
)

// CapitalStructureMethod determines debt and equity weights.
type CapitalStructureMethod string

const (
	CapitalTarget CapitalStructureMethod = "target"
	CapitalMarket CapitalStructureMethod = "market"
	CapitalBook   CapitalStructureMethod = "book"
)

// CostOfCapitalInputs contains annual decimal rate inputs. For BetaPeer, Beta
// is the peer's levered beta and PeerDebtToEquity/PeerTaxRate describe that
// peer's capital structure; the result unleverages then releverages it using
// the target debt-to-equity ratio. Tax rates are decimal fractions in [0,1].
type CostOfCapitalInputs struct {
	RiskFreeRate        float64
	EquityRiskPremium   float64
	CountryRiskPremium  float64
	SizePremium         float64
	PreTaxCostOfDebt    float64
	TaxRate             float64
	BetaMethod          BetaMethod
	Beta                float64
	PeerDebtToEquity    float64
	PeerTaxRate         float64
	ReleverBeta         bool
	CapitalMethod       CapitalStructureMethod
	TargetDebtToCapital float64
	MarketDebt          float64
	MarketEquity        float64
}

// CostOfCapitalResult exposes computed rates and their deterministic audit trace.
type CostOfCapitalResult struct {
	CostOfEquity       float64         `json:"cost_of_equity"`
	CountryRiskPremium float64         `json:"country_risk_premium"`
	AfterTaxCostOfDebt float64         `json:"after_tax_cost_of_debt"`
	DebtWeight         float64         `json:"debt_weight"`
	EquityWeight       float64         `json:"equity_weight"`
	AdjustedBeta       float64         `json:"adjusted_beta"`
	WACC               float64         `json:"wacc"`
	Trace              []fin.TraceStep `json:"trace"`
}

// CalculateCostOfCapital computes CAPM, after-tax debt cost, and WACC. All
// rates and weights use decimal fractions. Market weights require non-negative
// market debt/equity and a strictly positive total; a zero debt or equity
// balance is supported. Non-finite intermediate results are rejected.
func CalculateCostOfCapital(in CostOfCapitalInputs) (CostOfCapitalResult, error) {
	finiteFields := []struct {
		name  string
		value float64
	}{
		{"risk-free rate", in.RiskFreeRate}, {"equity risk premium", in.EquityRiskPremium}, {"country risk premium", in.CountryRiskPremium}, {"size premium", in.SizePremium}, {"pre-tax cost of debt", in.PreTaxCostOfDebt}, {"tax rate", in.TaxRate}, {"beta", in.Beta}, {"peer debt-to-equity", in.PeerDebtToEquity}, {"peer tax rate", in.PeerTaxRate}, {"target debt-to-capital", in.TargetDebtToCapital}, {"market debt", in.MarketDebt}, {"market equity", in.MarketEquity},
	}
	for _, f := range finiteFields {
		if !finite(f.value) {
			return CostOfCapitalResult{}, fmt.Errorf("%w: %s must be finite", fin.ErrInvalidValue, f.name)
		}
	}
	if in.EquityRiskPremium < 0 || in.CountryRiskPremium < 0 || in.SizePremium < 0 || in.PreTaxCostOfDebt < 0 {
		return CostOfCapitalResult{}, fmt.Errorf("%w: premiums and cost of debt must be non-negative", fin.ErrInvalidValue)
	}
	if in.TaxRate < 0 || in.TaxRate > 1 || in.PeerTaxRate < 0 || in.PeerTaxRate > 1 {
		return CostOfCapitalResult{}, fmt.Errorf("%w: tax rates must be in [0,1]", fin.ErrInvalidValue)
	}
	if in.Beta < 0 || in.PeerDebtToEquity < 0 {
		return CostOfCapitalResult{}, fmt.Errorf("%w: beta and peer debt-to-equity must be non-negative", fin.ErrInvalidValue)
	}

	beta := in.Beta
	trace := []fin.TraceStep{{Name: "beta_input", Description: "Input equity beta", Formula: "beta", Value: beta, Unit: "multiple"}}
	switch in.BetaMethod {
	case BetaRaw:
	case BetaBlume:
		beta = 0.67*beta + 0.33
		trace = append(trace, fin.TraceStep{Name: "beta_blume", Description: "Blume-adjusted equity beta", Formula: "0.67 × raw beta + 0.33", Value: beta, Unit: "multiple"})
	case BetaPeer:
		unlevered := beta / (1 + (1-in.PeerTaxRate)*in.PeerDebtToEquity)
		trace = append(trace, fin.TraceStep{Name: "beta_unlevered", Description: "Peer beta with peer financial leverage removed", Formula: "peer beta / (1 + (1 - peer tax) × peer D/E)", Value: unlevered, Unit: "multiple"})
		if in.ReleverBeta {
			targetDTE, err := targetDebtToEquity(in)
			if err != nil {
				return CostOfCapitalResult{}, err
			}
			beta = unlevered * (1 + (1-in.TaxRate)*targetDTE)
			trace = append(trace, fin.TraceStep{Name: "beta_relevered", Description: "Peer unlevered beta relevered to target capital structure", Formula: "unlevered beta × (1 + (1 - target tax) × target D/E)", Value: beta, Unit: "multiple"})
		} else {
			beta = unlevered
		}
	default:
		return CostOfCapitalResult{}, fmt.Errorf("%w: unknown beta method %q", fin.ErrInvalidValue, in.BetaMethod)
	}
	if !finite(beta) {
		return CostOfCapitalResult{}, fmt.Errorf("%w: adjusted beta is not finite", fin.ErrInvalidValue)
	}
	ke := in.RiskFreeRate + beta*in.EquityRiskPremium + in.CountryRiskPremium + in.SizePremium
	kd := in.PreTaxCostOfDebt * (1 - in.TaxRate)
	debtWeight, equityWeight, err := capitalWeights(in)
	if err != nil {
		return CostOfCapitalResult{}, err
	}
	wacc := equityWeight*ke + debtWeight*kd
	for _, f := range []struct {
		name  string
		value float64
	}{{"cost of equity", ke}, {"after-tax cost of debt", kd}, {"WACC", wacc}} {
		if !finite(f.value) {
			return CostOfCapitalResult{}, fmt.Errorf("%w: computed %s is not finite", fin.ErrInvalidValue, f.name)
		}
	}
	trace = append(trace,
		fin.TraceStep{Name: "country_risk_premium", Description: "Separately reported country risk premium included in cost of equity", Formula: "country risk premium input", Value: in.CountryRiskPremium, Unit: "annual decimal"},
		fin.TraceStep{Name: "cost_of_equity", Description: "CAPM cost of equity including optional premia", Formula: "risk-free + beta × ERP + country premium + size premium", Value: ke, Unit: "annual decimal"},
		fin.TraceStep{Name: "after_tax_cost_of_debt", Description: "After-tax cost of debt", Formula: "pre-tax cost of debt × (1 - tax rate)", Value: kd, Unit: "annual decimal"},
		fin.TraceStep{Name: "debt_weight", Description: "Debt share of total capital", Formula: "debt / (debt + equity)", Value: debtWeight, Unit: "weight"},
		fin.TraceStep{Name: "equity_weight", Description: "Equity share of total capital", Formula: "equity / (debt + equity)", Value: equityWeight, Unit: "weight"},
		fin.TraceStep{Name: "wacc", Description: "Weighted average cost of capital", Formula: "equity weight × cost of equity + debt weight × after-tax debt cost", Value: wacc, Unit: "annual decimal"},
	)
	return CostOfCapitalResult{CostOfEquity: ke, CountryRiskPremium: in.CountryRiskPremium, AfterTaxCostOfDebt: kd, DebtWeight: debtWeight, EquityWeight: equityWeight, AdjustedBeta: beta, WACC: wacc, Trace: trace}, nil
}

// ValidateTerminalSpread enforces the shared Gordon terminal condition WACC > g.
func ValidateTerminalSpread(wacc, growth float64) error {
	if !finite(wacc) || !finite(growth) {
		return fmt.Errorf("%w: WACC and terminal growth must be finite", fin.ErrInvalidValue)
	}
	if wacc <= growth {
		return fmt.Errorf("%w: WACC (%g) must be greater than terminal growth (%g)", fin.ErrInvalidValue, wacc, growth)
	}
	return nil
}

func capitalWeights(in CostOfCapitalInputs) (float64, float64, error) {
	switch in.CapitalMethod {
	case CapitalTarget, CapitalBook:
		if in.TargetDebtToCapital < 0 || in.TargetDebtToCapital > 1 {
			return 0, 0, fmt.Errorf("%w: target debt-to-capital must be in [0,1]", fin.ErrInvalidValue)
		}
		return in.TargetDebtToCapital, 1 - in.TargetDebtToCapital, nil
	case CapitalMarket:
		if in.MarketDebt < 0 || in.MarketEquity < 0 || in.MarketDebt+in.MarketEquity <= 0 {
			return 0, 0, fmt.Errorf("%w: market debt and equity must be non-negative with positive total", fin.ErrInvalidValue)
		}
		total := in.MarketDebt + in.MarketEquity
		if !finite(total) {
			return 0, 0, fmt.Errorf("%w: total market capital must be finite", fin.ErrInvalidValue)
		}
		return in.MarketDebt / total, in.MarketEquity / total, nil
	default:
		return 0, 0, fmt.Errorf("%w: unknown capital structure method %q", fin.ErrInvalidValue, in.CapitalMethod)
	}
}

func targetDebtToEquity(in CostOfCapitalInputs) (float64, error) {
	var debt, equity float64
	switch in.CapitalMethod {
	case CapitalTarget, CapitalBook:
		if in.TargetDebtToCapital < 0 || in.TargetDebtToCapital >= 1 {
			return 0, fmt.Errorf("%w: relevering requires target debt-to-capital in [0,1)", fin.ErrInvalidValue)
		}
		return in.TargetDebtToCapital / (1 - in.TargetDebtToCapital), nil
	case CapitalMarket:
		debt, equity = in.MarketDebt, in.MarketEquity
		if equity <= 0 || !finite(debt+equity) {
			return 0, fmt.Errorf("%w: relevering requires positive market equity", fin.ErrInvalidValue)
		}
		return debt / equity, nil
	default:
		return 0, fmt.Errorf("%w: unknown capital structure method %q", fin.ErrInvalidValue, in.CapitalMethod)
	}
}

func finite(v float64) bool { return !math.IsNaN(v) && !math.IsInf(v, 0) }
