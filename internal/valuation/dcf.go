// Copyright 2026 doguhanniltextra
// SPDX-License-Identifier: Apache-2.0

package valuation

import (
	"fmt"
	"math"

	"github.com/equilens/equilens/internal/config"
	"github.com/equilens/equilens/internal/fin"
)

// CashFlowType selects whether the model discounts firm cash flow at WACC or
// equity cash flow at the cost of equity.
type CashFlowType string

const (
	CashFlowFCFF CashFlowType = "fcff"
	CashFlowFCFE CashFlowType = "fcfe"
)

// DCFInputs contains the base-year data and model assumptions. Monetary
// amounts are all in Currency and share counts are absolute shares. For FCFE,
// Interest and NetBorrowing are optional annual schedules for forecast plus
// fade years; omitted entries represent zero. A negative net borrowing value
// means net repayment. FCFE with exit-multiple terminal value is rejected
// because the configured EBITDA multiple implies enterprise value and no
// terminal debt bridge is supplied.
type DCFInputs struct {
	Config                     config.DCFConfig   `json:"config"`
	CashFlow                   CashFlowType       `json:"cash_flow"`
	Currency                   fin.Currency       `json:"currency"`
	CashFlowBasis              fin.InflationBasis `json:"cash_flow_basis,omitempty"`
	DiscountBasis              fin.InflationBasis `json:"discount_basis,omitempty"`
	HistoricalBasis            fin.InflationBasis `json:"historical_basis,omitempty"`
	BaseRevenue                float64            `json:"base_revenue"`
	BaseNWCToSales             *float64           `json:"base_nwc_to_sales,omitempty"`
	TaxRate                    float64            `json:"tax_rate"`
	DiscountRate               float64            `json:"discount_rate"`
	CostOfEquity               float64            `json:"cost_of_equity,omitempty"`
	Debt                       float64            `json:"debt,omitempty"`
	Cash                       float64            `json:"cash,omitempty"`
	MinorityInterest           float64            `json:"minority_interest,omitempty"`
	PreferredEquity            float64            `json:"preferred_equity,omitempty"`
	NonOperatingAssets         float64            `json:"non_operating_assets,omitempty"`
	DilutedShares              float64            `json:"diluted_shares"`
	CurrentPrice               *float64           `json:"current_price,omitempty"`
	Interest                   []float64          `json:"interest,omitempty"`
	NetBorrowing               []float64          `json:"net_borrowing,omitempty"`
	LongRunGDPGrowth           *float64           `json:"long_run_gdp_growth,omitempty"`
	ROIC                       *float64           `json:"roic,omitempty"`
	ReinvestmentRate           *float64           `json:"reinvestment_rate,omitempty"`
	GrowthConsistencyTolerance float64            `json:"growth_consistency_tolerance,omitempty"`
}

// MaxDCFYears bounds caller-controlled forecast allocations and work. A
// thousand annual periods is far beyond a useful corporate forecast horizon.
const MaxDCFYears = 1000

// DCFYear is one explicit or fade-year operating forecast. DiscountExponent
// uses t for annual convention and t-0.5 for mid-year convention.
type DCFYear struct {
	Year             int     `json:"year"`
	Phase            string  `json:"phase"`
	Revenue          float64 `json:"revenue"`
	RevenueGrowth    float64 `json:"revenue_growth"`
	EBIT             float64 `json:"ebit"`
	DandA            float64 `json:"d_and_a"`
	EBITDA           float64 `json:"ebitda"`
	CapEx            float64 `json:"cap_ex"`
	ChangeNWC        float64 `json:"change_nwc"`
	FCFF             float64 `json:"fcff"`
	Interest         float64 `json:"interest"`
	NetBorrowing     float64 `json:"net_borrowing"`
	FCFE             float64 `json:"fcfe"`
	DiscountExponent float64 `json:"discount_exponent"`
	PresentValue     float64 `json:"present_value"`
}

// DCFAlternative contains a second terminal method's independently bridged
// result when Terminal.Method is "both".
type DCFAlternative struct {
	Method                 string          `json:"method"`
	TerminalValue          float64         `json:"terminal_value"`
	PresentValueOfTerminal float64         `json:"present_value_of_terminal"`
	Result                 ValuationResult `json:"result"`
}

// MarginOfSafetyStatus labels a valuation relative to the current market price.
type MarginOfSafetyStatus string

const (
	MarginOfSafetyUndervalued MarginOfSafetyStatus = "undervalued"
	MarginOfSafetyFair        MarginOfSafetyStatus = "fair"
	MarginOfSafetyOvervalued  MarginOfSafetyStatus = "overvalued"
)

const fairValueTolerance = 0.02

