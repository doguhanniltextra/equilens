// Copyright 2026 doguhanniltextra
// SPDX-License-Identifier: Apache-2.0

package valuation

import (
	"fmt"
	"math"

	"github.com/equilens/equilens/internal/fin"
)

// DDMInputs describes dividends and annual equity discount assumptions. D0 is
// the most recent paid dividend; forecasts begin with D1. Share counts are
// absolute shares and dividends are currency per share per year.
type DDMInputs struct {
	Currency          fin.Currency
	CashFlowBasis     fin.InflationBasis
	DiscountBasis     fin.InflationBasis
	D0                float64
	RequiredReturn    float64
	TerminalGrowth    float64
	Dividends         []float64
	HighGrowth        float64
	LowGrowth         float64
	HalfLife          float64
	DilutedShares     float64
	NetIncomePerShare float64
	DividendHistory   []float64
}

// CalculateGordonDDM values a dividend stream growing perpetually at TerminalGrowth.
func CalculateGordonDDM(in DDMInputs) (ValuationResult, error) {
	if err := validateDDM(in); err != nil {
		return ValuationResult{}, err
	}
	if err := ValidateTerminalSpread(in.RequiredReturn, in.TerminalGrowth); err != nil {
		return ValuationResult{}, err
	}
	d1 := in.D0 * (1 + in.TerminalGrowth)
	price := d1 / (in.RequiredReturn - in.TerminalGrowth)
	trace := []fin.TraceStep{traceValue("dividend_d0", "Most recent annual dividend per share", "D0", in.D0, in.Currency), traceValue("dividend_d1", "Next annual dividend per share", "D0 × (1 + g)", d1, in.Currency), fin.TraceStep{Name: "required_return", Description: "Annual required return on equity", Formula: "r", Value: in.RequiredReturn, Unit: "annual decimal"}, fin.TraceStep{Name: "terminal_growth", Description: "Annual perpetual dividend growth", Formula: "g", Value: in.TerminalGrowth, Unit: "annual decimal"}, traceValue("ddm_price", "Gordon dividend discount value per share", "D1 / (r - g)", price, in.Currency)}
	result := ddmResult("ddm_gordon", price, in, trace)
	if err := result.Validate(); err != nil {
		return ValuationResult{}, err
	}
	return result, nil
}

// CalculateTwoStageDDM values explicit D1..Dn dividends and a stable-growth
// terminal value based on Dn+1 = Dn × (1 + TerminalGrowth).
func CalculateTwoStageDDM(in DDMInputs) (ValuationResult, error) {
	if err := validateDDM(in); err != nil {
		return ValuationResult{}, err
	}
	if len(in.Dividends) == 0 {
		return ValuationResult{}, invalidDCF("two-stage DDM requires at least one explicit dividend")
	}
	if err := ValidateTerminalSpread(in.RequiredReturn, in.TerminalGrowth); err != nil {
		return ValuationResult{}, err
	}
	trace := make([]fin.TraceStep, 0, len(in.Dividends)+5)
	pv := 0.0
	for i, d := range in.Dividends {
		if !finite(d) || d < 0 {
			return ValuationResult{}, invalidDCF(fmt.Sprintf("dividend D%d must be finite and non-negative", i+1))
		}
		term := float64(i + 1)
		value := d / math.Pow(1+in.RequiredReturn, term)
		if !finite(value) {
			return ValuationResult{}, invalidDCF("discounted dividend is not finite")
		}
		pv += value
		trace = append(trace, traceValue(fmt.Sprintf("dividend_d%d", i+1), "Explicit forecast dividend per share", fmt.Sprintf("D%d / (1 + r)^%d", i+1, i+1), d, in.Currency), traceValue(fmt.Sprintf("pv_dividend_d%d", i+1), "Present value of explicit dividend", fmt.Sprintf("D%d / (1 + r)^%d", i+1, i+1), value, in.Currency))
	}
	last := in.Dividends[len(in.Dividends)-1]
	dn1 := last * (1 + in.TerminalGrowth)
	tv := dn1 / (in.RequiredReturn - in.TerminalGrowth)
	pvtv := tv / math.Pow(1+in.RequiredReturn, float64(len(in.Dividends)))
	price := pv + pvtv
	for _, v := range []float64{dn1, tv, pvtv, price} {
		if !finite(v) {
			return ValuationResult{}, invalidDCF("two-stage DDM output is not finite")
		}
	}
	trace = append(trace, traceValue("terminal_dividend", "First stable-growth dividend per share", "Dn × (1 + g)", dn1, in.Currency), traceValue("terminal_value", "Stable-growth terminal value per share", "Dn+1 / (r - g)", tv, in.Currency), traceValue("pv_terminal_value", "Present value of terminal value", "TV / (1 + r)^n", pvtv, in.Currency), traceValue("ddm_price", "Two-stage dividend discount value per share", "PV explicit dividends + PV terminal value", price, in.Currency))
	result := ddmResult("ddm_two_stage", price, in, trace)
	if err := result.Validate(); err != nil {
		return ValuationResult{}, err
	}
	return result, nil
}

