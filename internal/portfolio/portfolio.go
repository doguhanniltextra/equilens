// Copyright 2026 doguhanniltextra
// SPDX-License-Identifier: Apache-2.0

package portfolio

import (
	"errors"
	"fmt"
	"math"
	"sort"
	"strings"

	"github.com/equilens/equilens/internal/config"
	"github.com/equilens/equilens/internal/fin"
	"github.com/equilens/equilens/internal/mathx/linalg"
	"github.com/equilens/equilens/internal/risk"
)

// DefaultWeightTolerance is the default absolute tolerance for sum(weights) == 1.
const DefaultWeightTolerance = 1e-6

var (
	// ErrInvalidPortfolio is returned when a portfolio definition violates its contract.
	ErrInvalidPortfolio = errors.New("portfolio: invalid definition")
	// ErrWeightSum is returned when weights deviate from 1.0 beyond tolerance without opt-in normalization.
	ErrWeightSum = errors.New("portfolio: weights do not sum to 1")
	// ErrMissingPrice is returned when a valuation-date price is absent for a held ticker.
	ErrMissingPrice = errors.New("portfolio: missing price")
	// ErrInvalidPrice is returned when a price is zero, negative, or non-finite.
	ErrInvalidPrice = errors.New("portfolio: invalid price")
	// ErrMissingFX is returned when no FX conversion rate is supplied for a non-base currency.
	ErrMissingFX = errors.New("portfolio: missing FX rate")
)

// PositionSpec defines a holding by either explicit Weight or share Quantity.
type PositionSpec struct {
	Ticker   string       `json:"ticker" yaml:"ticker"`
	Weight   *float64     `json:"weight,omitempty" yaml:"weight,omitempty"`
	Quantity *float64     `json:"quantity,omitempty" yaml:"quantity,omitempty"`
	Currency fin.Currency `json:"currency" yaml:"currency"`
}

// Definition defines a single-base-currency portfolio.
type Definition struct {
	BaseCurrency     fin.Currency   `json:"base_currency" yaml:"base_currency"`
	Positions        []PositionSpec `json:"positions" yaml:"positions"`
	Benchmark        string         `json:"benchmark,omitempty" yaml:"benchmark,omitempty"`
	WeightTolerance  float64        `json:"weight_tolerance,omitempty" yaml:"weight_tolerance,omitempty"`
	NormalizeWeights bool           `json:"normalize_weights,omitempty" yaml:"normalize_weights,omitempty"`
}

// ValuedPosition is a single holding in deterministic sorted ticker order.
type ValuedPosition struct {
	Ticker          string       `json:"ticker" yaml:"ticker"`
	Currency        fin.Currency `json:"currency" yaml:"currency"`
	Weight          float64      `json:"weight" yaml:"weight"`
	Quantity        float64      `json:"quantity,omitempty" yaml:"quantity,omitempty"`
	UnitPrice       float64      `json:"unit_price,omitempty" yaml:"unit_price,omitempty"`
	FXRate          float64      `json:"fx_rate,omitempty" yaml:"fx_rate,omitempty"`
	MarketValueBase fin.Money    `json:"market_value_base,omitempty" yaml:"market_value_base,omitempty"`
}

// Snapshot is a validated, ticker-sorted representation of a portfolio ready
// for return aggregation and risk calculations.
type Snapshot struct {
	BaseCurrency  fin.Currency     `json:"base_currency" yaml:"base_currency"`
	ValuationDate fin.Date         `json:"valuation_date,omitempty" yaml:"valuation_date,omitempty"`
	TotalValue    fin.Money        `json:"total_value,omitempty" yaml:"total_value,omitempty"`
	Positions     []ValuedPosition `json:"positions" yaml:"positions"`
	Tickers       []string         `json:"tickers" yaml:"tickers"`
	Weights       []float64        `json:"weights" yaml:"weights"`
	WeightSum     float64          `json:"weight_sum" yaml:"weight_sum"`
	Benchmark     string           `json:"benchmark,omitempty" yaml:"benchmark,omitempty"`
	Warnings      []fin.Warning    `json:"warnings,omitempty" yaml:"warnings,omitempty"`
}

