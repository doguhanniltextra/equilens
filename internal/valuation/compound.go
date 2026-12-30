// Copyright 2026 doguhanniltextra
// SPDX-License-Identifier: Apache-2.0

package valuation

import (
	"fmt"
	"math"

	"github.com/equilens/equilens/internal/fin"
)

// MaxCompoundYears bounds the projection horizon for compound growth tables.
const MaxCompoundYears = 100

// CompoundInputs supplies parameters for a monthly-compounded savings projection.
type CompoundInputs struct {
	Currency            fin.Currency `json:"currency"`
	InitialAmount       float64      `json:"initial_amount"`
	MonthlyContribution float64      `json:"monthly_contribution"`
	AnnualReturn        float64      `json:"annual_return"`
	Years               int          `json:"years"`
	InflationRate       *float64     `json:"inflation_rate,omitempty"`
}

// CompoundYear holds the year-end cumulative savings breakdown.
type CompoundYear struct {
	Year             int      `json:"year"`
	TotalContributed float64  `json:"total_contributed"`
	Earnings         float64  `json:"earnings"`
	Balance          float64  `json:"balance"`
	RealBalance      *float64 `json:"real_balance,omitempty"`
}

// CompoundResult contains final totals and the annual schedule.
type CompoundResult struct {
	Currency         fin.Currency   `json:"currency"`
	InitialAmount    float64        `json:"initial_amount"`
	MonthlyContrib   float64        `json:"monthly_contribution"`
	AnnualReturn     float64        `json:"annual_return"`
	Years            int            `json:"years"`
	TotalContributed float64        `json:"total_contributed"`
	TotalEarnings    float64        `json:"total_earnings"`
	FinalBalance     float64        `json:"final_balance"`
	FinalRealBalance *float64       `json:"final_real_balance,omitempty"`
	Schedule         []CompoundYear `json:"schedule"`
}

// CalculateCompoundInterest projects monthly-compounded savings growth with
// optional inflation adjustment for today's purchasing power.
func CalculateCompoundInterest(in CompoundInputs) (CompoundResult, error) {
	if err := in.Currency.Validate(); err != nil {
		return CompoundResult{}, err
	}
	for _, f := range []struct {
		name string
		val  float64
	}{
		{"initial amount", in.InitialAmount},
		{"monthly contribution", in.MonthlyContribution},
		{"annual return", in.AnnualReturn},
	} {
		if !finite(f.val) {
			return CompoundResult{}, invalidDCF(f.name + " must be finite")
		}
	}
	if in.InitialAmount < 0 {
		return CompoundResult{}, invalidDCF("initial amount must be >= 0")
	}
	if in.MonthlyContribution < 0 {
		return CompoundResult{}, invalidDCF("monthly contribution must be >= 0")
	}
	if in.AnnualReturn <= -1 {
		return CompoundResult{}, invalidDCF("annual return must be > -1")
	}
	if in.Years < 1 || in.Years > MaxCompoundYears {
		return CompoundResult{}, invalidDCF(fmt.Sprintf("years must be between 1 and %d", MaxCompoundYears))
	}
	if in.InflationRate != nil && (!finite(*in.InflationRate) || *in.InflationRate <= -1) {
		return CompoundResult{}, invalidDCF("inflation rate must be finite and > -1")
	}

	monthlyRate := math.Pow(1+in.AnnualReturn, 1.0/12.0) - 1
	balance := in.InitialAmount
	contributed := in.InitialAmount
	schedule := make([]CompoundYear, in.Years)

	for y := 1; y <= in.Years; y++ {
		for m := 0; m < 12; m++ {
			balance = balance*(1+monthlyRate) + in.MonthlyContribution
			contributed += in.MonthlyContribution
		}
		earnings := balance - contributed
		if !finite(balance) || !finite(contributed) || !finite(earnings) {
			return CompoundResult{}, invalidDCF("compound projection produced a non-finite value")
		}
		row := CompoundYear{
			Year:             y,
			TotalContributed: contributed,
			Earnings:         earnings,
			Balance:          balance,
		}
		if in.InflationRate != nil {
			realVal := balance / math.Pow(1+*in.InflationRate, float64(y))
			if !finite(realVal) {
				return CompoundResult{}, invalidDCF("inflation-adjusted balance is not finite")
			}
			row.RealBalance = &realVal
		}
		schedule[y-1] = row
	}

	out := CompoundResult{
		Currency:         in.Currency,
		InitialAmount:    in.InitialAmount,
		MonthlyContrib:   in.MonthlyContribution,
		AnnualReturn:     in.AnnualReturn,
		Years:            in.Years,
		TotalContributed: contributed,
		TotalEarnings:    balance - contributed,
		FinalBalance:     balance,
		Schedule:         schedule,
	}
	if in.InflationRate != nil {
		last := schedule[len(schedule)-1].RealBalance
		out.FinalRealBalance = last
	}
	return out, nil
}