// MarginOfSafety compares a DCF per-share value to a caller-supplied current
// market price in the same currency. Rates are decimal fractions (0.20 = 20%).
// MarginOfSafetyPct is nil when PerShareValue <= 0 because dividing by zero or
// a negative fair value would produce an undefined or inverted percentage.
type MarginOfSafety struct {
	CurrentPrice      float64              `json:"current_price"`
	PerShareValue     float64              `json:"per_share_value"`
	Currency          fin.Currency         `json:"currency"`
	UpsidePct         float64              `json:"upside_pct"`
	MarginOfSafetyPct *float64             `json:"margin_of_safety_pct,omitempty"`
	Status            MarginOfSafetyStatus `json:"status"`
}

// CalculateMarginOfSafety compares perShare against currentPrice in the same
// currency and returns upside, margin of safety, and a valuation label.
func CalculateMarginOfSafety(perShare, currentPrice float64, currency fin.Currency) (MarginOfSafety, error) {
	if err := currency.Validate(); err != nil {
		return MarginOfSafety{}, err
	}
	if !finite(perShare) {
		return MarginOfSafety{}, invalidDCF("per-share value must be finite")
	}
	if !finite(currentPrice) || currentPrice <= 0 {
		return MarginOfSafety{}, invalidDCF("current price must be finite and > 0")
	}
	upside := (perShare - currentPrice) / currentPrice
	if !finite(upside) {
		return MarginOfSafety{}, invalidDCF("upside percentage is not finite")
	}
	mos := MarginOfSafety{
		CurrentPrice:  currentPrice,
		PerShareValue: perShare,
		Currency:      currency,
		UpsidePct:     upside,
	}
	if perShare > 0 {
		pct := (perShare - currentPrice) / perShare
		if !finite(pct) {
			return MarginOfSafety{}, invalidDCF("margin of safety percentage is not finite")
		}
		mos.MarginOfSafetyPct = &pct
	}
	switch {
	case perShare <= 0:
		mos.Status = MarginOfSafetyOvervalued
	case math.Abs(upside) <= fairValueTolerance:
		mos.Status = MarginOfSafetyFair
	case upside > fairValueTolerance:
		mos.Status = MarginOfSafetyUndervalued
	default:
		mos.Status = MarginOfSafetyOvervalued
	}
	return mos, nil
}

// DCFResult includes the common valuation contract plus forecasts and terminal
// diagnostics. For FCFE, Valuation.EnterpriseValue is zero because the model
// directly discounts equity cash flows; Valuation.EquityValue is the output.
type DCFResult struct {
	Valuation              ValuationResult `json:"valuation"`
	Forecast               []DCFYear       `json:"forecast"`
	TerminalValue          float64         `json:"terminal_value"`
	PresentValueOfTerminal float64         `json:"present_value_of_terminal"`
	TerminalValueShare     *float64        `json:"terminal_value_share,omitempty"`
	ImpliedExitMultiple    *float64        `json:"implied_exit_multiple,omitempty"`
	ImpliedTerminalGrowth  *float64        `json:"implied_terminal_growth,omitempty"`
	MarginOfSafety         *MarginOfSafety `json:"margin_of_safety,omitempty"`
	Alternative            *DCFAlternative `json:"alternative,omitempty"`
}

// CalculateDCF projects FCFF or FCFE from the typed DCF configuration and
// discounts the forecast and terminal value. Revenue growth fades linearly to
// terminal growth over FadeYears; other operating drivers hold their final
// explicit-year value through the fade. Driver vectors cover ForecastYears.
// With Terminal.Method "both", Gordon is the primary result and exit multiple
// is reported as Alternative. FCFE supports Gordon terminal value only.
func CalculateDCF(in DCFInputs) (DCFResult, error) {
	return calculateDCF(in, true)
}