// Provenance documents alignment and missing-data policies applied during aggregation.
type Provenance struct {
	Tickers       []string  `json:"tickers" yaml:"tickers"`
	Weights       []float64 `json:"weights" yaml:"weights"`
	StartDate     fin.Date  `json:"start_date" yaml:"start_date"`
	EndDate       fin.Date  `json:"end_date" yaml:"end_date"`
	Observations  int       `json:"observations" yaml:"observations"`
	MissingPolicy string    `json:"missing_policy" yaml:"missing_policy"`
}

// BuildFromWeights constructs a Snapshot from explicitly weighted positions.
// Weights are never silently normalized; if |sum(w)-1| > tol and
// def.NormalizeWeights is false, ErrWeightSum is returned.
func BuildFromWeights(def Definition) (Snapshot, error) {
	if err := def.BaseCurrency.Validate(); err != nil {
		return Snapshot{}, fmt.Errorf("%w: base currency: %v", ErrInvalidPortfolio, err)
	}
	if len(def.Positions) == 0 {
		return Snapshot{}, fmt.Errorf("%w: at least one position is required", ErrInvalidPortfolio)
	}
	tol := def.WeightTolerance
	if tol <= 0 {
		tol = DefaultWeightTolerance
	}

	seen := make(map[string]struct{}, len(def.Positions))
	positions := make([]ValuedPosition, 0, len(def.Positions))
	sumW := 0.0
	for _, p := range def.Positions {
		ticker := strings.TrimSpace(p.Ticker)
		if ticker == "" {
			return Snapshot{}, fmt.Errorf("%w: ticker is required", ErrInvalidPortfolio)
		}
		if _, dup := seen[ticker]; dup {
			return Snapshot{}, fmt.Errorf("%w: duplicate ticker %s", ErrInvalidPortfolio, ticker)
		}
		seen[ticker] = struct{}{}
		if p.Weight == nil {
			return Snapshot{}, fmt.Errorf("%w: position %s is missing explicit weight", ErrInvalidPortfolio, ticker)
		}
		w := *p.Weight
		if !isFinite(w) {
			return Snapshot{}, fmt.Errorf("%w: weight for %s must be finite", ErrInvalidPortfolio, ticker)
		}
		curr := p.Currency
		if curr == "" {
			curr = def.BaseCurrency
		}
		if err := curr.Validate(); err != nil {
			return Snapshot{}, fmt.Errorf("%w: ticker %s currency: %v", ErrInvalidPortfolio, ticker, err)
		}
		positions = append(positions, ValuedPosition{
			Ticker:   ticker,
			Currency: curr,
			Weight:   w,
		})
		sumW += w
	}

	sort.Slice(positions, func(i, j int) bool { return positions[i].Ticker < positions[j].Ticker })

	var warnings []fin.Warning
	if math.Abs(sumW-1.0) > tol {
		if !def.NormalizeWeights {
			return Snapshot{}, fmt.Errorf("%w: got %g (tolerance %g)", ErrWeightSum, sumW, tol)
		}
		if sumW == 0 {
			return Snapshot{}, fmt.Errorf("%w: cannot normalize zero total weight", ErrWeightSum)
		}
		for i := range positions {
			positions[i].Weight /= sumW
		}
		warnings = append(warnings, fin.Warning{
			Code:     "WEIGHTS_NORMALIZED",
			Message:  fmt.Sprintf("normalized weights from sum=%g to 1.0 by explicit opt-in", sumW),
			Severity: fin.SeverityWarn,
		})
		sumW = 1.0
	}

	tickers := make([]string, len(positions))
	weights := make([]float64, len(positions))
	for i, p := range positions {
		tickers[i] = p.Ticker
		weights[i] = p.Weight
	}
	return Snapshot{
		BaseCurrency: def.BaseCurrency,
		Positions:    positions,
		Tickers:      tickers,
		Weights:      weights,
		WeightSum:    sumW,
		Benchmark:    def.Benchmark,
		Warnings:     warnings,
	}, nil
}

