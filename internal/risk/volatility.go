// Copyright 2026 doguhanniltextra
// SPDX-License-Identifier: Apache-2.0

package risk

import (
	"fmt"
	"math"

	"github.com/equilens/equilens/internal/fin"
	"github.com/equilens/equilens/internal/mathx/stats"
)

// DefaultTradingDays is the default annualization factor for daily equity returns.
const DefaultTradingDays = 252

// DefaultEWMALambda is the RiskMetrics daily decay factor.
const DefaultEWMALambda = 0.94

// HistoricalVolatility computes the annualized sample standard deviation
// (divisor n-1) of returns using stats.SampleStdDev and scaling by
// sqrt(tradingDays). Requires len(returns) >= 2 and tradingDays > 0. A constant
// series returns 0.
func HistoricalVolatility(returns []float64, tradingDays int) (float64, error) {
	if tradingDays <= 0 {
		return 0, fmt.Errorf("%w: tradingDays must be > 0", ErrInvalidInput)
	}
	if len(returns) < 2 {
		return 0, fmt.Errorf("%w: historical volatility requires at least 2 returns", ErrInsufficientData)
	}
	sd, err := stats.SampleStdDev(returns)
	if err != nil {
		return 0, err
	}
	ann := sd * math.Sqrt(float64(tradingDays))
	if !isFinite(ann) {
		return 0, fmt.Errorf("%w: annualized volatility overflow", ErrNonFinite)
	}
	return ann, nil
}

// EWMAOptions configures RiskMetrics-style EWMA volatility estimation.
type EWMAOptions struct {
	// Lambda is the decay factor strictly in (0, 1). Standard daily value is 0.94.
	Lambda float64
	// TradingDays is the annualization factor (> 0).
	TradingDays int
	// InitWindow is the number of initial observations used to seed sigma_0^2.
	// When 1 (default), sigma_0^2 = r_0^2. When >= 2, sigma_0^2 is the sample
	// variance of returns[:InitWindow].
	InitWindow int
}

// DefaultEWMAOptions returns RiskMetrics daily EWMA defaults.
func DefaultEWMAOptions() EWMAOptions {
	return EWMAOptions{
		Lambda:      DefaultEWMALambda,
		TradingDays: DefaultTradingDays,
		InitWindow:  1,
	}
}

// EWMAResult holds the EWMA variance/volatility path and final summary.
type EWMAResult struct {
	Lambda             float64       `json:"lambda" yaml:"lambda"`
	TradingDays        int           `json:"trading_days" yaml:"trading_days"`
	InitWindow         int           `json:"init_window" yaml:"init_window"`
	DailyVariance      []float64     `json:"daily_variance" yaml:"daily_variance"`
	AnnualizedVol      []float64     `json:"annualized_vol" yaml:"annualized_vol"`
	FinalDailyVol      float64       `json:"final_daily_vol" yaml:"final_daily_vol"`
	FinalAnnualizedVol float64       `json:"final_annualized_vol" yaml:"final_annualized_vol"`
	Warnings           []fin.Warning `json:"warnings,omitempty" yaml:"warnings,omitempty"`
}