// calculateDCF optionally skips the audit trace for internal Monte Carlo draws.
// Public calculations always use CalculateDCF and retain their full trace.
func calculateDCF(in DCFInputs, includeTrace bool) (DCFResult, error) {
	if err := validateDCFInputs(in); err != nil {
		return DCFResult{}, err
	}
	cfg := in.Config
	forecastYears := cfg.ForecastYears
	totalYears := forecastYears + cfg.FadeYears
	growth, err := resolveDriver(cfg.Drivers.RevenueGrowth, forecastYears)
	if err != nil {
		return DCFResult{}, fmt.Errorf("revenue growth: %w", err)
	}
	margin, err := resolveDriver(cfg.Drivers.EBITMargin, forecastYears)
	if err != nil {
		return DCFResult{}, fmt.Errorf("EBIT margin: %w", err)
	}
	capexRatio, err := resolveDriver(cfg.Drivers.CapexToSales, forecastYears)
	if err != nil {
		return DCFResult{}, fmt.Errorf("capex-to-sales: %w", err)
	}
	nwcRatio, err := resolveDriver(cfg.Drivers.NWCToSales, forecastYears)
	if err != nil {
		return DCFResult{}, fmt.Errorf("NWC-to-sales: %w", err)
	}
	daRatio := make([]float64, forecastYears)
	if driverPresent(cfg.Drivers.DAToSales) {
		daRatio, err = resolveDriver(cfg.Drivers.DAToSales, forecastYears)
		if err != nil {
			return DCFResult{}, fmt.Errorf("D&A-to-sales: %w", err)
		}
	}
	if err := validateDriverValues("revenue growth", growth, -1, math.Inf(1), true); err != nil {
		return DCFResult{}, err
	}
	if err := validateDriverValues("EBIT margin", margin, math.Inf(-1), math.Inf(1), false); err != nil {
		return DCFResult{}, err
	}
	if err := validateDriverValues("capex-to-sales", capexRatio, 0, math.Inf(1), false); err != nil {
		return DCFResult{}, err
	}
	if err := validateDriverValues("NWC-to-sales", nwcRatio, math.Inf(-1), math.Inf(1), false); err != nil {
		return DCFResult{}, err
	}
	if err := validateDriverValues("D&A-to-sales", daRatio, 0, math.Inf(1), false); err != nil {
		return DCFResult{}, err
	}

	terminalGrowth := cfg.Terminal.Growth
	for i := forecastYears; i < totalYears; i++ {
		fraction := float64(i-forecastYears+1) / float64(cfg.FadeYears)
		growth = append(growth, growth[forecastYears-1]+(terminalGrowth-growth[forecastYears-1])*fraction)
		margin = append(margin, margin[forecastYears-1])
		capexRatio = append(capexRatio, capexRatio[forecastYears-1])
		nwcRatio = append(nwcRatio, nwcRatio[forecastYears-1])
		daRatio = append(daRatio, daRatio[forecastYears-1])
	}
	if in.BaseNWCToSales == nil {
		v := nwcRatio[0]
		in.BaseNWCToSales = &v
	}
	if !finite(*in.BaseNWCToSales) {
		return DCFResult{}, invalidDCF("base NWC-to-sales must be finite")
	}
	if err := validateSchedule("interest", in.Interest, totalYears); err != nil {
		return DCFResult{}, err
	}
	if err := validateSchedule("net borrowing", in.NetBorrowing, totalYears); err != nil {
		return DCFResult{}, err
	}

	forecast := make([]DCFYear, totalYears)
	var trace []fin.TraceStep
	if includeTrace {
		trace = make([]fin.TraceStep, 0, totalYears*10+8)
	}
	previousRevenue, previousNWC := in.BaseRevenue, in.BaseRevenue**in.BaseNWCToSales
	for i := 0; i < totalYears; i++ {
		revenue := previousRevenue * (1 + growth[i])
		ebit := revenue * margin[i]
		da := revenue * daRatio[i]
		capex := revenue * capexRatio[i]
		nwc := revenue * nwcRatio[i]
		deltaNWC := nwc - previousNWC
		fcff := ebit*(1-in.TaxRate) + da - capex - deltaNWC
		interest, borrowing := scheduleAt(in.Interest, i), scheduleAt(in.NetBorrowing, i)
		fcfe := fcff - interest*(1-in.TaxRate) + borrowing
		exponent := float64(i + 1)
		phase := "forecast"
		if i >= forecastYears {
			phase = "fade"
		}
		if cfg.MidYearConvention {
			exponent -= .5
		}
		cashFlow := fcff
		discountRate := in.DiscountRate
		if in.CashFlow == CashFlowFCFE {
			cashFlow, discountRate = fcfe, in.CostOfEquity
		}
		pv := cashFlow / math.Pow(1+discountRate, exponent)
		ebitda := ebit + da
		for _, v := range []float64{revenue, ebit, da, ebitda, capex, deltaNWC, fcff, fcfe, pv} {
			if !finite(v) {
				return DCFResult{}, invalidDCF(fmt.Sprintf("forecast year %d produced a non-finite value", i+1))
			}
		}
		forecast[i] = DCFYear{Year: i + 1, Phase: phase, Revenue: revenue, RevenueGrowth: growth[i], EBIT: ebit, DandA: da, EBITDA: ebitda, CapEx: capex, ChangeNWC: deltaNWC, FCFF: fcff, Interest: interest, NetBorrowing: borrowing, FCFE: fcfe, DiscountExponent: exponent, PresentValue: pv}
		if includeTrace {
			trace = append(trace,
				traceValue(fmt.Sprintf("year_%d_revenue", i+1), "Forecast revenue", "prior revenue × (1 + growth)", revenue, in.Currency),
				traceValue(fmt.Sprintf("year_%d_ebit", i+1), "Forecast EBIT", "revenue × EBIT margin", ebit, in.Currency),
				traceValue(fmt.Sprintf("year_%d_d_and_a", i+1), "Forecast depreciation and amortization", "revenue × D&A / sales", da, in.Currency),
				traceValue(fmt.Sprintf("year_%d_capex", i+1), "Forecast capital expenditure", "revenue × capex / sales", capex, in.Currency),
				traceValue(fmt.Sprintf("year_%d_change_nwc", i+1), "Forecast change in net working capital", "current NWC - previous NWC", deltaNWC, in.Currency),
				traceValue(fmt.Sprintf("year_%d_fcff", i+1), "Forecast free cash flow to firm", "EBIT × (1 - tax) + D&A - capex - change NWC", fcff, in.Currency),
				traceValue(fmt.Sprintf("year_%d_fcfe", i+1), "Forecast free cash flow to equity", "FCFF - interest × (1 - tax) + net borrowing", fcfe, in.Currency),
				fin.TraceStep{Name: fmt.Sprintf("year_%d_discount_exponent", i+1), Description: "Discount exponent for forecast period", Formula: "t (annual) or t - 0.5 (mid-year)", Value: exponent, Unit: "years"},
				traceValue(fmt.Sprintf("year_%d_present_value", i+1), "Present value of selected cash flow", "cash flow / (1 + discount rate)^exponent", pv, in.Currency),
			)
		}
		previousRevenue, previousNWC = revenue, nwc
	}

	last := forecast[len(forecast)-1]
	terminal, err := terminalValue(in, last)
	if err != nil {
		return DCFResult{}, err
	}
	terminalExponent := float64(totalYears)
	if cfg.MidYearConvention {
		terminalExponent -= .5
	}
	terminalRate := in.DiscountRate
	if in.CashFlow == CashFlowFCFE {
		terminalRate = in.CostOfEquity
	}
	pvTerminal := terminal / math.Pow(1+terminalRate, terminalExponent)
	if !finite(terminal) || !finite(pvTerminal) {
		return DCFResult{}, invalidDCF("terminal value or present value is not finite")
	}
	var forecastTrace []fin.TraceStep
	if includeTrace {
		trace = append(trace, fin.TraceStep{Name: "terminal_value", Description: "Terminal value at the end of the explicit and fade period", Formula: terminalFormula(in), Value: terminal, Unit: string(in.Currency)}, fin.TraceStep{Name: "terminal_discount_exponent", Description: "Discount exponent applied to terminal value", Formula: "N (annual) or N - 0.5 (mid-year)", Value: terminalExponent, Unit: "years"}, traceValue("present_value_of_terminal", "Present value of terminal value", "terminal value / (1 + discount rate)^exponent", pvTerminal, in.Currency))
		forecastTrace = append([]fin.TraceStep(nil), trace[:len(trace)-3]...)
	}

	operatingPV := sumPV(forecast)
	enterpriseValue, equityValue := 0.0, 0.0
	if in.CashFlow == CashFlowFCFF {
		enterpriseValue = operatingPV + pvTerminal
		equityValue = bridgeEquity(enterpriseValue, in)
	} else {
		equityValue = operatingPV + pvTerminal
	}
	perShare := equityValue / in.DilutedShares
	if !finite(operatingPV) || !finite(enterpriseValue) || !finite(equityValue) || !finite(perShare) {
		return DCFResult{}, invalidDCF("valuation output is not finite")
	}
	if in.CashFlow == CashFlowFCFF && includeTrace {
		trace = append(trace, traceValue("enterprise_value", "Present value of operating cash flows and terminal value", "PV of forecast FCFF + PV of terminal value", enterpriseValue, in.Currency))
		trace = appendEquityBridgeTrace(trace, in, equityValue)
	} else if in.CashFlow == CashFlowFCFE && includeTrace {
		trace = append(trace, traceValue("equity_value", "Present value of equity cash flows", "PV of forecast FCFE + PV of terminal value", equityValue, in.Currency))
	}
	if includeTrace {
		trace = append(trace, fin.TraceStep{Name: "diluted_shares", Description: "Diluted shares used for per-share value", Formula: "diluted share count", Value: in.DilutedShares, Unit: "shares"}, fin.TraceStep{Name: "per_share_value", Description: "Equity value per diluted share", Formula: "equity value / diluted shares", Value: perShare, Unit: string(in.Currency) + "/share"})
	}
	result := ValuationResult{Method: "dcf_" + string(in.CashFlow), EnterpriseValue: enterpriseValue, EquityValue: equityValue, PerShare: perShare, Currency: in.Currency, InflationBasis: in.CashFlowBasis, Assumptions: map[string]any{"cash_flow": string(in.CashFlow), "discount_rate": discountRateFor(in), "tax_rate": in.TaxRate, "terminal_method": string(cfg.Terminal.Method), "terminal_growth": terminalGrowth, "forecast_years": forecastYears, "fade_years": cfg.FadeYears, "mid_year_convention": cfg.MidYearConvention}, Trace: trace}
	out := DCFResult{Valuation: result, Forecast: forecast, TerminalValue: terminal, PresentValueOfTerminal: pvTerminal}
	if in.CashFlow == CashFlowFCFF && enterpriseValue > 0 {
		share := pvTerminal / enterpriseValue
		out.TerminalValueShare = &share
		if includeTrace {
			out.Valuation.Trace = append(out.Valuation.Trace, fin.TraceStep{Name: "terminal_value_share", Description: "Present value of terminal value as a share of enterprise value", Formula: "PV terminal value / enterprise value", Value: share, Unit: "fraction"})
		}
		if share > .75 {
			out.Valuation.Warnings = append(out.Valuation.Warnings, warning("terminal_value_concentration", "Present value of terminal value exceeds 75% of enterprise value"))
		}
	}
	if in.CashFlow == CashFlowFCFF && (cfg.Terminal.Method == config.TerminalGordon || cfg.Terminal.Method == config.TerminalBoth) && last.EBITDA != 0 {
		multiple := terminal / last.EBITDA
		if finite(multiple) {
			out.ImpliedExitMultiple = &multiple
			if includeTrace {
				out.Valuation.Trace = append(out.Valuation.Trace, fin.TraceStep{Name: "implied_exit_multiple", Description: "Exit multiple implied by Gordon terminal value", Formula: "Gordon terminal value / terminal EBITDA", Value: multiple, Unit: "multiple"})
			}
		}
	}
	if in.LongRunGDPGrowth != nil && terminalGrowth > *in.LongRunGDPGrowth {
		out.Valuation.Warnings = append(out.Valuation.Warnings, warning("terminal_growth_above_gdp", "Terminal growth exceeds the supplied long-run nominal GDP growth proxy"))
	}
	if in.ROIC != nil && in.ReinvestmentRate != nil {
		impliedGrowth := *in.ROIC * *in.ReinvestmentRate
		if !finite(impliedGrowth) {
			return DCFResult{}, invalidDCF("ROIC times reinvestment rate is not finite")
		}
		tolerance := in.GrowthConsistencyTolerance
		if tolerance == 0 {
			tolerance = .02
		}
		if math.Abs(impliedGrowth-terminalGrowth) > tolerance {
			out.Valuation.Warnings = append(out.Valuation.Warnings, warning("growth_reinvestment_mismatch", "Terminal growth differs from ROIC × reinvestment rate by more than the configured tolerance"))
		}
	}
	if in.CashFlowBasis == "" && in.DiscountBasis == "" {
		out.Valuation.Warnings = append(out.Valuation.Warnings, warning("inflation_basis_unspecified", "Cash-flow and discount-rate inflation bases are unspecified"))
	}
	if basisWarning := InflationConsistencyWarning(in.HistoricalBasis, in.CashFlowBasis); basisWarning != nil {
		out.Valuation.Warnings = append(out.Valuation.Warnings, *basisWarning)
	}
	if cfg.Terminal.Method == config.TerminalBoth {
		altTV, altErr := exitMultipleTerminal(in, last)
		if altErr != nil {
			return DCFResult{}, altErr
		}
		altPV := altTV / math.Pow(1+in.DiscountRate, terminalExponent)
		altEV := operatingPV + altPV
		altEquity := bridgeEquity(altEV, in)
		altPerShare := altEquity / in.DilutedShares
		if !finite(altPV) || !finite(altEV) || !finite(altEquity) || !finite(altPerShare) {
			return DCFResult{}, invalidDCF("exit-multiple valuation output is not finite")
		}
		var altTrace []fin.TraceStep
		if includeTrace {
			altTrace = append([]fin.TraceStep(nil), forecastTrace...)
			altTrace = append(altTrace, fin.TraceStep{Name: "terminal_value", Description: "Exit-multiple terminal value", Formula: "terminal EBITDA × exit multiple", Value: altTV, Unit: string(in.Currency)}, fin.TraceStep{Name: "terminal_discount_exponent", Description: "Discount exponent applied to terminal value", Formula: "N (annual) or N - 0.5 (mid-year)", Value: terminalExponent, Unit: "years"}, traceValue("present_value_of_terminal", "Present value of exit-multiple terminal value", "terminal value / (1 + WACC)^exponent", altPV, in.Currency), traceValue("enterprise_value", "Present value of operating cash flows and terminal value", "PV of forecast FCFF + PV of terminal value", altEV, in.Currency))
			altTrace = appendEquityBridgeTrace(altTrace, in, altEquity)
			altTrace = append(altTrace, fin.TraceStep{Name: "diluted_shares", Description: "Diluted shares used for per-share value", Formula: "diluted share count", Value: in.DilutedShares, Unit: "shares"}, fin.TraceStep{Name: "per_share_value", Description: "Equity value per diluted share", Formula: "equity value / diluted shares", Value: altPerShare, Unit: string(in.Currency) + "/share"})
		}
		alt := ValuationResult{Method: "dcf_fcff_exit_multiple", EnterpriseValue: altEV, EquityValue: altEquity, PerShare: altPerShare, Currency: in.Currency, Trace: altTrace}
		if err := alt.Validate(); err != nil {
			return DCFResult{}, err
		}
		out.Alternative = &DCFAlternative{Method: "exit_multiple", TerminalValue: altTV, PresentValueOfTerminal: altPV, Result: alt}
	}
	if in.CashFlow == CashFlowFCFF && (cfg.Terminal.Method == config.TerminalExitMultiple || cfg.Terminal.Method == config.TerminalBoth) {
		// For "both", compare the exit-multiple terminal value with Gordon's
		// implied growth; for exit-multiple alone, out.TerminalValue is the TV.
		exitTV := out.TerminalValue
		if out.Alternative != nil {
			exitTV = out.Alternative.TerminalValue
		}
		if exitTV+last.FCFF != 0 {
			implied := (exitTV*in.DiscountRate - last.FCFF) / (exitTV + last.FCFF)
			if finite(implied) {
				out.ImpliedTerminalGrowth = &implied
				if includeTrace {
					out.Valuation.Trace = append(out.Valuation.Trace, fin.TraceStep{Name: "implied_terminal_growth", Description: "Perpetual growth implied by exit-multiple terminal value", Formula: "(TV × discount rate - terminal FCFF) / (TV + terminal FCFF)", Value: implied, Unit: "annual decimal"})
				}
			}
		}
	}
	if in.CurrentPrice != nil {
		mos, err := CalculateMarginOfSafety(perShare, *in.CurrentPrice, in.Currency)
		if err != nil {
			return DCFResult{}, err
		}
		out.MarginOfSafety = &mos
		if includeTrace {
			out.Valuation.Trace = append(out.Valuation.Trace,
				traceValue("current_price", "Caller-supplied current market price (same currency)", "user input", mos.CurrentPrice, in.Currency),
				fin.TraceStep{Name: "upside_pct", Description: "Upside or downside relative to current price", Formula: "(per-share value - current price) / current price", Value: mos.UpsidePct, Unit: "fraction"},
			)
			if mos.MarginOfSafetyPct != nil {
				out.Valuation.Trace = append(out.Valuation.Trace,
					fin.TraceStep{Name: "margin_of_safety_pct", Description: "Discount or premium relative to intrinsic per-share value", Formula: "(per-share value - current price) / per-share value", Value: *mos.MarginOfSafetyPct, Unit: "fraction"},
				)
			}
		}
	}
	if err := out.Valuation.Validate(); err != nil {
		return DCFResult{}, err
	}
	return out, nil
}