// CalculateCAGR computes the compound annual growth rate between startValue and
// endValue over years. startValue and years must be positive; endValue must be >= 0.
func CalculateCAGR(startValue, endValue, years float64) (float64, error) {
	if !finite(startValue) || !finite(endValue) || !finite(years) {
		return 0, invalidDCF("CAGR inputs must be finite")
	}
	if startValue <= 0 {
		return 0, invalidDCF("start value must be > 0")
	}
	if endValue < 0 {
		return 0, invalidDCF("end value must be >= 0")
	}
	if years <= 0 {
		return 0, invalidDCF("years must be > 0")
	}
	if endValue == 0 {
		return -1, nil
	}
	cagr := math.Pow(endValue/startValue, 1/years) - 1
	if !finite(cagr) {
		return 0, invalidDCF("CAGR produced a non-finite value")
	}
	return cagr, nil
}

// CompoundGoalInputs solves either the required monthly contribution to reach
// TargetBalance within Years, or the required years to reach TargetBalance
// given MonthlyContribution. Exactly one of Years or MonthlyContribution must be set.
type CompoundGoalInputs struct {
	Currency            fin.Currency `json:"currency"`
	TargetBalance       float64      `json:"target_balance"`
	TargetIsReal        bool         `json:"target_is_real,omitempty"`
	InitialAmount       float64      `json:"initial_amount"`
	AnnualReturn        float64      `json:"annual_return"`
	InflationRate       *float64     `json:"inflation_rate,omitempty"`
	Years               *int         `json:"years,omitempty"`
	MonthlyContribution *float64     `json:"monthly_contribution,omitempty"`
}

// CompoundGoalResult contains the solved monthly contribution or time to target.
type CompoundGoalResult struct {
	Currency                    fin.Currency `json:"currency"`
	Mode                        string       `json:"mode"` // "monthly_contribution" or "years"
	TargetBalance               float64      `json:"target_balance"`
	TargetIsReal                bool         `json:"target_is_real,omitempty"`
	EffectiveNominalTarget      float64      `json:"effective_nominal_target"`
	InitialAmount               float64      `json:"initial_amount"`
	AnnualReturn                float64      `json:"annual_return"`
	InflationRate               *float64     `json:"inflation_rate,omitempty"`
	RequiredMonthlyContribution *float64     `json:"required_monthly_contribution,omitempty"`
	RequiredYears               *float64     `json:"required_years,omitempty"`
	RequiredMonths              *int         `json:"required_months,omitempty"`
	ProjectedFinalBalance       float64      `json:"projected_final_balance"`
}

