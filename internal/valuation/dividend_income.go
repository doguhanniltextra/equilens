// Copyright 2026 doguhanniltextra
// SPDX-License-Identifier: Apache-2.0

package valuation

import (
	"fmt"
	"math"

	"github.com/equilens/equilens/internal/fin"
)

// MaxDividendIncomeYears bounds the projection horizon for passive-income tables.
const MaxDividendIncomeYears = 30

// DividendIncomeInputs supplies inputs for a dividend yield and multi-year
// passive income projection. Rates are annual decimal fractions (0.05 = 5%).
type DividendIncomeInputs struct {
	Currency          fin.Currency `json:"currency"`
	Shares            float64      `json:"shares"`
	CurrentPrice      float64      `json:"current_price"`
	DividendPerShare  float64      `json:"dividend_per_share"`
	GrowthRate        float64      `json:"growth_rate"`
	TaxRate           float64      `json:"tax_rate,omitempty"`
	Years             int          `json:"years,omitempty"`
	RequiredReturn    *float64     `json:"required_return,omitempty"`
	ReinvestDividends bool         `json:"reinvest_dividends,omitempty"`
	NetIncomePerShare *float64     `json:"net_income_per_share,omitempty"`
}

// DividendIncomeYear holds one projected annual dividend payout.
type DividendIncomeYear struct {
	Year             int     `json:"year"`
	DividendPerShare float64 `json:"dividend_per_share"`
	GrossIncome      float64 `json:"gross_income"`
	NetIncome        float64 `json:"net_income"`
	CumulativeGross  float64 `json:"cumulative_gross"`
	CumulativeNet    float64 `json:"cumulative_net"`
	YieldOnCost      float64 `json:"yield_on_cost"`
}

// DividendIncomeResult contains yield, totals, annual schedule, and an optional
// Gordon DDM per-share value when RequiredReturn > GrowthRate.
type DividendIncomeResult struct {
	Currency           fin.Currency         `json:"currency"`
	Shares             float64              `json:"shares"`
	CurrentPrice       float64              `json:"current_price"`
	InvestmentValue    float64              `json:"investment_value"`
	DividendYield      float64              `json:"dividend_yield"`
	NetDividendYield   float64              `json:"net_dividend_yield"`
	TotalGross         float64              `json:"total_gross"`
	TotalNet           float64              `json:"total_net"`
	Schedule           []DividendIncomeYear `json:"schedule"`
	DDMPerShare        *float64             `json:"ddm_per_share,omitempty"`
	DDMUnavailableHint string               `json:"ddm_unavailable_reason,omitempty"`
	Warnings           []fin.Warning        `json:"warnings,omitempty"`
}

