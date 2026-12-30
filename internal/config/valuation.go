// Copyright 2026 doguhanniltextra
// SPDX-License-Identifier: Apache-2.0

package config

import (
	"encoding/json"
	"fmt"

	"gopkg.in/yaml.v3"
)

// BetaSource identifies how equity beta is obtained.
type BetaSource string

const (
	BetaSourcePeers  BetaSource = "peers"
	BetaSourceOLS    BetaSource = "ols"
	BetaSourceCustom BetaSource = "custom"
	BetaSourceBlume  BetaSource = "blume"
)

// Validate checks whether b is a supported beta source.
func (b BetaSource) Validate() error {
	switch b {
	case BetaSourcePeers, BetaSourceOLS, BetaSourceCustom, BetaSourceBlume:
		return nil
	default:
		return fmt.Errorf("%w: unknown beta source %q", ErrInvalidConfig, b)
	}
}

// CapitalStructureMode identifies how debt-to-capital weights are determined.
type CapitalStructureMode string

const (
	CapitalStructureTarget CapitalStructureMode = "target"
	CapitalStructureMarket CapitalStructureMode = "market"
	CapitalStructureBook   CapitalStructureMode = "book"
)

// Validate checks whether m is a supported capital structure mode.
func (m CapitalStructureMode) Validate() error {
	switch m {
	case CapitalStructureTarget, CapitalStructureMarket, CapitalStructureBook:
		return nil
	default:
		return fmt.Errorf("%w: unknown capital structure mode %q", ErrInvalidConfig, m)
	}
}

// RampPath identifies how a driver transitions between Start and End values.
type RampPath string

const (
	RampPathLinear   RampPath = "linear"
	RampPathStep     RampPath = "step"
	RampPathConstant RampPath = "constant"
)

// Validate checks whether p is a supported driver ramp path.
func (p RampPath) Validate() error {
	switch p {
	case RampPathLinear, RampPathStep, RampPathConstant:
		return nil
	default:
		return fmt.Errorf("%w: unknown ramp path %q", ErrInvalidConfig, p)
	}
}

// TerminalMethod identifies the DCF terminal value method.
type TerminalMethod string

const (
	TerminalGordon       TerminalMethod = "gordon"
	TerminalExitMultiple TerminalMethod = "exit_multiple"
	TerminalBoth         TerminalMethod = "both"
)

// Validate checks whether t is a supported terminal value method.
func (t TerminalMethod) Validate() error {
	switch t {
	case TerminalGordon, TerminalExitMultiple, TerminalBoth:
		return nil
	default:
		return fmt.Errorf("%w: unknown terminal method %q", ErrInvalidConfig, t)
	}
}

// MultipleType identifies a relative valuation multiple.
type MultipleType string

const (
	MultiplePE       MultipleType = "pe"
	MultiplePB       MultipleType = "pb"
	MultipleEVEBITDA MultipleType = "ev_ebitda"
	MultipleEVEBIT   MultipleType = "ev_ebit"
	MultipleEVSales  MultipleType = "ev_sales"
)

// Validate checks whether m is a supported valuation multiple.
func (m MultipleType) Validate() error {
	switch m {
	case MultiplePE, MultiplePB, MultipleEVEBITDA, MultipleEVEBIT, MultipleEVSales:
		return nil
	default:
		return fmt.Errorf("%w: unknown multiple %q", ErrInvalidConfig, m)
	}
}

// PeerStatistic identifies the summary statistic applied to peer multiples.
type PeerStatistic string

const (
	PeerStatMedian      PeerStatistic = "median"
	PeerStatMean        PeerStatistic = "mean"
	PeerStatTrimmedMean PeerStatistic = "trimmed_mean"
)

// Validate checks whether s is a supported peer summary statistic.
func (s PeerStatistic) Validate() error {
	switch s {
	case PeerStatMedian, PeerStatMean, PeerStatTrimmedMean:
		return nil
	default:
		return fmt.Errorf("%w: unknown peer statistic %q", ErrInvalidConfig, s)
	}
}

// DistType identifies a Monte Carlo assumption distribution.
type DistType string

const (
	DistNormal     DistType = "normal"
	DistTriangular DistType = "triangular"
	DistLognormal  DistType = "lognormal"
	DistBeta       DistType = "beta"
	DistUniform    DistType = "uniform"
)