// SolveCompoundGoal solves for either the monthly contribution required to reach
// a nominal or real target balance in Years, or the time required given a fixed
// monthly contribution.
func SolveCompoundGoal(in CompoundGoalInputs) (CompoundGoalResult, error) {
	if err := in.Currency.Validate(); err != nil {
		return CompoundGoalResult{}, err
	}
	for _, f := range []struct {
		name string
		val  float64
	}{
		{"target balance", in.TargetBalance},
		{"initial amount", in.InitialAmount},
		{"annual return", in.AnnualReturn},
	} {
		if !finite(f.val) {
			return CompoundGoalResult{}, invalidDCF(f.name + " must be finite")
		}
	}
	if in.TargetBalance <= 0 {
		return CompoundGoalResult{}, invalidDCF("target balance must be > 0")
	}
	if in.InitialAmount < 0 {
		return CompoundGoalResult{}, invalidDCF("initial amount must be >= 0")
	}
	if in.AnnualReturn <= -1 {
		return CompoundGoalResult{}, invalidDCF("annual return must be > -1")
	}
	if in.InflationRate != nil && (!finite(*in.InflationRate) || *in.InflationRate <= -1) {
		return CompoundGoalResult{}, invalidDCF("inflation rate must be finite and > -1")
	}
	if in.TargetIsReal && in.InflationRate == nil {
		return CompoundGoalResult{}, invalidDCF("inflation rate is required when target_is_real is true")
	}
	hasYears := in.Years != nil
	hasMonthly := in.MonthlyContribution != nil
	if hasYears == hasMonthly {
		return CompoundGoalResult{}, invalidDCF("provide exactly one of years or monthly_contribution")
	}

	monthlyRate := math.Pow(1+in.AnnualReturn, 1.0/12.0) - 1
	out := CompoundGoalResult{
		Currency:      in.Currency,
		TargetBalance: in.TargetBalance,
		TargetIsReal:  in.TargetIsReal,
		InitialAmount: in.InitialAmount,
		AnnualReturn:  in.AnnualReturn,
		InflationRate: in.InflationRate,
	}

	if hasYears {
		years := *in.Years
		if years < 1 || years > MaxCompoundYears {
			return CompoundGoalResult{}, invalidDCF(fmt.Sprintf("years must be between 1 and %d", MaxCompoundYears))
		}
		targetNom := in.TargetBalance
		if in.TargetIsReal {
			targetNom = in.TargetBalance * math.Pow(1+*in.InflationRate, float64(years))
			if !finite(targetNom) {
				return CompoundGoalResult{}, invalidDCF("inflation-adjusted target balance is not finite")
			}
		}
		n := years * 12
		growthFactor := math.Pow(1+monthlyRate, float64(n))
		futureInitial := in.InitialAmount * growthFactor
		if !finite(growthFactor) || !finite(futureInitial) {
			return CompoundGoalResult{}, invalidDCF("compound goal projection produced a non-finite value")
		}

		var pmt float64
		projected := futureInitial
		if futureInitial < targetNom {
			if math.Abs(monthlyRate) < 1e-15 {
				pmt = (targetNom - in.InitialAmount) / float64(n)
			} else {
				pmt = (targetNom - futureInitial) * monthlyRate / (growthFactor - 1)
			}
			projected = targetNom
		}
		if !finite(pmt) || pmt < 0 {
			return CompoundGoalResult{}, invalidDCF("required monthly contribution is not finite")
		}
		out.Mode = "monthly_contribution"
		out.EffectiveNominalTarget = targetNom
		out.RequiredMonthlyContribution = &pmt
		out.ProjectedFinalBalance = projected
		return out, nil
	}

	pmt := *in.MonthlyContribution
	if !finite(pmt) || pmt < 0 {
		return CompoundGoalResult{}, invalidDCF("monthly contribution must be finite and >= 0")
	}
	out.Mode = "years"
	if in.InitialAmount >= in.TargetBalance {
		zeroMonths := 0
		zeroYears := 0.0
		out.EffectiveNominalTarget = in.TargetBalance
		out.RequiredMonths = &zeroMonths
		out.RequiredYears = &zeroYears
		out.ProjectedFinalBalance = in.InitialAmount
		return out, nil
	}

	balance := in.InitialAmount
	maxMonths := MaxCompoundYears * 12
	for m := 1; m <= maxMonths; m++ {
		balance = balance*(1+monthlyRate) + pmt
		if !finite(balance) {
			return CompoundGoalResult{}, invalidDCF("compound goal projection produced a non-finite value")
		}
		effectiveTarget := in.TargetBalance
		if in.TargetIsReal {
			effectiveTarget = in.TargetBalance * math.Pow(1+*in.InflationRate, float64(m)/12.0)
			if !finite(effectiveTarget) {
				return CompoundGoalResult{}, invalidDCF("inflation-adjusted target balance is not finite")
			}
		}
		if balance >= effectiveTarget {
			reqMonths := m
			reqYears := float64(m) / 12.0
			out.EffectiveNominalTarget = effectiveTarget
			out.RequiredMonths = &reqMonths
			out.RequiredYears = &reqYears
			out.ProjectedFinalBalance = balance
			return out, nil
		}
	}
	return CompoundGoalResult{}, invalidDCF(fmt.Sprintf("target balance is not reachable within %d years", MaxCompoundYears))
}