// EWMAVolatility computes the RiskMetrics exponentially weighted moving average
// variance recursion:
//
//	sigma_t^2 = lambda * sigma_{t-1}^2 + (1 - lambda) * r_{t-1}^2
//
// for t = 1..n-1, seeded at t = 0 using InitWindow (either r_0^2 for InitWindow=1
// or the sample variance of returns[:InitWindow] for InitWindow >= 2).
func EWMAVolatility(returns []float64, opts EWMAOptions) (EWMAResult, error) {
	if !isFinite(opts.Lambda) || opts.Lambda <= 0 || opts.Lambda >= 1 {
		return EWMAResult{}, fmt.Errorf("%w: EWMA lambda must be in (0, 1)", ErrInvalidInput)
	}
	if opts.TradingDays <= 0 {
		return EWMAResult{}, fmt.Errorf("%w: tradingDays must be > 0", ErrInvalidInput)
	}
	initWin := opts.InitWindow
	if initWin == 0 {
		initWin = 1
	}
	if initWin < 1 {
		return EWMAResult{}, fmt.Errorf("%w: initWindow must be >= 1", ErrInvalidInput)
	}
	if len(returns) < 2 {
		return EWMAResult{}, fmt.Errorf("%w: EWMA volatility requires at least 2 returns", ErrInsufficientData)
	}
	if initWin > len(returns) {
		return EWMAResult{}, fmt.Errorf("%w: initWindow (%d) exceeds returns length (%d)", ErrInsufficientData, initWin, len(returns))
	}
	for i, r := range returns {
		if !isFinite(r) {
			return EWMAResult{}, fmt.Errorf("%w: return at index %d", ErrNonFinite, i)
		}
	}

	var initVar float64
	var err error
	if initWin == 1 {
		initVar = returns[0] * returns[0]
	} else {
		initVar, err = stats.SampleVariance(returns[:initWin])
		if err != nil {
			return EWMAResult{}, err
		}
	}
	if !isFinite(initVar) || initVar < 0 {
		return EWMAResult{}, fmt.Errorf("%w: initial EWMA variance", ErrNonFinite)
	}

	n := len(returns)
	annScale := math.Sqrt(float64(opts.TradingDays))
	dailyVar := make([]float64, n)
	annVol := make([]float64, n)
	dailyVar[0] = initVar
	annVol[0] = math.Sqrt(initVar) * annScale

	oneMinus := 1.0 - opts.Lambda
	for t := 1; t < n; t++ {
		rPrev := returns[t-1]
		v := opts.Lambda*dailyVar[t-1] + oneMinus*rPrev*rPrev
		if !isFinite(v) {
			return EWMAResult{}, fmt.Errorf("%w: EWMA variance at index %d", ErrNonFinite, t)
		}
		if v < 0 {
			v = 0
		}
		dailyVar[t] = v
		annVol[t] = math.Sqrt(v) * annScale
	}

	finalDaily := math.Sqrt(dailyVar[n-1])
	return EWMAResult{
		Lambda:             opts.Lambda,
		TradingDays:        opts.TradingDays,
		InitWindow:         initWin,
		DailyVariance:      dailyVar,
		AnnualizedVol:      annVol,
		FinalDailyVol:      finalDaily,
		FinalAnnualizedVol: finalDaily * annScale,
	}, nil
}

// RollingPoint is one date-aligned rolling statistic observation.
type RollingPoint struct {
	Date  fin.Date `json:"date" yaml:"date"`
	Value float64  `json:"value" yaml:"value"`
	Valid bool     `json:"valid" yaml:"valid"`
	Count int      `json:"count" yaml:"count"`
}

// RollingVolatility computes annualized sample volatility over a trailing window
// of length window for every date in series. Each output point is aligned to
// series.Points[i].Date. When fewer than minObs observations are available
// (warm-up period), Valid is false and Value is 0.
func RollingVolatility(series ReturnSeries, window, minObs, tradingDays int) ([]RollingPoint, error) {
	if window < 2 {
		return nil, fmt.Errorf("%w: rolling window must be >= 2", ErrInvalidInput)
	}
	if minObs < 2 || minObs > window {
		return nil, fmt.Errorf("%w: minObs must be in [2, window]", ErrInvalidInput)
	}
	if tradingDays <= 0 {
		return nil, fmt.Errorf("%w: tradingDays must be > 0", ErrInvalidInput)
	}
	if len(series.Points) == 0 {
		return nil, fmt.Errorf("%w: return series is empty", ErrInsufficientData)
	}

	out := make([]RollingPoint, len(series.Points))
	vals := series.Values()
	annScale := math.Sqrt(float64(tradingDays))
	for i := range vals {
		start := i - window + 1
		if start < 0 {
			start = 0
		}
		count := i - start + 1
		pt := RollingPoint{
			Date:  series.Points[i].Date,
			Count: count,
			Valid: false,
		}
		if count >= minObs {
			sd, err := stats.SampleStdDev(vals[start : i+1])
			if err != nil {
				return nil, err
			}
			pt.Value = sd * annScale
			pt.Valid = true
		}
		out[i] = pt
	}
	return out, nil
}

