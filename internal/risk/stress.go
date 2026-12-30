// Copyright 2026 doguhanniltextra
// SPDX-License-Identifier: Apache-2.0

package risk

import (
	"errors"
	"fmt"
	"math"
	"sort"

	"github.com/equilens/equilens/internal/fin"
)

// StressCaveat clarifies that stress losses are deterministic scenario outcomes.
const StressCaveat = "Stress losses are deterministic scenario outcomes, not probability estimates or VaR."

// ErrUnreachableTarget is returned when reverse stress cannot hit the target
// loss within the configured shock bounds or because portfolio sensitivity is zero.
var ErrUnreachableTarget = errors.New("risk: reverse stress target loss is unreachable")

// HistoricalScenarioResult summarizes replaying a historical window against
// current static portfolio weights.
type HistoricalScenarioResult struct {
	ScenarioName      string        `json:"scenario_name" yaml:"scenario_name"`
	StartDate         fin.Date      `json:"start_date" yaml:"start_date"`
	EndDate           fin.Date      `json:"end_date" yaml:"end_date"`
	Observations      int           `json:"observations" yaml:"observations"`
	WeightBasis       string        `json:"weight_basis" yaml:"weight_basis"`
	CumulativeReturn  float64       `json:"cumulative_return" yaml:"cumulative_return"`
	WorstPeriodReturn float64       `json:"worst_period_return" yaml:"worst_period_return"`
	MaxDrawdown       float64       `json:"max_drawdown" yaml:"max_drawdown"`
	EstimatedLoss     float64       `json:"estimated_loss" yaml:"estimated_loss"`
	LossMonetary      float64       `json:"loss_monetary,omitempty" yaml:"loss_monetary,omitempty"`
	Note              string        `json:"note" yaml:"note"`
	Warnings          []fin.Warning `json:"warnings,omitempty" yaml:"warnings,omitempty"`
}

// RunHistoricalStress replays [startDate, endDate] across aligned asset return
// series using current static portfolio weights. Dates outside the window are
// excluded. Returns positive EstimatedLoss when cumulative return is negative.
func RunHistoricalStress(scenarioName string, tickers []string, weights []float64, returns map[string]ReturnSeries, startDate, endDate fin.Date, portfolioValue float64) (HistoricalScenarioResult, error) {
	if len(tickers) == 0 || len(tickers) != len(weights) {
		return HistoricalScenarioResult{}, fmt.Errorf("%w: tickers and weights must be non-empty and equal length", ErrInvalidInput)
	}
	if err := startDate.Validate(); err != nil {
		return HistoricalScenarioResult{}, err
	}
	if err := endDate.Validate(); err != nil {
		return HistoricalScenarioResult{}, err
	}
	if endDate < startDate {
		return HistoricalScenarioResult{}, fmt.Errorf("%w: endDate must be >= startDate", ErrInvalidInput)
	}
	if !isFinite(portfolioValue) || portfolioValue < 0 {
		return HistoricalScenarioResult{}, fmt.Errorf("%w: portfolioValue must be finite and non-negative", ErrInvalidInput)
	}

	subset := make(map[string]ReturnSeries, len(tickers))
	weightMap := make(map[string]float64, len(tickers))
	for i, tk := range tickers {
		rs, ok := returns[tk]
		if !ok {
			return HistoricalScenarioResult{}, fmt.Errorf("%w: missing return series for %s", ErrInsufficientData, tk)
		}
		subset[tk] = rs
		weightMap[tk] = weights[i]
	}

	dates, rows, sortedAssets, err := AlignReturnSeries(subset)
	if err != nil {
		return HistoricalScenarioResult{}, err
	}

	kind := subset[sortedAssets[0]].Kind
	if kind == "" {
		kind = ReturnSimple
	}

	cumEquity := 1.0
	worst := math.Inf(1)
	count := 0
	var actualStart, actualEnd fin.Date
	var portRetPts []ReturnPoint
	for i, d := range dates {
		if d < startDate || d > endDate {
			continue
		}
		if count == 0 {
			actualStart = d
		}
		actualEnd = d
		pRet := 0.0
		for j, tk := range sortedAssets {
			r := rows[i][j]
			if kind == ReturnLog {
				r = math.Expm1(r)
			}
			pRet += weightMap[tk] * r
		}
		if pRet < worst {
			worst = pRet
		}
		cumEquity *= 1.0 + pRet
		portRetPts = append(portRetPts, ReturnPoint{Date: d, Value: pRet})
		count++
	}
	if count == 0 {
		return HistoricalScenarioResult{}, fmt.Errorf("%w: no aligned return dates in [%s, %s]", ErrNoCommonDates, startDate, endDate)
	}

	maxDD := 0.0
	if ddRes, ddErr := ComputeDrawdownFromReturns(ReturnSeries{Kind: ReturnSimple, Points: portRetPts}, 1.0, 1); ddErr == nil {
		maxDD = ddRes.MaxDrawdown
	}

	cumRet := cumEquity - 1.0
	loss := -cumRet
	return HistoricalScenarioResult{
		ScenarioName:      scenarioName,
		StartDate:         actualStart,
		EndDate:           actualEnd,
		Observations:      count,
		WeightBasis:       "current_weights",
		CumulativeReturn:  cumRet,
		WorstPeriodReturn: worst,
		MaxDrawdown:       maxDD,
		EstimatedLoss:     loss,
		LossMonetary:      loss * portfolioValue,
		Note:              StressCaveat,
	}, nil
}