// ValueFromShares values a share-based portfolio on valuationDate using prices
// (in each position's currency) and fxRates converting foreign currencies into
// def.BaseCurrency (1 unit foreign = fxRate units base). Missing prices,
// zero/negative prices (e.g. delisted), and missing FX rates return errors.
func ValueFromShares(def Definition, valuationDate fin.Date, prices map[string]float64, fxRates map[fin.Currency]float64) (Snapshot, error) {
	if err := def.BaseCurrency.Validate(); err != nil {
		return Snapshot{}, fmt.Errorf("%w: base currency: %v", ErrInvalidPortfolio, err)
	}
	if err := valuationDate.Validate(); err != nil {
		return Snapshot{}, fmt.Errorf("%w: valuation date: %v", ErrInvalidPortfolio, err)
	}
	if len(def.Positions) == 0 {
		return Snapshot{}, fmt.Errorf("%w: at least one position is required", ErrInvalidPortfolio)
	}

	seen := make(map[string]struct{}, len(def.Positions))
	positions := make([]ValuedPosition, 0, len(def.Positions))
	total := 0.0

	for _, p := range def.Positions {
		ticker := strings.TrimSpace(p.Ticker)
		if ticker == "" {
			return Snapshot{}, fmt.Errorf("%w: ticker is required", ErrInvalidPortfolio)
		}
		if _, dup := seen[ticker]; dup {
			return Snapshot{}, fmt.Errorf("%w: duplicate ticker %s", ErrInvalidPortfolio, ticker)
		}
		seen[ticker] = struct{}{}
		if p.Quantity == nil || !isFinite(*p.Quantity) {
			return Snapshot{}, fmt.Errorf("%w: position %s requires finite quantity", ErrInvalidPortfolio, ticker)
		}
		curr := p.Currency
		if curr == "" {
			curr = def.BaseCurrency
		}
		if err := curr.Validate(); err != nil {
			return Snapshot{}, fmt.Errorf("%w: ticker %s currency: %v", ErrInvalidPortfolio, ticker, err)
		}

		price, ok := prices[ticker]
		if !ok {
			return Snapshot{}, fmt.Errorf("%w: %s on %s", ErrMissingPrice, ticker, valuationDate)
		}
		if !isFinite(price) || price <= 0 {
			return Snapshot{}, fmt.Errorf("%w: %s price=%g on %s (possible delist or bad data)", ErrInvalidPrice, ticker, price, valuationDate)
		}

		fx := 1.0
		if curr != def.BaseCurrency {
			rate, ok := fxRates[curr]
			if !ok {
				return Snapshot{}, fmt.Errorf("%w: %s -> %s on %s", ErrMissingFX, curr, def.BaseCurrency, valuationDate)
			}
			if !isFinite(rate) || rate <= 0 {
				return Snapshot{}, fmt.Errorf("%w: invalid FX rate %s -> %s (%g)", ErrMissingFX, curr, def.BaseCurrency, rate)
			}
			fx = rate
		}

		mvBase := (*p.Quantity) * price * fx
		if !isFinite(mvBase) {
			return Snapshot{}, fmt.Errorf("%w: non-finite market value for %s", ErrInvalidPortfolio, ticker)
		}
		positions = append(positions, ValuedPosition{
			Ticker:          ticker,
			Currency:        curr,
			Quantity:        *p.Quantity,
			UnitPrice:       price,
			FXRate:          fx,
			MarketValueBase: fin.Money{Amount: mvBase, Currency: def.BaseCurrency},
		})
		total += mvBase
	}

	if total == 0 {
		return Snapshot{}, fmt.Errorf("%w: total portfolio value is zero on %s", ErrInvalidPortfolio, valuationDate)
	}
	sort.Slice(positions, func(i, j int) bool { return positions[i].Ticker < positions[j].Ticker })

	tickers := make([]string, len(positions))
	weights := make([]float64, len(positions))
	sumW := 0.0
	for i := range positions {
		w := positions[i].MarketValueBase.Amount / total
		positions[i].Weight = w
		tickers[i] = positions[i].Ticker
		weights[i] = w
		sumW += w
	}

	return Snapshot{
		BaseCurrency:  def.BaseCurrency,
		ValuationDate: valuationDate,
		TotalValue:    fin.Money{Amount: total, Currency: def.BaseCurrency},
		Positions:     positions,
		Tickers:       tickers,
		Weights:       weights,
		WeightSum:     sumW,
		Benchmark:     def.Benchmark,
	}, nil
}