func validateDCFInputs(in DCFInputs) error {
	if err := in.Currency.Validate(); err != nil {
		return err
	}
	if err := ValidateOptionalRateBasis(in.CashFlowBasis, in.DiscountBasis); err != nil {
		return err
	}
	if in.HistoricalBasis != "" {
		if err := in.HistoricalBasis.Validate(); err != nil {
			return err
		}
	}
	for _, field := range []struct {
		name  string
		value float64
	}{{"base revenue", in.BaseRevenue}, {"tax rate", in.TaxRate}, {"discount rate", in.DiscountRate}, {"cost of equity", in.CostOfEquity}, {"debt", in.Debt}, {"cash", in.Cash}, {"minority interest", in.MinorityInterest}, {"preferred equity", in.PreferredEquity}, {"non-operating assets", in.NonOperatingAssets}, {"diluted shares", in.DilutedShares}, {"terminal growth", in.Config.Terminal.Growth}, {"exit multiple", in.Config.Terminal.ExitMultiple}, {"growth consistency tolerance", in.GrowthConsistencyTolerance}} {
		if !finite(field.value) {
			return invalidDCF(field.name + " must be finite")
		}
	}
	if in.BaseRevenue <= 0 {
		return invalidDCF("base revenue must be > 0")
	}
	if in.DilutedShares <= 0 {
		return invalidDCF("diluted shares must be > 0")
	}
	if in.CurrentPrice != nil && (!finite(*in.CurrentPrice) || *in.CurrentPrice <= 0) {
		return invalidDCF("current price must be finite and > 0")
	}
	if in.TaxRate < 0 || in.TaxRate > 1 {
		return invalidDCF("tax rate must be in [0,1]")
	}
	if in.Debt < 0 || in.Cash < 0 || in.MinorityInterest < 0 || in.PreferredEquity < 0 || in.NonOperatingAssets < 0 {
		return invalidDCF("debt, cash, minority interest, preferred equity, and non-operating assets must be non-negative")
	}
	if in.Config.ForecastYears < 1 || in.Config.FadeYears < 0 {
		return invalidDCF("forecast years must be positive and fade years non-negative")
	}
	if in.Config.ForecastYears > MaxDCFYears || in.Config.FadeYears > MaxDCFYears-in.Config.ForecastYears {
		return invalidDCF(fmt.Sprintf("forecast plus fade horizon must not exceed %d years", MaxDCFYears))
	}
	if in.CashFlow == CashFlowFCFF && in.DiscountRate <= -1 {
		return invalidDCF("FCFF discount rate must be > -1")
	}
	if in.CashFlow == CashFlowFCFE && in.CostOfEquity <= -1 {
		return invalidDCF("cost of equity must be > -1")
	}
	if in.Config.Terminal.Growth <= -1 {
		return invalidDCF("terminal growth must be > -1")
	}
	if in.CashFlow != CashFlowFCFF && in.CashFlow != CashFlowFCFE {
		return invalidDCF("cash flow type must be fcff or fcfe")
	}
	if err := in.Config.Terminal.Method.Validate(); err != nil {
		return err
	}
	if in.CashFlow == CashFlowFCFE && (in.Config.Terminal.Method == config.TerminalExitMultiple || in.Config.Terminal.Method == config.TerminalBoth) {
		return invalidDCF("FCFE requires Gordon terminal value; EBITDA exit multiples imply enterprise value")
	}
	if (in.Config.Terminal.Method == config.TerminalExitMultiple || in.Config.Terminal.Method == config.TerminalBoth) && in.Config.Terminal.ExitMultiple <= 0 {
		return invalidDCF("exit multiple must be > 0")
	}
	if in.Config.Terminal.Method == config.TerminalGordon || in.Config.Terminal.Method == config.TerminalBoth {
		rate := in.DiscountRate
		if in.CashFlow == CashFlowFCFE {
			rate = in.CostOfEquity
		}
		if err := ValidateTerminalSpread(rate, in.Config.Terminal.Growth); err != nil {
			return err
		}
	}
	for _, field := range []struct {
		name  string
		value *float64
	}{{"long-run GDP growth", in.LongRunGDPGrowth}, {"ROIC", in.ROIC}, {"reinvestment rate", in.ReinvestmentRate}} {
		if field.value != nil && !finite(*field.value) {
			return invalidDCF(field.name + " must be finite")
		}
	}
	if in.GrowthConsistencyTolerance < 0 {
		return invalidDCF("growth consistency tolerance must be non-negative")
	}
	return nil
}