// CalculateDividendIncome computes current dividend yield, a year-by-year
// gross/net passive income schedule, and an optional Gordon DDM value.
func CalculateDividendIncome(in DividendIncomeInputs) (DividendIncomeResult, error) {
	if err := in.Currency.Validate(); err != nil {
		return DividendIncomeResult{}, err
	}
	for _, f := range []struct {
		name string
		val  float64
	}{
		{"shares", in.Shares},
		{"current price", in.CurrentPrice},
		{"dividend per share", in.DividendPerShare},
		{"growth rate", in.GrowthRate},
		{"tax rate", in.TaxRate},
	} {
		if !finite(f.val) {
			return DividendIncomeResult{}, invalidDCF(f.name + " must be finite")
		}
	}
	if in.Shares <= 0 {
		return DividendIncomeResult{}, invalidDCF("shares must be > 0")
	}
	if in.CurrentPrice <= 0 {
		return DividendIncomeResult{}, invalidDCF("current price must be > 0")
	}
	if in.DividendPerShare < 0 {
		return DividendIncomeResult{}, invalidDCF("dividend per share must be >= 0")
	}
	if in.GrowthRate <= -1 {
		return DividendIncomeResult{}, invalidDCF("growth rate must be > -1")
	}
	if in.TaxRate < 0 || in.TaxRate >= 1 {
		return DividendIncomeResult{}, invalidDCF("tax rate must be in [0, 1)")
	}
	years := in.Years
	if years == 0 {
		years = 5
	}
	if years < 1 || years > MaxDividendIncomeYears {
		return DividendIncomeResult{}, invalidDCF(fmt.Sprintf("years must be between 1 and %d", MaxDividendIncomeYears))
	}

	if in.NetIncomePerShare != nil && !finite(*in.NetIncomePerShare) {
		return DividendIncomeResult{}, invalidDCF("net income per share must be finite")
	}

	investmentValue := in.Shares * in.CurrentPrice
	yield := in.DividendPerShare / in.CurrentPrice
	netYield := yield * (1 - in.TaxRate)
	schedule := make([]DividendIncomeYear, years)
	cumGross, cumNet := 0.0, 0.0
	activeShares := in.Shares
	for i := 0; i < years; i++ {
		dps := in.DividendPerShare * math.Pow(1+in.GrowthRate, float64(i))
		gross := dps * activeShares
		net := gross * (1 - in.TaxRate)
		cumGross += gross
		cumNet += net
		yoc := gross / investmentValue
		if !finite(dps) || !finite(gross) || !finite(net) || !finite(cumGross) || !finite(cumNet) || !finite(yoc) {
			return DividendIncomeResult{}, invalidDCF("dividend projection produced a non-finite value")
		}
		schedule[i] = DividendIncomeYear{
			Year:             i + 1,
			DividendPerShare: dps,
			GrossIncome:      gross,
			NetIncome:        net,
			CumulativeGross:  cumGross,
			CumulativeNet:    cumNet,
			YieldOnCost:      yoc,
		}
		if in.ReinvestDividends && yield > 0 && dps > 0 {
			// Reinvest net dividend at the current dividend yield (price_t = dps_t / yield).
			activeShares += net * yield / dps
			if !finite(activeShares) {
				return DividendIncomeResult{}, invalidDCF("DRIP share projection produced a non-finite value")
			}
		}
	}

	out := DividendIncomeResult{
		Currency:         in.Currency,
		Shares:           in.Shares,
		CurrentPrice:     in.CurrentPrice,
		InvestmentValue:  investmentValue,
		DividendYield:    yield,
		NetDividendYield: netYield,
		TotalGross:       cumGross,
		TotalNet:         cumNet,
		Schedule:         schedule,
	}

	if in.NetIncomePerShare != nil {
		ni := *in.NetIncomePerShare
		switch {
		case ni < 0 && in.DividendPerShare > 0:
			out.Warnings = append(out.Warnings, warning("dividend_negative_earnings", "Dividend is paid despite negative net income per share"))
		case in.DividendPerShare == 0 || (ni > 0 && in.DividendPerShare/ni < 0.01):
			out.Warnings = append(out.Warnings, warning("dividend_low_payout", "Dividend payout is zero or below 1% of net income per share"))
		case ni > 0 && in.DividendPerShare/ni > 1.0:
			out.Warnings = append(out.Warnings, warning("dividend_high_payout", "Dividend payout exceeds 100% of net income per share"))
		}
	}

	if in.RequiredReturn != nil {
		if !finite(*in.RequiredReturn) {
			return DividendIncomeResult{}, invalidDCF("required return must be finite")
		}
		ddm, err := CalculateGordonDDM(DDMInputs{
			Currency:       in.Currency,
			D0:             in.DividendPerShare,
			RequiredReturn: *in.RequiredReturn,
			TerminalGrowth: in.GrowthRate,
			DilutedShares:  1,
		})
		if err != nil {
			out.DDMUnavailableHint = err.Error()
		} else {
			v := ddm.PerShare
			out.DDMPerShare = &v
		}
	}
	return out, nil
}