// AggregateReturns inner-joins asset ReturnSeries onto their common dates and
// computes the weighted portfolio return series r_{p,t} = sum_i w_i * r_{i,t}.
func AggregateReturns(tickers []string, weights []float64, returns map[string]risk.ReturnSeries) (risk.ReturnSeries, Provenance, error) {
	if len(tickers) == 0 || len(tickers) != len(weights) {
		return risk.ReturnSeries{}, Provenance{}, fmt.Errorf("%w: tickers and weights must be non-empty and equal length", ErrInvalidPortfolio)
	}
	subset := make(map[string]risk.ReturnSeries, len(tickers))
	weightMap := make(map[string]float64, len(tickers))
	for i, tk := range tickers {
		rs, ok := returns[tk]
		if !ok {
			return risk.ReturnSeries{}, Provenance{}, fmt.Errorf("%w: missing return series for %s", ErrMissingPrice, tk)
		}
		subset[tk] = rs
		weightMap[tk] = weights[i]
	}

	dates, rows, sortedAssets, err := risk.AlignReturnSeries(subset)
	if err != nil {
		return risk.ReturnSeries{}, Provenance{}, err
	}
	sortedWeights := make([]float64, len(sortedAssets))
	for j, tk := range sortedAssets {
		sortedWeights[j] = weightMap[tk]
	}

	kind := subset[sortedAssets[0]].Kind
	if kind == "" {
		kind = risk.ReturnSimple
	}
	var warnings []fin.Warning
	if kind == risk.ReturnLog {
		warnings = append(warnings, fin.Warning{
			Code:     "LOG_RETURN_WEIGHTED_APPROX",
			Message:  "portfolio log return approximated as weighted sum of asset log returns; use simple returns for exact cross-sectional aggregation",
			Severity: fin.SeverityInfo,
		})
	}

	pts := make([]risk.ReturnPoint, len(dates))
	for i, d := range dates {
		sum := 0.0
		for j := range sortedAssets {
			sum += sortedWeights[j] * rows[i][j]
		}
		pts[i] = risk.ReturnPoint{Date: d, Value: sum}
	}

	prov := Provenance{
		Tickers:       sortedAssets,
		Weights:       sortedWeights,
		StartDate:     dates[0],
		EndDate:       dates[len(dates)-1],
		Observations:  len(dates),
		MissingPolicy: string(risk.AlignInner),
	}
	return risk.ReturnSeries{Kind: kind, Points: pts, Warnings: warnings}, prov, nil
}

// PortfolioVarianceAndVol computes portfolio variance w^T * Sigma * w, daily
// volatility, and annualized volatility using linalg.QuadraticForm.
func PortfolioVarianceAndVol(weights []float64, cov linalg.Matrix, tradingDays int) (variance, dailyVol, annVol float64, err error) {
	if tradingDays <= 0 {
		return 0, 0, 0, fmt.Errorf("%w: tradingDays must be > 0", ErrInvalidPortfolio)
	}
	v, err := linalg.QuadraticForm(weights, cov)
	if err != nil {
		return 0, 0, 0, err
	}
	if v < -1e-15 {
		return 0, 0, 0, fmt.Errorf("%w: negative portfolio variance %g (covariance not PSD)", ErrInvalidPortfolio, v)
	}
	if v < 0 {
		v = 0
	}
	dVol := math.Sqrt(v)
	return v, dVol, dVol * math.Sqrt(float64(tradingDays)), nil
}