func resolveDriver(d config.DriverSpec, n int) ([]float64, error) {
	values := make([]float64, n)
	switch {
	case d.Constant != nil && len(d.Values) == 0 && d.Start == nil && d.End == nil:
		for i := range values {
			values[i] = *d.Constant
		}
	case len(d.Values) > 0 && d.Constant == nil && d.Start == nil && d.End == nil:
		if len(d.Values) != n {
			return nil, fmt.Errorf("driver vector length %d must equal forecast years %d", len(d.Values), n)
		}
		copy(values, d.Values)
	case d.Constant == nil && len(d.Values) == 0 && d.Start != nil && d.End != nil:
		if err := d.Path.Validate(); err != nil {
			return nil, err
		}
		for i := range values {
			switch d.Path {
			case config.RampPathLinear:
				if n == 1 {
					values[i] = *d.End
				} else {
					values[i] = *d.Start + (*d.End-*d.Start)*float64(i)/float64(n-1)
				}
			case config.RampPathStep:
				if i == n-1 {
					values[i] = *d.End
				} else {
					values[i] = *d.Start
				}
			case config.RampPathConstant:
				values[i] = *d.Start
			}
		}
	default:
		return nil, fmt.Errorf("driver must specify exactly one constant, vector, or complete ramp")
	}
	for _, v := range values {
		if !finite(v) {
			return nil, fmt.Errorf("driver values must be finite")
		}
	}
	return values, nil
}

