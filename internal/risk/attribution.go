// Copyright 2026 doguhanniltextra
// SPDX-License-Identifier: Apache-2.0

package risk

import (
	"fmt"
	"math"
	"sort"

	"github.com/equilens/equilens/internal/fin"
	"github.com/equilens/equilens/internal/mathx/dist"
	"github.com/equilens/equilens/internal/mathx/linalg"
)

// AssetRiskContribution holds marginal and Euler component risk contributions
// for a single portfolio position.
type AssetRiskContribution struct {
	Ticker       string  `json:"ticker" yaml:"ticker"`
	Weight       float64 `json:"weight" yaml:"weight"`
	MarginalVol  float64 `json:"marginal_vol" yaml:"marginal_vol"`
	ComponentVol float64 `json:"component_vol" yaml:"component_vol"`
	VolShare     float64 `json:"vol_share" yaml:"vol_share"`
	MarginalVaR  float64 `json:"marginal_var,omitempty" yaml:"marginal_var,omitempty"`
	ComponentVaR float64 `json:"component_var,omitempty" yaml:"component_var,omitempty"`
	VaRShare     float64 `json:"var_share,omitempty" yaml:"var_share,omitempty"`
	MarginalES   float64 `json:"marginal_es,omitempty" yaml:"marginal_es,omitempty"`
	ComponentES  float64 `json:"component_es,omitempty" yaml:"component_es,omitempty"`
	ESShare      float64 `json:"es_share,omitempty" yaml:"es_share,omitempty"`
}

// AttributionResult summarizes Euler risk decomposition for portfolio volatility
// and (optionally) parametric normal VaR or ES.
type AttributionResult struct {
	PortfolioVolatility float64                 `json:"portfolio_volatility" yaml:"portfolio_volatility"`
	PortfolioVaR        float64                 `json:"portfolio_var,omitempty" yaml:"portfolio_var,omitempty"`
	PortfolioES         float64                 `json:"portfolio_es,omitempty" yaml:"portfolio_es,omitempty"`
	HasVaRAttribution   bool                    `json:"has_var_attribution" yaml:"has_var_attribution"`
	HasESAttribution    bool                    `json:"has_es_attribution,omitempty" yaml:"has_es_attribution,omitempty"`
	ConfidenceLevel     float64                 `json:"confidence_level,omitempty" yaml:"confidence_level,omitempty"`
	HorizonDays         int                     `json:"horizon_days,omitempty" yaml:"horizon_days,omitempty"`
	TradingDays         int                     `json:"trading_days,omitempty" yaml:"trading_days,omitempty"`
	PortfolioValue      float64                 `json:"portfolio_value,omitempty" yaml:"portfolio_value,omitempty"`
	VolSumDelta         float64                 `json:"vol_sum_delta" yaml:"vol_sum_delta"`
	VaRSumDelta         float64                 `json:"var_sum_delta,omitempty" yaml:"var_sum_delta,omitempty"`
	ESSumDelta          float64                 `json:"es_sum_delta,omitempty" yaml:"es_sum_delta,omitempty"`
	Assumptions         []string                `json:"assumptions" yaml:"assumptions"`
	Contributions       []AssetRiskContribution `json:"contributions" yaml:"contributions"`
	Warnings            []fin.Warning           `json:"warnings,omitempty" yaml:"warnings,omitempty"`
}