// Validate checks whether d is a supported distribution type.
func (d DistType) Validate() error {
	switch d {
	case DistNormal, DistTriangular, DistLognormal, DistBeta, DistUniform:
		return nil
	default:
		return fmt.Errorf("%w: unknown distribution %q", ErrInvalidConfig, d)
	}
}

// DriverSpec represents a DCF operating driver in one of three forms:
//   - Constant scalar (Constant != nil)
//   - Annual schedule (len(Values) > 0)
//   - Start-to-end ramp (Start != nil && End != nil, with Path)
type DriverSpec struct {
	Constant *float64  `json:"constant,omitempty" yaml:"constant,omitempty"`
	Values   []float64 `json:"values,omitempty" yaml:"values,omitempty"`
	Start    *float64  `json:"start,omitempty" yaml:"start,omitempty"`
	End      *float64  `json:"end,omitempty" yaml:"end,omitempty"`
	Path     RampPath  `json:"path,omitempty" yaml:"path,omitempty"`
}

// Clone returns a deep copy of d so defaults never share mutable slices or pointers.
func (d DriverSpec) Clone() DriverSpec {
	out := DriverSpec{Path: d.Path}
	if d.Constant != nil {
		v := *d.Constant
		out.Constant = &v
	}
	if d.Values != nil {
		out.Values = append([]float64(nil), d.Values...)
	}
	if d.Start != nil {
		v := *d.Start
		out.Start = &v
	}
	if d.End != nil {
		v := *d.End
		out.End = &v
	}
	return out
}

// UnmarshalJSON accepts a scalar number, an array of numbers, or a ramp object.
func (d *DriverSpec) UnmarshalJSON(data []byte) error {
	var scalar float64
	if err := json.Unmarshal(data, &scalar); err == nil {
		*d = DriverSpec{Constant: &scalar}
		return nil
	}
	var series []float64
	if err := json.Unmarshal(data, &series); err == nil {
		*d = DriverSpec{Values: series}
		return nil
	}
	type rawDriver DriverSpec
	var obj rawDriver
	if err := json.Unmarshal(data, &obj); err != nil {
		return fmt.Errorf("%w: driver must be scalar, array, or ramp object", ErrInvalidConfig)
	}
	*d = DriverSpec(obj)
	return nil
}

// MarshalJSON encodes scalar/series drivers compactly and ramp drivers as objects.
func (d DriverSpec) MarshalJSON() ([]byte, error) {
	if d.Constant != nil && len(d.Values) == 0 && d.Start == nil && d.End == nil {
		return json.Marshal(*d.Constant)
	}
	if len(d.Values) > 0 && d.Constant == nil && d.Start == nil && d.End == nil {
		return json.Marshal(d.Values)
	}
	type rawDriver DriverSpec
	return json.Marshal(rawDriver(d))
}

// UnmarshalYAML accepts a scalar number, a sequence of numbers, or a strict ramp mapping.
func (d *DriverSpec) UnmarshalYAML(value *yaml.Node) error {
	switch value.Kind {
	case yaml.ScalarNode:
		var scalar float64
		if err := value.Decode(&scalar); err != nil {
			return fmt.Errorf("%w: driver scalar must be a number", ErrInvalidConfig)
		}
		*d = DriverSpec{Constant: &scalar}
		return nil
	case yaml.SequenceNode:
		var series []float64
		if err := value.Decode(&series); err != nil {
			return fmt.Errorf("%w: driver sequence must be numbers", ErrInvalidConfig)
		}
		*d = DriverSpec{Values: series}
		return nil
	case yaml.MappingNode:
		type rawDriver DriverSpec
		var obj rawDriver
		rawBytes, err := yaml.Marshal(value)
		if err != nil {
			return err
		}
		dec := yaml.NewDecoder(yamlBytesReader(rawBytes))
		dec.KnownFields(true)
		if err := dec.Decode(&obj); err != nil {
			return err
		}
		*d = DriverSpec(obj)
		return nil
	default:
		return fmt.Errorf("%w: driver must be scalar, sequence, or ramp mapping", ErrInvalidConfig)
	}
}