func driverPresent(d config.DriverSpec) bool {
	return d.Constant != nil || len(d.Values) > 0 || d.Start != nil || d.End != nil
}

func validateDriverValues(name string, values []float64, min, max float64, minExclusive bool) error {
	for i, v := range values {
		if !finite(v) || (minExclusive && v <= min) || (!minExclusive && v < min) || v > max {
			return invalidDCF(fmt.Sprintf("%s[%d] is outside its allowed range", name, i))
		}
	}
	return nil
}
func validateSchedule(name string, schedule []float64, n int) error {
	if len(schedule) != 0 && len(schedule) != n {
		return invalidDCF(fmt.Sprintf("%s schedule must be empty or contain %d values", name, n))
	}
	for i, v := range schedule {
		if !finite(v) {
			return invalidDCF(fmt.Sprintf("%s[%d] must be finite", name, i))
		}
		if name == "interest" && v < 0 {
			return invalidDCF(fmt.Sprintf("interest[%d] must be non-negative", i))
		}
	}
	return nil
}
func scheduleAt(s []float64, i int) float64 {
	if len(s) == 0 {
		return 0
	}
	return s[i]
}
func sumPV(years []DCFYear) float64 {
	sum, correction := 0.0, 0.0
	for _, year := range years {
		t := sum + year.PresentValue
		if math.Abs(sum) >= math.Abs(year.PresentValue) {
			correction += (sum - t) + year.PresentValue
		} else {
			correction += (year.PresentValue - t) + sum
		}
		sum = t
	}
	return sum + correction
}
func bridgeEquity(ev float64, in DCFInputs) float64 {
	return ev - in.Debt - in.MinorityInterest - in.PreferredEquity + in.Cash + in.NonOperatingAssets
}