// DecomposeVolatility computes Euler marginal and component volatility
// contributions for sigma_p = sqrt(w^T * Sigma * w) * sqrt(tradingDays).
// Component contributions satisfy sum_i(ComponentVol_i) == PortfolioVolatility
// within floating-point tolerance (reported in VolSumDelta). Zero portfolio
// variance returns ErrZeroVariance without leaking NaN or Inf.
func DecomposeVolatility(tickers []string, weights []float64, cov linalg.Matrix, tradingDays int) (AttributionResult, error) {
	n := len(tickers)
	if n == 0 || len(weights) != n {
		return AttributionResult{}, fmt.Errorf("%w: tickers and weights must be non-empty and equal length", ErrInvalidInput)
	}
	if tradingDays <= 0 {
		return AttributionResult{}, fmt.Errorf("%w: tradingDays must be > 0", ErrInvalidInput)
	}
	if cov.Rows() != n || cov.Cols() != n {
		return AttributionResult{}, fmt.Errorf("%w: covariance (%dx%d) does not match %d tickers", ErrInvalidInput, cov.Rows(), cov.Cols(), n)
	}
	for i, w := range weights {
		if !isFinite(w) {
			return AttributionResult{}, fmt.Errorf("%w: weight at index %d", ErrNonFinite, i)
		}
	}

	sym, err := linalg.Symmetrize(cov, linalg.DefaultSymmetryTol)
	if err != nil {
		return AttributionResult{}, err
	}
	portVar, err := linalg.QuadraticForm(weights, sym)
	if err != nil {
		return AttributionResult{}, err
	}
	if portVar < -1e-15 {
		return AttributionResult{}, fmt.Errorf("%w: negative portfolio variance %g", ErrInvalidInput, portVar)
	}
	if portVar <= 0 {
		return AttributionResult{}, fmt.Errorf("%w: portfolio volatility is zero; marginal contributions are undefined", ErrZeroVariance)
	}

	annScale := math.Sqrt(float64(tradingDays))
	dailyVol := math.Sqrt(portVar)
	annVol := dailyVol * annScale

	sigmaW, err := linalg.MatVecMul(sym, weights)
	if err != nil {
		return AttributionResult{}, err
	}

	contribs := make([]AssetRiskContribution, n)
	compSum := 0.0
	for i := 0; i < n; i++ {
		mVol := (sigmaW[i] / dailyVol) * annScale
		cVol := weights[i] * mVol
		compSum += cVol
		contribs[i] = AssetRiskContribution{
			Ticker:       tickers[i],
			Weight:       weights[i],
			MarginalVol:  mVol,
			ComponentVol: cVol,
			VolShare:     cVol / annVol,
		}
	}
	sort.Slice(contribs, func(i, j int) bool { return contribs[i].Ticker < contribs[j].Ticker })

	return AttributionResult{
		PortfolioVolatility: annVol,
		HasVaRAttribution:   false,
		TradingDays:         tradingDays,
		VolSumDelta:         math.Abs(compSum - annVol),
		Assumptions: []string{
			"Euler homogeneous decomposition of portfolio volatility sqrt(w^T * Sigma * w)",
			fmt.Sprintf("annualized using sqrt(%d) scaling", tradingDays),
		},
		Contributions: contribs,
	}, nil
}