// CalculateHModelDDM values dividends under a linearly fading growth rate.
// HalfLife is H in years, and HighGrowth fades toward LowGrowth over 2H years.
func CalculateHModelDDM(in DDMInputs) (ValuationResult, error) {
	if err := validateDDM(in); err != nil {
		return ValuationResult{}, err
	}
	if !finite(in.HighGrowth) || !finite(in.LowGrowth) || !finite(in.HalfLife) || in.HalfLife <= 0 {
		return ValuationResult{}, invalidDCF("H-model growth rates must be finite and half-life must be > 0")
	}
	if err := ValidateTerminalSpread(in.RequiredReturn, in.LowGrowth); err != nil {
		return ValuationResult{}, err
	}
	base := in.D0 * (1 + in.LowGrowth)
	fade := in.D0 * in.HalfLife * (in.HighGrowth - in.LowGrowth)
	price := (base + fade) / (in.RequiredReturn - in.LowGrowth)
	trace := []fin.TraceStep{traceValue("dividend_d0", "Most recent annual dividend per share", "D0", in.D0, in.Currency), fin.TraceStep{Name: "high_growth", Description: "Initial short-term dividend growth", Formula: "gS", Value: in.HighGrowth, Unit: "annual decimal"}, fin.TraceStep{Name: "low_growth", Description: "Stable dividend growth", Formula: "gL", Value: in.LowGrowth, Unit: "annual decimal"}, fin.TraceStep{Name: "half_life", Description: "Half the linear fade period", Formula: "H", Value: in.HalfLife, Unit: "years"}, traceValue("h_model_price", "H-model dividend discount value per share", "[D0(1+gL) + D0H(gS-gL)] / (r-gL)", price, in.Currency)}
	if !finite(price) {
		return ValuationResult{}, invalidDCF("H-model value is not finite")
	}
	result := ddmResult("ddm_h_model", price, in, trace)
	if err := result.Validate(); err != nil {
		return ValuationResult{}, err
	}
	return result, nil
}