// ShockUnit identifies the unit of a FactorShock value.
type ShockUnit string

const (
	// ShockFraction represents a decimal shock (e.g. -0.20 = -20%).
	ShockFraction ShockUnit = "fraction"
	// ShockPercent represents percentage points (e.g. -20 = -20%).
	ShockPercent ShockUnit = "percent"
	// ShockBps represents basis points (e.g. 300 = +3.00%).
	ShockBps ShockUnit = "bps"
)

// ValidateAndConvert checks the shock unit and returns its decimal fraction.
func (s FactorShock) ValidateAndConvert() (float64, error) {
	if s.Factor == "" {
		return 0, fmt.Errorf("%w: factor name is required", ErrInvalidInput)
	}
	if !isFinite(s.Value) {
		return 0, fmt.Errorf("%w: shock value for factor %s", ErrNonFinite, s.Factor)
	}
	switch s.Unit {
	case ShockFraction, "":
		return s.Value, nil
	case ShockPercent:
		return s.Value / 100.0, nil
	case ShockBps:
		return s.Value / 10000.0, nil
	default:
		return 0, fmt.Errorf("%w: unknown shock unit %q for factor %s", ErrInvalidInput, s.Unit, s.Factor)
	}
}

// FactorShock defines a hypothetical shock to a named risk factor.
type FactorShock struct {
	Factor string    `json:"factor" yaml:"factor"`
	Value  float64   `json:"value" yaml:"value"`
	Unit   ShockUnit `json:"unit" yaml:"unit"`
}

// FactorStressResult summarizes a hypothetical factor-shock stress test.
type FactorStressResult struct {
	ScenarioName    string             `json:"scenario_name" yaml:"scenario_name"`
	FactorShocks    []FactorShock      `json:"factor_shocks" yaml:"factor_shocks"`
	BetaSource      string             `json:"beta_source" yaml:"beta_source"`
	AssetImpacts    map[string]float64 `json:"asset_impacts" yaml:"asset_impacts"`
	PortfolioReturn float64            `json:"portfolio_return" yaml:"portfolio_return"`
	PortfolioLoss   float64            `json:"portfolio_loss" yaml:"portfolio_loss"`
	LossMonetary    float64            `json:"loss_monetary,omitempty" yaml:"loss_monetary,omitempty"`
	Note            string             `json:"note" yaml:"note"`
	Warnings        []fin.Warning      `json:"warnings,omitempty" yaml:"warnings,omitempty"`
}

// RunFactorStress maps hypothetical factor shocks to portfolio assets through
// betas[ticker][factor] and computes the linear portfolio impact.
func RunFactorStress(scenarioName string, tickers []string, weights []float64, shocks []FactorShock, betas map[string]map[string]float64, betaSource string, portfolioValue float64) (FactorStressResult, error) {
	n := len(tickers)
	if n == 0 || len(weights) != n {
		return FactorStressResult{}, fmt.Errorf("%w: tickers and weights must be non-empty and equal length", ErrInvalidInput)
	}
	if len(shocks) == 0 {
		return FactorStressResult{}, fmt.Errorf("%w: at least one factor shock is required", ErrInvalidInput)
	}
	if !isFinite(portfolioValue) || portfolioValue < 0 {
		return FactorStressResult{}, fmt.Errorf("%w: portfolioValue must be finite and non-negative", ErrInvalidInput)
	}

	shockFrac := make(map[string]float64, len(shocks))
	for _, sh := range shocks {
		f, err := sh.ValidateAndConvert()
		if err != nil {
			return FactorStressResult{}, err
		}
		shockFrac[sh.Factor] = f
	}

	assetImpacts := make(map[string]float64, n)
	portRet := 0.0
	var warnings []fin.Warning

	sortedIdx := make([]int, n)
	for i := range sortedIdx {
		sortedIdx[i] = i
	}
	sort.Slice(sortedIdx, func(a, b int) bool { return tickers[sortedIdx[a]] < tickers[sortedIdx[b]] })

	for _, i := range sortedIdx {
		tk := tickers[i]
		assetBetas := betas[tk]
		impact := 0.0
		mapped := false
		for _, sh := range shocks {
			b, ok := assetBetas[sh.Factor]
			if !ok {
				continue
			}
			if !isFinite(b) {
				return FactorStressResult{}, fmt.Errorf("%w: non-finite beta for %s/%s", ErrNonFinite, tk, sh.Factor)
			}
			impact += b * shockFrac[sh.Factor]
			mapped = true
		}
		if !mapped {
			warnings = append(warnings, fin.Warning{
				Code:     "FACTOR_BETA_MISSING",
				Message:  fmt.Sprintf("asset %s has no beta mapping for any shocked factor; impact treated as 0", tk),
				Severity: fin.SeverityWarn,
			})
		}
		assetImpacts[tk] = impact
		portRet += weights[i] * impact
	}

	loss := -portRet
	return FactorStressResult{
		ScenarioName:    scenarioName,
		FactorShocks:    append([]FactorShock(nil), shocks...),
		BetaSource:      betaSource,
		AssetImpacts:    assetImpacts,
		PortfolioReturn: portRet,
		PortfolioLoss:   loss,
		LossMonetary:    loss * portfolioValue,
		Note:            StressCaveat,
		Warnings:        warnings,
	}, nil
}