// MarshalYAML encodes scalar/series drivers compactly and ramp drivers as mappings.
func (d DriverSpec) MarshalYAML() (any, error) {
	if d.Constant != nil && len(d.Values) == 0 && d.Start == nil && d.End == nil {
		return *d.Constant, nil
	}
	if len(d.Values) > 0 && d.Constant == nil && d.Start == nil && d.End == nil {
		return d.Values, nil
	}
	type rawDriver DriverSpec
	return rawDriver(d), nil
}

// ValuationConfig holds the complete schema for a valuation analysis run.
type ValuationConfig struct {
	Run           RunConfig                  `json:"run" yaml:"run"`
	Company       CompanyConfig              `json:"company" yaml:"company"`
	CostOfCapital CostOfCapitalConfig        `json:"cost_of_capital" yaml:"cost_of_capital"`
	DCF           DCFConfig                  `json:"dcf" yaml:"dcf"`
	Relative      *RelativeConfig            `json:"relative,omitempty" yaml:"relative,omitempty"`
	Sensitivity   *SensitivityConfig         `json:"sensitivity,omitempty" yaml:"sensitivity,omitempty"`
	MonteCarlo    *MonteCarloValuationConfig `json:"monte_carlo,omitempty" yaml:"monte_carlo,omitempty"`
	Output        OutputConfig               `json:"output" yaml:"output"`
}

// CompanyConfig identifies the target issuer and its fundamental data source.
type CompanyConfig struct {
	Ticker       string `json:"ticker" yaml:"ticker"`
	Fundamentals string `json:"fundamentals" yaml:"fundamentals"`
	Prices       string `json:"prices,omitempty" yaml:"prices,omitempty"`
}

// CostOfCapitalConfig defines WACC / CAPM inputs (annual decimal fractions).
type CostOfCapitalConfig struct {
	RiskFree           float64                `json:"risk_free" yaml:"risk_free"`
	EquityRiskPremium  float64                `json:"equity_risk_premium" yaml:"equity_risk_premium"`
	CountryRiskPremium float64                `json:"country_risk_premium,omitempty" yaml:"country_risk_premium,omitempty"`
	SizePremium        float64                `json:"size_premium,omitempty" yaml:"size_premium,omitempty"`
	Beta               BetaConfig             `json:"beta" yaml:"beta"`
	PreTaxCostOfDebt   float64                `json:"pre_tax_cost_of_debt" yaml:"pre_tax_cost_of_debt"`
	TaxRate            float64                `json:"tax_rate" yaml:"tax_rate"`
	CapitalStructure   CapitalStructureConfig `json:"capital_structure" yaml:"capital_structure"`
}

// BetaConfig specifies how equity beta is estimated or supplied.
type BetaConfig struct {
	Source          BetaSource `json:"source" yaml:"source"`
	ReleverToTarget bool       `json:"relever_to_target,omitempty" yaml:"relever_to_target,omitempty"`
	Value           *float64   `json:"value,omitempty" yaml:"value,omitempty"`
}

// CapitalStructureConfig specifies debt/capital weighting.
type CapitalStructureConfig struct {
	Mode          CapitalStructureMode `json:"mode" yaml:"mode"`
	DebtToCapital float64              `json:"debt_to_capital" yaml:"debt_to_capital"`
	MarketDebt    float64              `json:"market_debt,omitempty" yaml:"market_debt,omitempty"`
	MarketEquity  float64              `json:"market_equity,omitempty" yaml:"market_equity,omitempty"`
}

// DCFConfig defines explicit forecast, fade, and terminal value settings.
// Forecast driver vectors cover ForecastYears. The DCF calculator transitions
// revenue growth to terminal growth during FadeYears and holds other terminal
// operating ratios at their last explicit-year values.
type DCFConfig struct {
	ForecastYears     int            `json:"forecast_years" yaml:"forecast_years"`
	FadeYears         int            `json:"fade_years,omitempty" yaml:"fade_years,omitempty"`
	MidYearConvention bool           `json:"mid_year_convention,omitempty" yaml:"mid_year_convention,omitempty"`
	Drivers           DriversConfig  `json:"drivers" yaml:"drivers"`
	Terminal          TerminalConfig `json:"terminal" yaml:"terminal"`
}