func appendEquityBridgeTrace(trace []fin.TraceStep, in DCFInputs, equityValue float64) []fin.TraceStep {
	trace = append(trace,
		traceValue("bridge_debt", "Debt subtracted from enterprise value", "- debt", -in.Debt, in.Currency),
		traceValue("bridge_minority_interest", "Minority interest subtracted from enterprise value", "- minority interest", -in.MinorityInterest, in.Currency),
		traceValue("bridge_preferred_equity", "Preferred equity subtracted from enterprise value", "- preferred equity", -in.PreferredEquity, in.Currency),
		traceValue("bridge_cash", "Cash added to enterprise value", "+ cash", in.Cash, in.Currency),
		traceValue("bridge_non_operating_assets", "Non-operating assets added to enterprise value", "+ non-operating assets", in.NonOperatingAssets, in.Currency),
		traceValue("equity_value", "Equity value after applying the bridge once", "enterprise value - debt - minority interest - preferred equity + cash + non-operating assets", equityValue, in.Currency),
	)
	return trace
}
func terminalValue(in DCFInputs, last DCFYear) (float64, error) {
	switch in.Config.Terminal.Method {
	case config.TerminalGordon:
		return gordonTerminal(in, last)
	case config.TerminalExitMultiple:
		return exitMultipleTerminal(in, last)
	case config.TerminalBoth:
		return gordonTerminal(in, last)
	default:
		return 0, invalidDCF("unsupported terminal method")
	}
}
func gordonTerminal(in DCFInputs, last DCFYear) (float64, error) {
	flow := last.FCFF
	rate := in.DiscountRate
	if in.CashFlow == CashFlowFCFE {
		flow = last.FCFE
		rate = in.CostOfEquity
	}
	if err := ValidateTerminalSpread(rate, in.Config.Terminal.Growth); err != nil {
		return 0, err
	}
	return flow * (1 + in.Config.Terminal.Growth) / (rate - in.Config.Terminal.Growth), nil
}
func exitMultipleTerminal(in DCFInputs, last DCFYear) (float64, error) {
	if last.EBITDA < 0 {
		return 0, invalidDCF("exit multiple requires non-negative terminal EBITDA")
	}
	return last.EBITDA * in.Config.Terminal.ExitMultiple, nil
}
func terminalFormula(in DCFInputs) string {
	if in.Config.Terminal.Method == config.TerminalExitMultiple {
		return "terminal EBITDA × exit multiple"
	}
	if in.CashFlow == CashFlowFCFE {
		return "terminal FCFE × (1 + g) / (cost of equity - g)"
	}
	return "terminal FCFF × (1 + g) / (WACC - g)"
}
func discountRateFor(in DCFInputs) float64 {
	if in.CashFlow == CashFlowFCFE {
		return in.CostOfEquity
	}
	return in.DiscountRate
}
func traceValue(name, description, formula string, value float64, currency fin.Currency) fin.TraceStep {
	return fin.TraceStep{Name: name, Description: description, Formula: formula, Value: value, Unit: string(currency)}
}
func warning(code, message string) fin.Warning {
	return fin.Warning{Code: code, Message: message, Severity: fin.SeverityWarn}
}
func invalidDCF(message string) error { return fmt.Errorf("%w: %s", fin.ErrInvalidValue, message) }