// ReverseStressResult reports the outcome of a bounded reverse stress search.
type ReverseStressResult struct {
	Found        bool    `json:"found" yaml:"found"`
	Method       string  `json:"method" yaml:"method"`
	TargetLoss   float64 `json:"target_loss" yaml:"target_loss"`
	ShockScalar  float64 `json:"shock_scalar" yaml:"shock_scalar"`
	AchievedLoss float64 `json:"achieved_loss" yaml:"achieved_loss"`
	Residual     float64 `json:"residual" yaml:"residual"`
	MaxAbsShock  float64 `json:"max_abs_shock" yaml:"max_abs_shock"`
	Tolerance    float64 `json:"tolerance" yaml:"tolerance"`
	Note         string  `json:"note" yaml:"note"`
}

// RunReverseStress finds the smallest-magnitude scalar factor shock s within
// [-maxAbsShock, maxAbsShock] such that linear portfolio loss
// -sum_i(weights[i] * sensitivities[i] * s) equals targetLoss (> 0).
// Returns ErrUnreachableTarget if aggregate sensitivity is zero or |s| exceeds
// maxAbsShock.
func RunReverseStress(tickers []string, weights, sensitivities []float64, targetLoss, maxAbsShock, tolerance float64) (ReverseStressResult, error) {
	n := len(tickers)
	if n == 0 || len(weights) != n || len(sensitivities) != n {
		return ReverseStressResult{}, fmt.Errorf("%w: tickers, weights, and sensitivities must be non-empty and equal length", ErrInvalidInput)
	}
	if !isFinite(targetLoss) || targetLoss <= 0 {
		return ReverseStressResult{}, fmt.Errorf("%w: targetLoss must be finite and > 0", ErrInvalidInput)
	}
	if !isFinite(maxAbsShock) || maxAbsShock <= 0 {
		return ReverseStressResult{}, fmt.Errorf("%w: maxAbsShock must be finite and > 0", ErrInvalidInput)
	}
	if !isFinite(tolerance) || tolerance < 0 {
		return ReverseStressResult{}, fmt.Errorf("%w: tolerance must be finite and >= 0", ErrInvalidInput)
	}

	aggSens := 0.0
	for i := 0; i < n; i++ {
		if !isFinite(weights[i]) || !isFinite(sensitivities[i]) {
			return ReverseStressResult{}, fmt.Errorf("%w: non-finite weight or sensitivity at index %d", ErrNonFinite, i)
		}
		aggSens += weights[i] * sensitivities[i]
	}
	if aggSens == 0 {
		return ReverseStressResult{}, fmt.Errorf("%w: aggregate portfolio sensitivity is zero", ErrUnreachableTarget)
	}

	// Solve -aggSens * s = targetLoss => s = -targetLoss / aggSens.
	shock := -targetLoss / aggSens
	if math.Abs(shock) > maxAbsShock {
		return ReverseStressResult{}, fmt.Errorf("%w: required shock %g exceeds bound [-%g, %g]", ErrUnreachableTarget, shock, maxAbsShock, maxAbsShock)
	}

	achieved := -aggSens * shock
	residual := math.Abs(achieved - targetLoss)
	return ReverseStressResult{
		Found:        residual <= tolerance,
		Method:       "analytic_bounded_linear",
		TargetLoss:   targetLoss,
		ShockScalar:  shock,
		AchievedLoss: achieved,
		Residual:     residual,
		MaxAbsShock:  maxAbsShock,
		Tolerance:    tolerance,
		Note:         StressCaveat,
	}, nil
}
