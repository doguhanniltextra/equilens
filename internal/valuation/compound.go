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