// DecomposeParametricVaR computes Euler marginal and component contributions to
// parametric normal VaR:
//
//	VaR_p = scale * (-(w^T * mu * h) - z_alpha * sqrt(h) * sqrt(w^T * Sigma * w))
//
// where scale is portfolioValue when > 0 (otherwise 1.0 for loss fraction).
// Sum of ComponentVaR equals PortfolioVaR within floating-point tolerance.
func DecomposeParametricVaR(tickers []string, weights, means []float64, cov linalg.Matrix, confidenceLevel float64, horizon int, portfolioValue float64) (AttributionResult, error) {
	n := len(tickers)
	if n == 0 || len(weights) != n || len(means) != n {
		return AttributionResult{}, fmt.Errorf("%w: tickers, weights, and means must be non-empty and equal length", ErrInvalidInput)
	}
	if !isFinite(confidenceLevel) || confidenceLevel <= 0 || confidenceLevel >= 1 {
		return AttributionResult{}, fmt.Errorf("%w: confidenceLevel must be in (0, 1)", ErrInvalidInput)
	}
	if horizon < 1 {
		return AttributionResult{}, fmt.Errorf("%w: horizon must be >= 1", ErrInvalidInput)
	}
	if !isFinite(portfolioValue) || portfolioValue < 0 {
		return AttributionResult{}, fmt.Errorf("%w: portfolioValue must be finite and non-negative", ErrInvalidInput)
	}
	if cov.Rows() != n || cov.Cols() != n {
		return AttributionResult{}, fmt.Errorf("%w: covariance (%dx%d) does not match %d tickers", ErrInvalidInput, cov.Rows(), cov.Cols(), n)
	}
	for i := 0; i < n; i++ {
		if !isFinite(weights[i]) || !isFinite(means[i]) {
			return AttributionResult{}, fmt.Errorf("%w: non-finite weight or mean at index %d", ErrNonFinite, i)
		}
	}

	sym, err := linalg.Symmetrize(cov, linalg.DefaultSymmetryTol)
	if err != nil {
		return AttributionResult{}, err
	}
	portVar, err := linalg.QuadraticForm(weights, sym)
	if err != nil {
		return AttributionResult{}, err
	}
	if portVar < -1e-15 {
		return AttributionResult{}, fmt.Errorf("%w: negative portfolio variance %g", ErrInvalidInput, portVar)
	}
	if portVar <= 0 {
		return AttributionResult{}, fmt.Errorf("%w: portfolio volatility is zero; VaR marginal contributions are undefined", ErrZeroVariance)
	}

	norm, err := dist.NewNormal(0, 1)
	if err != nil {
		return AttributionResult{}, err
	}
	alpha := 1.0 - confidenceLevel
	zAlpha, err := norm.InvCDF(alpha)
	if err != nil {
		return AttributionResult{}, err
	}

	scale := 1.0
	if portfolioValue > 0 {
		scale = portfolioValue
	}
	h := float64(horizon)
	sqrtH := math.Sqrt(h)
	dailyVol := math.Sqrt(portVar)
	portMean := 0.0
	for i := 0; i < n; i++ {
		portMean += weights[i] * means[i]
	}

	totalVaR := scale * (-(portMean * h) - zAlpha*sqrtH*dailyVol)
	sigmaW, err := linalg.MatVecMul(sym, weights)
	if err != nil {
		return AttributionResult{}, err
	}

	contribs := make([]AssetRiskContribution, n)
	volSum := 0.0
	varSum := 0.0
	for i := 0; i < n; i++ {
		mVolDaily := sigmaW[i] / dailyVol
		cVolDaily := weights[i] * mVolDaily
		mVaR := scale * (-(means[i] * h) - zAlpha*sqrtH*mVolDaily)
		cVaR := weights[i] * mVaR
		volSum += cVolDaily
		varSum += cVaR
		varShare := 0.0
		if totalVaR != 0 {
			varShare = cVaR / totalVaR
		}
		contribs[i] = AssetRiskContribution{
			Ticker:       tickers[i],
			Weight:       weights[i],
			MarginalVol:  mVolDaily,
			ComponentVol: cVolDaily,
			VolShare:     cVolDaily / dailyVol,
			MarginalVaR:  mVaR,
			ComponentVaR: cVaR,
			VaRShare:     varShare,
		}
	}
	sort.Slice(contribs, func(i, j int) bool { return contribs[i].Ticker < contribs[j].Ticker })

	var warnings []fin.Warning
	if horizon > 1 {
		warnings = append(warnings, sqrtTimeCaveatWarning(horizon))
	}

	return AttributionResult{
		PortfolioVolatility: dailyVol,
		PortfolioVaR:        totalVaR,
		HasVaRAttribution:   true,
		ConfidenceLevel:     confidenceLevel,
		HorizonDays:         horizon,
		PortfolioValue:      portfolioValue,
		VolSumDelta:         math.Abs(volSum - dailyVol),
		VaRSumDelta:         math.Abs(varSum - totalVaR),
		Assumptions: []string{
			"multivariate normal return distribution",
			"linear portfolio P&L in asset returns",
			fmt.Sprintf("horizon=%d scaled via sqrt(h) assuming i.i.d. returns", horizon),
		},
		Contributions: contribs,
		Warnings:      warnings,
	}, nil
}

