// Copyright 2026 doguhanniltextra
// SPDX-License-Identifier: Apache-2.0

package config

import (
	"fmt"

	"github.com/equilens/equilens/internal/fin"
)

// VolatilityMethod identifies the volatility estimator.
type VolatilityMethod string

const (
	VolatilityHistorical  VolatilityMethod = "historical"
	VolatilityEWMA        VolatilityMethod = "ewma"
	VolatilityParkinson   VolatilityMethod = "parkinson"
	VolatilityGarmanKlass VolatilityMethod = "garman_klass"
)

// Validate checks whether v is a supported volatility estimator.
func (v VolatilityMethod) Validate() error {
	switch v {
	case VolatilityHistorical, VolatilityEWMA, VolatilityParkinson, VolatilityGarmanKlass:
		return nil
	default:
		return fmt.Errorf("%w: unknown volatility method %q", ErrInvalidConfig, v)
	}
}

// CovarianceEstimator identifies the covariance matrix estimator.
type CovarianceEstimator string

const (
	CovarianceSample     CovarianceEstimator = "sample"
	CovarianceLedoitWolf CovarianceEstimator = "ledoit_wolf"
)

// Validate checks whether c is a supported covariance estimator.
func (c CovarianceEstimator) Validate() error {
	switch c {
	case CovarianceSample, CovarianceLedoitWolf:
		return nil
	default:
		return fmt.Errorf("%w: unknown covariance estimator %q", ErrInvalidConfig, c)
	}
}

// VarMethod identifies a Value-at-Risk calculation method.
type VarMethod string

const (
	VarHistorical    VarMethod = "historical"
	VarParametric    VarMethod = "parametric"
	VarCornishFisher VarMethod = "cornish_fisher"
	VarMonteCarlo    VarMethod = "monte_carlo"
)

// Validate checks whether m is a supported VaR method.
func (m VarMethod) Validate() error {
	switch m {
	case VarHistorical, VarParametric, VarCornishFisher, VarMonteCarlo:
		return nil
	default:
		return fmt.Errorf("%w: unknown VaR method %q", ErrInvalidConfig, m)
	}
}

// InnovationDist identifies the shock distribution used in Monte Carlo VaR.
type InnovationDist string

const (
	InnovationNormal   InnovationDist = "normal"
	InnovationStudentT InnovationDist = "student_t"
)

// Validate checks whether d is a supported Monte Carlo innovation distribution.
func (d InnovationDist) Validate() error {
	switch d {
	case InnovationNormal, InnovationStudentT:
		return nil
	default:
		return fmt.Errorf("%w: unknown innovation distribution %q", ErrInvalidConfig, d)
	}
}

// RiskRunConfig holds the complete schema for a portfolio risk analysis run.
type RiskRunConfig struct {
	Run       RunConfig       `json:"run" yaml:"run"`
	Portfolio PortfolioConfig `json:"portfolio" yaml:"portfolio"`
	Risk      RiskConfig      `json:"risk" yaml:"risk"`
	Output    OutputConfig    `json:"output" yaml:"output"`
}

// PortfolioConfig defines the portfolio holdings, base currency, and optional benchmark.
type PortfolioConfig struct {
	BaseCurrency fin.Currency     `json:"base_currency" yaml:"base_currency"`
	Positions    []PositionConfig `json:"positions" yaml:"positions"`
	Benchmark    string           `json:"benchmark,omitempty" yaml:"benchmark,omitempty"`
}

// PositionConfig identifies one portfolio holding and its decimal weight (or quantity).
type PositionConfig struct {
	Ticker   string   `json:"ticker" yaml:"ticker"`
	Weight   float64  `json:"weight" yaml:"weight"`
	Quantity *float64 `json:"quantity,omitempty" yaml:"quantity,omitempty"`
	Prices   string   `json:"prices,omitempty" yaml:"prices,omitempty"`
}

// RiskConfig defines the risk horizon, confidence levels, and estimators.
type RiskConfig struct {
	Window           WindowConfig          `json:"window" yaml:"window"`
	ConfidenceLevels []float64             `json:"confidence_levels" yaml:"confidence_levels"`
	HorizonDays      int                   `json:"horizon_days" yaml:"horizon_days"`
	Volatility       VolatilityConfig      `json:"volatility" yaml:"volatility"`
	Covariance       CovarianceConfig      `json:"covariance" yaml:"covariance"`
	VarMethods       []VarMethod           `json:"var_methods" yaml:"var_methods"`
	MonteCarlo       *RiskMonteCarloConfig `json:"monte_carlo,omitempty" yaml:"monte_carlo,omitempty"`
	RiskFree         float64               `json:"risk_free" yaml:"risk_free"`
	Stress           []StressScenario      `json:"stress,omitempty" yaml:"stress,omitempty"`
	Backtest         *BacktestConfig       `json:"backtest,omitempty" yaml:"backtest,omitempty"`
}

// WindowConfig defines the calendar date range [Start, End] for historical risk series.
type WindowConfig struct {
	Start fin.Date `json:"start" yaml:"start"`
	End   fin.Date `json:"end" yaml:"end"`
}

// VolatilityConfig configures volatility estimation.
type VolatilityConfig struct {
	Method      VolatilityMethod `json:"method" yaml:"method"`
	Lambda      float64          `json:"lambda,omitempty" yaml:"lambda,omitempty"`
	TradingDays int              `json:"trading_days" yaml:"trading_days"`
	Window      int              `json:"window,omitempty" yaml:"window,omitempty"`
}

// CovarianceConfig configures covariance matrix estimation and shrinkage.
type CovarianceConfig struct {
	Estimator CovarianceEstimator `json:"estimator" yaml:"estimator"`
	Shrinkage *float64            `json:"shrinkage,omitempty" yaml:"shrinkage,omitempty"`
}

// RiskMonteCarloConfig configures Monte Carlo VaR / ES simulation.
type RiskMonteCarloConfig struct {
	Simulations int            `json:"simulations" yaml:"simulations"`
	Innovations InnovationDist `json:"innovations" yaml:"innovations"`
	DoF         float64        `json:"dof,omitempty" yaml:"dof,omitempty"`
}

// StressScenario defines a named shock applied to factors or tickers (decimal return).
type StressScenario struct {
	Name   string             `json:"name" yaml:"name"`
	Shocks map[string]float64 `json:"shocks" yaml:"shocks"`
}

// BacktestConfig configures VaR backtesting.
type BacktestConfig struct {
	Enabled          bool `json:"enabled" yaml:"enabled"`
	EstimationWindow int  `json:"estimation_window" yaml:"estimation_window"`
}