// DiversificationRatio computes the Choueifaty-Coignard diversification ratio:
//
//	DR = (sum_i |w_i| * sqrt(Sigma_ii)) / sqrt(w^T * Sigma * w)
//
// A fully correlated (or single-asset) portfolio has DR == 1; lower correlations
// yield DR > 1. Reuses linalg.QuadraticForm and the diagonal of cov.
func DiversificationRatio(weights []float64, cov linalg.Matrix) (float64, error) {
	if len(weights) == 0 {
		return 0, fmt.Errorf("%w: weights must be non-empty", ErrInvalidPortfolio)
	}
	portVar, err := linalg.QuadraticForm(weights, cov)
	if err != nil {
		return 0, err
	}
	if portVar < -1e-15 {
		return 0, fmt.Errorf("%w: negative portfolio variance %g (covariance not PSD)", ErrInvalidPortfolio, portVar)
	}
	if portVar <= 0 {
		return 0, fmt.Errorf("%w: portfolio variance is zero; diversification ratio is undefined", ErrInvalidPortfolio)
	}

	weightedVol := 0.0
	for i, w := range weights {
		d, err := cov.At(i, i)
		if err != nil {
			return 0, err
		}
		if d < -1e-15 {
			return 0, fmt.Errorf("%w: negative variance %g at diagonal (%d,%d)", ErrInvalidPortfolio, d, i, i)
		}
		if d < 0 {
			d = 0
		}
		weightedVol += math.Abs(w) * math.Sqrt(d)
	}
	return weightedVol / math.Sqrt(portVar), nil
}

// RiskInputs bundles deterministically ordered portfolio inputs for downstream
// risk attribution, VaR/ES, and reporting modules.
type RiskInputs struct {
	Tickers              []string              `json:"tickers" yaml:"tickers"`
	Weights              []float64             `json:"weights" yaml:"weights"`
	AlignedDates         []fin.Date            `json:"aligned_dates" yaml:"aligned_dates"`
	ReturnsMatrix        [][]float64           `json:"returns_matrix" yaml:"returns_matrix"`
	PortfolioReturns     risk.ReturnSeries     `json:"portfolio_returns" yaml:"portfolio_returns"`
	BenchmarkReturns     *risk.ReturnSeries    `json:"benchmark_returns,omitempty" yaml:"benchmark_returns,omitempty"`
	Covariance           risk.CovarianceResult `json:"covariance" yaml:"covariance"`
	PortfolioVariance    float64               `json:"portfolio_variance" yaml:"portfolio_variance"`
	DailyVolatility      float64               `json:"daily_volatility" yaml:"daily_volatility"`
	AnnualizedVolatility float64               `json:"annualized_volatility" yaml:"annualized_volatility"`
	Provenance           Provenance            `json:"provenance" yaml:"provenance"`
	Warnings             []fin.Warning         `json:"warnings,omitempty" yaml:"warnings,omitempty"`
}

// PrepareRiskInputs builds a consistent, ticker-sorted RiskInputs bundle from a
// Snapshot and per-asset return series.
func PrepareRiskInputs(snapshot Snapshot, returns map[string]risk.ReturnSeries, benchmark *risk.ReturnSeries, covCfg config.CovarianceConfig, tradingDays int) (RiskInputs, error) {
	portRet, prov, err := AggregateReturns(snapshot.Tickers, snapshot.Weights, returns)
	if err != nil {
		return RiskInputs{}, err
	}

	subset := make(map[string]risk.ReturnSeries, len(snapshot.Tickers))
	for _, tk := range snapshot.Tickers {
		subset[tk] = returns[tk]
	}
	dates, matrix, sortedAssets, err := risk.AlignReturnSeries(subset)
	if err != nil {
		return RiskInputs{}, err
	}

	covRes, err := risk.EstimateCovariance(subset, covCfg)
	if err != nil {
		return RiskInputs{}, err
	}
	pVar, dVol, aVol, err := PortfolioVarianceAndVol(prov.Weights, covRes.Matrix, tradingDays)
	if err != nil {
		return RiskInputs{}, err
	}

	warnings := append([]fin.Warning(nil), snapshot.Warnings...)
	warnings = append(warnings, portRet.Warnings...)
	warnings = append(warnings, covRes.Warnings...)

	return RiskInputs{
		Tickers:              sortedAssets,
		Weights:              prov.Weights,
		AlignedDates:         dates,
		ReturnsMatrix:        matrix,
		PortfolioReturns:     portRet,
		BenchmarkReturns:     benchmark,
		Covariance:           covRes,
		PortfolioVariance:    pVar,
		DailyVolatility:      dVol,
		AnnualizedVolatility: aVol,
		Provenance:           prov,
		Warnings:             warnings,
	}, nil
}

func isFinite(v float64) bool {
	return !math.IsNaN(v) && !math.IsInf(v, 0)
}