// DecomposeParametricES computes Euler marginal and component contributions to
// closed-form parametric normal Expected Shortfall (CVaR):
//
//	ES_p = scale * (-(w^T * mu * h) + (phi(z_alpha)/alpha) * sqrt(h) * sqrt(w^T * Sigma * w))
//
// where alpha = 1 - confidenceLevel and scale is portfolioValue when > 0
// (otherwise 1.0 for loss fraction). Sum of ComponentES equals PortfolioES
// within floating-point tolerance (reported in ESSumDelta).
func DecomposeParametricES(tickers []string, weights, means []float64, cov linalg.Matrix, confidenceLevel float64, horizon int, portfolioValue float64) (AttributionResult, error) {
	n := len(tickers)
	if n == 0 || len(weights) != n || len(means) != n {
		return AttributionResult{}, fmt.Errorf("%w: tickers, weights, and means must be non-empty and equal length", ErrInvalidInput)
	}
	if !isFinite(confidenceLevel) || confidenceLevel <= 0 || confidenceLevel >= 1 {
		return AttributionResult{}, fmt.Errorf("%w: confidenceLevel must be in (0, 1)", ErrInvalidInput)
	}
	if horizon < 1 {
		return AttributionResult{}, fmt.Errorf("%w: horizon must be >= 1", ErrInvalidInput)
	}
	if !isFinite(portfolioValue) || portfolioValue < 0 {
		return AttributionResult{}, fmt.Errorf("%w: portfolioValue must be finite and non-negative", ErrInvalidInput)
	}
	if cov.Rows() != n || cov.Cols() != n {
		return AttributionResult{}, fmt.Errorf("%w: covariance (%dx%d) does not match %d tickers", ErrInvalidInput, cov.Rows(), cov.Cols(), n)
	}
	for i := 0; i < n; i++ {
		if !isFinite(weights[i]) || !isFinite(means[i]) {
			return AttributionResult{}, fmt.Errorf("%w: non-finite weight or mean at index %d", ErrNonFinite, i)
		}
	}

	sym, err := linalg.Symmetrize(cov, linalg.DefaultSymmetryTol)
	if err != nil {
		return AttributionResult{}, err
	}
	portVar, err := linalg.QuadraticForm(weights, sym)
	if err != nil {
		return AttributionResult{}, err
	}
	if portVar < -1e-15 {
		return AttributionResult{}, fmt.Errorf("%w: negative portfolio variance %g", ErrInvalidInput, portVar)
	}
	if portVar <= 0 {
		return AttributionResult{}, fmt.Errorf("%w: portfolio volatility is zero; ES marginal contributions are undefined", ErrZeroVariance)
	}

	norm, err := dist.NewNormal(0, 1)
	if err != nil {
		return AttributionResult{}, err
	}
	alpha := 1.0 - confidenceLevel
	zAlpha, err := norm.InvCDF(alpha)
	if err != nil {
		return AttributionResult{}, err
	}
	phiZ, err := norm.PDF(zAlpha)
	if err != nil {
		return AttributionResult{}, err
	}
	esMult := phiZ / alpha

	scale := 1.0
	if portfolioValue > 0 {
		scale = portfolioValue
	}
	h := float64(horizon)
	sqrtH := math.Sqrt(h)
	dailyVol := math.Sqrt(portVar)
	portMean := 0.0
	for i := 0; i < n; i++ {
		portMean += weights[i] * means[i]
	}

	totalES := scale * (-(portMean * h) + esMult*sqrtH*dailyVol)
	sigmaW, err := linalg.MatVecMul(sym, weights)
	if err != nil {
		return AttributionResult{}, err
	}

	contribs := make([]AssetRiskContribution, n)
	volSum := 0.0
	esSum := 0.0
	for i := 0; i < n; i++ {
		mVolDaily := sigmaW[i] / dailyVol
		cVolDaily := weights[i] * mVolDaily
		mES := scale * (-(means[i] * h) + esMult*sqrtH*mVolDaily)
		cES := weights[i] * mES
		volSum += cVolDaily
		esSum += cES
		esShare := 0.0
		if totalES != 0 {
			esShare = cES / totalES
		}
		contribs[i] = AssetRiskContribution{
			Ticker:       tickers[i],
			Weight:       weights[i],
			MarginalVol:  mVolDaily,
			ComponentVol: cVolDaily,
			VolShare:     cVolDaily / dailyVol,
			MarginalES:   mES,
			ComponentES:  cES,
			ESShare:      esShare,
		}
	}
	sort.Slice(contribs, func(i, j int) bool { return contribs[i].Ticker < contribs[j].Ticker })

	var warnings []fin.Warning
	if horizon > 1 {
		warnings = append(warnings, sqrtTimeCaveatWarning(horizon))
	}

	return AttributionResult{
		PortfolioVolatility: dailyVol,
		PortfolioES:         totalES,
		HasESAttribution:    true,
		ConfidenceLevel:     confidenceLevel,
		HorizonDays:         horizon,
		PortfolioValue:      portfolioValue,
		VolSumDelta:         math.Abs(volSum - dailyVol),
		ESSumDelta:          math.Abs(esSum - totalES),
		Assumptions: []string{
			"multivariate normal return distribution",
			"linear portfolio P&L in asset returns",
			fmt.Sprintf("closed-form normal Expected Shortfall with horizon=%d scaled via sqrt(h)", horizon),
		},
		Contributions: contribs,
		Warnings:      warnings,
	}, nil
}