func validateDDM(in DDMInputs) error {
	if err := in.Currency.Validate(); err != nil {
		return err
	}
	if err := ValidateOptionalRateBasis(in.CashFlowBasis, in.DiscountBasis); err != nil {
		return err
	}
	for _, f := range []struct {
		name string
		v    float64
	}{{"D0", in.D0}, {"required return", in.RequiredReturn}, {"terminal growth", in.TerminalGrowth}, {"diluted shares", in.DilutedShares}, {"net income per share", in.NetIncomePerShare}} {
		if !finite(f.v) {
			return invalidDCF(f.name + " must be finite")
		}
	}
	if in.D0 < 0 {
		return invalidDCF("D0 must be non-negative")
	}
	if in.RequiredReturn <= -1 {
		return invalidDCF("required return must be > -1")
	}
	if in.TerminalGrowth <= -1 {
		return invalidDCF("terminal growth must be > -1")
	}
	if in.DilutedShares <= 0 {
		return invalidDCF("diluted shares must be > 0")
	}
	for i, v := range in.DividendHistory {
		if !finite(v) || v < 0 {
			return invalidDCF(fmt.Sprintf("dividend history[%d] must be finite and non-negative", i))
		}
	}
	return nil
}
func ddmResult(method string, price float64, in DDMInputs, trace []fin.TraceStep) ValuationResult {
	result := ValuationResult{Method: method, EnterpriseValue: 0, EquityValue: price * in.DilutedShares, PerShare: price, Currency: in.Currency, InflationBasis: in.CashFlowBasis, Assumptions: map[string]any{"required_return": in.RequiredReturn, "diluted_shares": in.DilutedShares}, Trace: trace}
	if in.CashFlowBasis == "" && in.DiscountBasis == "" {
		result.Warnings = append(result.Warnings, warning("inflation_basis_unspecified", "Dividend and required-return bases are unspecified"))
	}
	if in.D0 == 0 || (in.NetIncomePerShare != 0 && in.D0/in.NetIncomePerShare < .01) {
		result.Warnings = append(result.Warnings, warning("ddm_low_payout", "Dividend payout is zero or below 1% of net income per share"))
	}
	if len(in.DividendHistory) >= 2 {
		min, max := in.DividendHistory[0], in.DividendHistory[0]
		for _, v := range in.DividendHistory[1:] {
			if v < min {
				min = v
			}
			if v > max {
				max = v
			}
		}
		if max > 0 && min/max < .5 {
			result.Warnings = append(result.Warnings, warning("ddm_volatile_dividends", "Dividend history varies by more than 50% of its maximum"))
		}
	}
	return result
}

// CalculateResidualIncome values book value plus discounted residual income.
// Dividends support the clean-surplus roll-forward; a reported ending book
// value differing beyond tolerance creates a warning, not a silent correction.
type ResidualIncomeInputs struct {
	Currency                fin.Currency
	CashFlowBasis           fin.InflationBasis
	DiscountBasis           fin.InflationBasis
	OpeningBookValue        float64
	NetIncome               []float64
	Dividends               []float64
	RequiredReturn          float64
	TerminalGrowth          float64
	ReportedEndingBookValue *float64
	CleanSurplusTolerance   float64
	DilutedShares           float64
}