// DriversConfig defines annual operating assumptions. RevenueGrowth is a
// decimal rate; margins and sales ratios are decimal fractions.
type DriversConfig struct {
	RevenueGrowth DriverSpec `json:"revenue_growth" yaml:"revenue_growth"`
	EBITMargin    DriverSpec `json:"ebit_margin" yaml:"ebit_margin"`
	CapexToSales  DriverSpec `json:"capex_to_sales" yaml:"capex_to_sales"`
	NWCToSales    DriverSpec `json:"nwc_to_sales" yaml:"nwc_to_sales"`
	DAToSales     DriverSpec `json:"da_to_sales,omitempty" yaml:"da_to_sales,omitempty"`
}

// TerminalConfig defines terminal value calculation parameters.
type TerminalConfig struct {
	Method       TerminalMethod `json:"method" yaml:"method"`
	Growth       float64        `json:"growth,omitempty" yaml:"growth,omitempty"`
	ExitMultiple float64        `json:"exit_multiple,omitempty" yaml:"exit_multiple,omitempty"`
}

// RelativeConfig defines peer-group multiple valuation settings.
type RelativeConfig struct {
	Peers            string         `json:"peers" yaml:"peers"`
	Multiples        []MultipleType `json:"multiples" yaml:"multiples"`
	Statistic        PeerStatistic  `json:"statistic,omitempty" yaml:"statistic,omitempty"`
	Winsorize        *float64       `json:"winsorize,omitempty" yaml:"winsorize,omitempty"`
	RegressionDriver string         `json:"regression_driver,omitempty" yaml:"regression_driver,omitempty"`
}

// SensitivityConfig defines two-way grids and one-way tornado analysis.
type SensitivityConfig struct {
	Grids   []SensitivityGrid `json:"grids,omitempty" yaml:"grids,omitempty"`
	Tornado *TornadoConfig    `json:"tornado,omitempty" yaml:"tornado,omitempty"`
}

// SensitivityGrid defines a single two-way sensitivity table.
type SensitivityGrid struct {
	X     string  `json:"x" yaml:"x"`
	Y     string  `json:"y" yaml:"y"`
	XStep float64 `json:"x_step" yaml:"x_step"`
	YStep float64 `json:"y_step" yaml:"y_step"`
	Steps int     `json:"steps" yaml:"steps"`
}

// TornadoConfig defines one-way assumption flexing (Flex as decimal fraction, e.g. 0.10 = ±10%).
type TornadoConfig struct {
	Assumptions []string `json:"assumptions" yaml:"assumptions"`
	Flex        float64  `json:"flex" yaml:"flex"`
}

// MonteCarloValuationConfig defines probabilistic valuation sampling.
type MonteCarloValuationConfig struct {
	Simulations      int                         `json:"simulations" yaml:"simulations"`
	Distributions    map[string]DistributionSpec `json:"distributions" yaml:"distributions"`
	Correlations     []CorrelationPair           `json:"correlations,omitempty" yaml:"correlations,omitempty"`
	MaxRejectionRate float64                     `json:"max_rejection_rate,omitempty" yaml:"max_rejection_rate,omitempty"`
}

// DistributionSpec parameterizes a single assumption distribution.
type DistributionSpec struct {
	Dist  DistType `json:"dist" yaml:"dist"`
	Mean  *float64 `json:"mean,omitempty" yaml:"mean,omitempty"`
	SD    *float64 `json:"sd,omitempty" yaml:"sd,omitempty"`
	Min   *float64 `json:"min,omitempty" yaml:"min,omitempty"`
	Mode  *float64 `json:"mode,omitempty" yaml:"mode,omitempty"`
	Max   *float64 `json:"max,omitempty" yaml:"max,omitempty"`
	Alpha *float64 `json:"alpha,omitempty" yaml:"alpha,omitempty"`
	Beta  *float64 `json:"beta,omitempty" yaml:"beta,omitempty"`
}

// CorrelationPair specifies a pairwise correlation rho in [-1, 1] between two assumptions.
type CorrelationPair struct {
	A   string  `json:"a" yaml:"a"`
	B   string  `json:"b" yaml:"b"`
	Rho float64 `json:"rho" yaml:"rho"`
}