// ParkinsonVolatility computes the annualized Parkinson range-based volatility
// estimator from consistent positive OHLC bars:
//
//	sigma_P = sqrt( (1 / (4 * n * ln(2))) * sum(ln(H_i / L_i)^2) ) * sqrt(tradingDays)
func ParkinsonVolatility(prices fin.PriceSeries, tradingDays int) (float64, error) {
	if tradingDays <= 0 {
		return 0, fmt.Errorf("%w: tradingDays must be > 0", ErrInvalidInput)
	}
	bars, err := validateOHLCBars(prices)
	if err != nil {
		return 0, err
	}

	sumSq := 0.0
	c := 0.0
	for _, b := range bars {
		hl := math.Log(b.High / b.Low)
		sq := hl * hl
		t := sumSq + sq
		if math.Abs(sumSq) >= math.Abs(sq) {
			c += (sumSq - t) + sq
		} else {
			c += (sq - t) + sumSq
		}
		sumSq = t
	}
	dailyVar := (sumSq + c) / (4.0 * float64(len(bars)) * math.Ln2)
	if !isFinite(dailyVar) || dailyVar < 0 {
		return 0, fmt.Errorf("%w: parkinson variance", ErrNonFinite)
	}
	return math.Sqrt(dailyVar) * math.Sqrt(float64(tradingDays)), nil
}

// GarmanKlassVolatility computes the annualized Garman-Klass range-based
// volatility estimator from consistent positive OHLC bars:
//
//	sigma_GK = sqrt( (1 / n) * sum(0.5*ln(H_i/L_i)^2 - (2*ln(2)-1)*ln(C_i/O_i)^2) ) * sqrt(tradingDays)
func GarmanKlassVolatility(prices fin.PriceSeries, tradingDays int) (float64, error) {
	if tradingDays <= 0 {
		return 0, fmt.Errorf("%w: tradingDays must be > 0", ErrInvalidInput)
	}
	bars, err := validateOHLCBars(prices)
	if err != nil {
		return 0, err
	}

	coeff := 2.0*math.Ln2 - 1.0
	sum := 0.0
	c := 0.0
	for _, b := range bars {
		hl := math.Log(b.High / b.Low)
		co := math.Log(b.Close / b.Open)
		term := 0.5*hl*hl - coeff*co*co
		t := sum + term
		if math.Abs(sum) >= math.Abs(term) {
			c += (sum - t) + term
		} else {
			c += (term - t) + sum
		}
		sum = t
	}
	dailyVar := (sum + c) / float64(len(bars))
	if !isFinite(dailyVar) {
		return 0, fmt.Errorf("%w: garman-klass variance", ErrNonFinite)
	}
	if dailyVar < 0 {
		return 0, fmt.Errorf("%w: garman-klass variance estimate is negative (%g)", ErrInvalidOHLC, dailyVar)
	}
	return math.Sqrt(dailyVar) * math.Sqrt(float64(tradingDays)), nil
}

func validateOHLCBars(prices fin.PriceSeries) (fin.PriceSeries, error) {
	sorted, err := fin.NewPriceSeries(prices)
	if err != nil {
		return nil, err
	}
	if len(sorted) == 0 {
		return nil, fmt.Errorf("%w: OHLC estimator requires at least 1 bar", ErrInsufficientData)
	}
	for _, b := range sorted {
		if b.Open <= 0 || b.High <= 0 || b.Low <= 0 || b.Close <= 0 {
			return nil, fmt.Errorf("%w: non-positive OHLC price at %s", ErrInvalidOHLC, b.Date)
		}
		if b.High < b.Low {
			return nil, fmt.Errorf("%w: high (%g) < low (%g) at %s", ErrInvalidOHLC, b.High, b.Low, b.Date)
		}
		if b.High < b.Open || b.High < b.Close {
			return nil, fmt.Errorf("%w: high (%g) below open/close at %s", ErrInvalidOHLC, b.High, b.Date)
		}
		if b.Low > b.Open || b.Low > b.Close {
			return nil, fmt.Errorf("%w: low (%g) above open/close at %s", ErrInvalidOHLC, b.Low, b.Date)
		}
	}
	return sorted, nil
}