// CalculateResidualIncome applies RI_t = NI_t - r × BV_(t-1), rolls book value
// forward with NI less dividends, and discounts a Gordon residual-income TV.
func CalculateResidualIncome(in ResidualIncomeInputs) (ValuationResult, error) {
	if err := in.Currency.Validate(); err != nil {
		return ValuationResult{}, err
	}
	if err := ValidateOptionalRateBasis(in.CashFlowBasis, in.DiscountBasis); err != nil {
		return ValuationResult{}, err
	}
	if len(in.NetIncome) == 0 {
		return ValuationResult{}, invalidDCF("residual income requires at least one forecast net income")
	}
	for _, f := range []struct {
		name string
		v    float64
	}{{"opening book value", in.OpeningBookValue}, {"required return", in.RequiredReturn}, {"terminal growth", in.TerminalGrowth}, {"clean-surplus tolerance", in.CleanSurplusTolerance}, {"diluted shares", in.DilutedShares}} {
		if !finite(f.v) {
			return ValuationResult{}, invalidDCF(f.name + " must be finite")
		}
	}
	if in.OpeningBookValue < 0 || in.DilutedShares <= 0 || in.RequiredReturn <= -1 || in.TerminalGrowth <= -1 || in.CleanSurplusTolerance < 0 {
		return ValuationResult{}, invalidDCF("book value, shares, return, growth, or tolerance is outside its valid range")
	}
	if err := ValidateTerminalSpread(in.RequiredReturn, in.TerminalGrowth); err != nil {
		return ValuationResult{}, err
	}
	if len(in.Dividends) != 0 && len(in.Dividends) != len(in.NetIncome) {
		return ValuationResult{}, invalidDCF("dividend schedule must be empty or match forecast net income length")
	}
	book := in.OpeningBookValue
	pv := 0.0
	trace := []fin.TraceStep{traceValue("opening_book_value", "Opening book value of equity", "BV0", book, in.Currency)}
	residuals := make([]float64, len(in.NetIncome))
	for i, ni := range in.NetIncome {
		if !finite(ni) {
			return ValuationResult{}, invalidDCF(fmt.Sprintf("net income[%d] must be finite", i))
		}
		div := 0.0
		if len(in.Dividends) > 0 {
			div = in.Dividends[i]
		}
		if !finite(div) || div < 0 {
			return ValuationResult{}, invalidDCF(fmt.Sprintf("dividends[%d] must be finite and non-negative", i))
		}
		charge := in.RequiredReturn * book
		ri := ni - charge
		residuals[i] = ri
		present := ri / math.Pow(1+in.RequiredReturn, float64(i+1))
		if !finite(present) {
			return ValuationResult{}, invalidDCF("residual income present value is not finite")
		}
		pv += present
		trace = append(trace, traceValue(fmt.Sprintf("equity_charge_%d", i+1), "Equity charge on opening book value", "r × BV_(t-1)", charge, in.Currency), traceValue(fmt.Sprintf("residual_income_%d", i+1), "Residual income", "net income - equity charge", ri, in.Currency), traceValue(fmt.Sprintf("pv_residual_income_%d", i+1), "Present value of residual income", "RI_t / (1 + r)^t", present, in.Currency))
		book += ni - div
		if !finite(book) {
			return ValuationResult{}, invalidDCF("book value roll-forward is not finite")
		}
	}
	last := residuals[len(residuals)-1]
	tv := last * (1 + in.TerminalGrowth) / (in.RequiredReturn - in.TerminalGrowth)
	pvtv := tv / math.Pow(1+in.RequiredReturn, float64(len(in.NetIncome)))
	equity := in.OpeningBookValue + pv + pvtv
	perShare := equity / in.DilutedShares
	if !finite(tv) || !finite(pvtv) || !finite(equity) || !finite(perShare) {
		return ValuationResult{}, invalidDCF("residual income valuation output is not finite")
	}
	trace = append(trace, traceValue("ending_book_value", "Ending book value from clean-surplus roll-forward", "BV_(t-1) + NI_t - dividends_t", book, in.Currency), traceValue("terminal_residual_income", "Terminal residual income", "RI_N × (1 + g)", last*(1+in.TerminalGrowth), in.Currency), traceValue("terminal_value", "Residual-income terminal value", "RI_(N+1) / (r - g)", tv, in.Currency), traceValue("pv_terminal_value", "Present value of terminal residual income", "TV / (1 + r)^N", pvtv, in.Currency), traceValue("equity_value", "Equity value", "opening book + PV residual income + PV terminal value", equity, in.Currency), fin.TraceStep{Name: "per_share_value", Description: "Equity value per diluted share", Formula: "equity value / diluted shares", Value: perShare, Unit: string(in.Currency) + "/share"})
	result := ValuationResult{Method: "residual_income", EquityValue: equity, PerShare: perShare, Currency: in.Currency, InflationBasis: in.CashFlowBasis, Assumptions: map[string]any{"required_return": in.RequiredReturn, "terminal_growth": in.TerminalGrowth, "diluted_shares": in.DilutedShares}, Trace: trace}
	if in.CashFlowBasis == "" && in.DiscountBasis == "" {
		result.Warnings = append(result.Warnings, warning("inflation_basis_unspecified", "Net-income and cost-of-equity bases are unspecified"))
	}
	if in.ReportedEndingBookValue != nil {
		if !finite(*in.ReportedEndingBookValue) {
			return ValuationResult{}, invalidDCF("reported ending book value must be finite")
		}
		if math.Abs(book-*in.ReportedEndingBookValue) > in.CleanSurplusTolerance*math.Max(1, math.Abs(book)) {
			result.Warnings = append(result.Warnings, warning("clean_surplus_mismatch", "Reported ending book value differs from the clean-surplus roll-forward"))
		}
		result.Trace = append(result.Trace, traceValue("reported_ending_book_value", "Reported ending book value for clean-surplus check", "reported BV_N", *in.ReportedEndingBookValue, in.Currency))
	}
	if err := result.Validate(); err != nil {
		return ValuationResult{}, err
	}
	return result, nil
}
