// Copyright 2026 doguhanniltextra
// SPDX-License-Identifier: Apache-2.0

package config

import (
	"fmt"
	"math"
	"net"
	"net/url"
	"strings"
)

// WeightSumTolerance is the allowed deviation of portfolio position weights from 1.0.
const WeightSumTolerance = 1e-6

// ValidateValuation validates a ValuationConfig without file line context.
func ValidateValuation(cfg ValuationConfig) error {
	return validateValuationWithLocs("", cfg, nil)
}

// ValidateRisk validates a RiskRunConfig without file line context.
func ValidateRisk(cfg RiskRunConfig) error {
	return validateRiskWithLocs("", cfg, nil)
}

// ValidateServer validates a ServerFileConfig without file line context.
func ValidateServer(cfg ServerFileConfig) error {
	return validateServerWithLocs("", cfg, nil)
}

type validator struct {
	file string
	locs map[string]yamlPos
	errs ValidationErrors
}

func (v *validator) add(path, msg, hint string) {
	pos := v.locs[path]
	v.errs = append(v.errs, ValidationError{
		File:    v.file,
		Path:    path,
		Line:    pos.Line,
		Column:  pos.Column,
		Message: msg,
		Hint:    hint,
	})
}

func (v *validator) result() error {
	if len(v.errs) == 0 {
		return nil
	}
	if len(v.errs) == 1 {
		return v.errs[0]
	}
	return v.errs
}

func (v *validator) checkRun(run RunConfig, requireValuationDate bool) {
	if run.Workers < 0 {
		v.add("run.workers", "workers must be >= 0", "set workers to 0 for automatic CPU detection or a positive integer")
	}
	if run.ValuationDate != "" {
		if err := run.ValuationDate.Validate(); err != nil {
			v.add("run.valuation_date", err.Error(), "use YYYY-MM-DD format")
		}
	} else if requireValuationDate {
		v.add("run.valuation_date", "valuation_date is required", "set run.valuation_date in YYYY-MM-DD format")
	}
	if run.Currency != "" {
		if err := run.Currency.Validate(); err != nil {
			v.add("run.currency", err.Error(), "use a 3-letter uppercase ISO 4217 code such as USD or TRY")
		}
	}
}

func (v *validator) checkOutput(out OutputConfig) {
	for i, f := range out.Formats {
		if err := f.Validate(); err != nil {
			v.add(fmt.Sprintf("output.formats[%d]", i), err.Error(), "use one of table, json, csv, md, html")
		}
	}
}

func (v *validator) checkFinite(path string, val float64) bool {
	if math.IsNaN(val) || math.IsInf(val, 0) {
		v.add(path, "value must be finite", "replace NaN or Inf with a finite number")
		return false
	}
	return true
}

func validateValuationWithLocs(file string, cfg ValuationConfig, locs map[string]yamlPos) error {
	v := validator{file: file, locs: locs}
	v.checkRun(cfg.Run, true)
	v.checkOutput(cfg.Output)

	if strings.TrimSpace(cfg.Company.Ticker) == "" {
		v.add("company.ticker", "ticker is required", "provide a non-empty company ticker")
	}
	if strings.TrimSpace(cfg.Company.Fundamentals) == "" {
		v.add("company.fundamentals", "fundamentals path is required", "provide a path to synthetic/company fundamentals JSON")
	}

	coc := cfg.CostOfCapital
	v.checkFinite("cost_of_capital.risk_free", coc.RiskFree)
	v.checkFinite("cost_of_capital.equity_risk_premium", coc.EquityRiskPremium)
	v.checkFinite("cost_of_capital.country_risk_premium", coc.CountryRiskPremium)
	v.checkFinite("cost_of_capital.size_premium", coc.SizePremium)
	v.checkFinite("cost_of_capital.pre_tax_cost_of_debt", coc.PreTaxCostOfDebt)
	for _, field := range []struct {
		path  string
		value float64
	}{{"cost_of_capital.equity_risk_premium", coc.EquityRiskPremium}, {"cost_of_capital.country_risk_premium", coc.CountryRiskPremium}, {"cost_of_capital.size_premium", coc.SizePremium}, {"cost_of_capital.pre_tax_cost_of_debt", coc.PreTaxCostOfDebt}} {
		if field.value < 0 {
			v.add(field.path, "value must be non-negative", "express premiums and debt cost as non-negative annual decimal fractions")
		}
	}
	if v.checkFinite("cost_of_capital.tax_rate", coc.TaxRate) && (coc.TaxRate < 0 || coc.TaxRate > 1) {
		v.add("cost_of_capital.tax_rate", "tax_rate must be in [0, 1]", "express tax_rate as a decimal fraction")
	}
	if err := coc.Beta.Source.Validate(); err != nil {
		v.add("cost_of_capital.beta.source", err.Error(), "use peers, ols, custom, or blume")
	}
	if coc.Beta.Value != nil {
		if v.checkFinite("cost_of_capital.beta.value", *coc.Beta.Value) && *coc.Beta.Value < 0 {
			v.add("cost_of_capital.beta.value", "beta.value must be non-negative", "provide a non-negative beta")
		}
	} else if coc.Beta.Source == BetaSourceCustom || coc.Beta.Source == BetaSourceBlume {
		v.add("cost_of_capital.beta.value", "beta.value is required for this beta source", "provide a finite non-negative beta.value")
	}
	if err := coc.CapitalStructure.Mode.Validate(); err != nil {
		v.add("cost_of_capital.capital_structure.mode", err.Error(), "use target, market, or book")
	}
	dc := coc.CapitalStructure.DebtToCapital
	if v.checkFinite("cost_of_capital.capital_structure.debt_to_capital", dc) && (dc < 0 || dc > 1) {
		v.add("cost_of_capital.capital_structure.debt_to_capital", "debt_to_capital must be in [0, 1]", "express debt_to_capital as a decimal weight")
	}
	if v.checkFinite("cost_of_capital.capital_structure.market_debt", coc.CapitalStructure.MarketDebt) && coc.CapitalStructure.MarketDebt < 0 {
		v.add("cost_of_capital.capital_structure.market_debt", "market_debt must be non-negative", "provide a non-negative market value")
	}
	if v.checkFinite("cost_of_capital.capital_structure.market_equity", coc.CapitalStructure.MarketEquity) && coc.CapitalStructure.MarketEquity < 0 {
		v.add("cost_of_capital.capital_structure.market_equity", "market_equity must be non-negative", "provide a non-negative market value")
	}
	marketTotal := coc.CapitalStructure.MarketDebt + coc.CapitalStructure.MarketEquity
	if coc.CapitalStructure.Mode == CapitalStructureMarket && (marketTotal <= 0 || math.IsInf(marketTotal, 0)) {
		v.add("cost_of_capital.capital_structure", "market debt and equity must have a finite positive total", "provide current market values in market_debt and market_equity")
	}

	dcf := cfg.DCF
	if dcf.ForecastYears < 1 {
		v.add("dcf.forecast_years", "forecast_years must be >= 1", "set a positive integer forecast horizon")
	}
	if dcf.FadeYears < 0 {
		v.add("dcf.fade_years", "fade_years must be >= 0", "use 0 or a positive integer")
	}
	v.checkDriver("dcf.drivers.revenue_growth", dcf.Drivers.RevenueGrowth, dcf.ForecastYears, true)
	v.checkDriver("dcf.drivers.ebit_margin", dcf.Drivers.EBITMargin, dcf.ForecastYears, true)
	v.checkDriver("dcf.drivers.capex_to_sales", dcf.Drivers.CapexToSales, dcf.ForecastYears, true)
	v.checkDriver("dcf.drivers.nwc_to_sales", dcf.Drivers.NWCToSales, dcf.ForecastYears, true)
	if hasDriver(dcf.Drivers.DAToSales) {
		v.checkDriver("dcf.drivers.da_to_sales", dcf.Drivers.DAToSales, dcf.ForecastYears, false)
	}

	if err := dcf.Terminal.Method.Validate(); err != nil {
		v.add("dcf.terminal.method", err.Error(), "use gordon, exit_multiple, or both")
	}
	if dcf.Terminal.Method == TerminalGordon || dcf.Terminal.Method == TerminalBoth {
		if v.checkFinite("dcf.terminal.growth", dcf.Terminal.Growth) && coc.Beta.Value != nil && (coc.Beta.Source == BetaSourceCustom || coc.Beta.Source == BetaSourceBlume) {
			beta := *coc.Beta.Value
			if coc.Beta.Source == BetaSourceBlume {
				beta = 0.67*beta + 0.33
			}
			ke := coc.RiskFree + beta*coc.EquityRiskPremium + coc.CountryRiskPremium + coc.SizePremium
			kdAfterTax := coc.PreTaxCostOfDebt * (1.0 - coc.TaxRate)
			debtWeight := dc
			if coc.CapitalStructure.Mode == CapitalStructureMarket && marketTotal > 0 && !math.IsInf(marketTotal, 0) {
				debtWeight = coc.CapitalStructure.MarketDebt / marketTotal
			}
			wacc := (1.0-debtWeight)*ke + debtWeight*kdAfterTax
			if wacc <= dcf.Terminal.Growth {
				v.add("dcf.terminal.growth", fmt.Sprintf("terminal.growth (%g) must be strictly below WACC (%g)", dcf.Terminal.Growth, wacc), "lower dcf.terminal.growth below WACC")
			}
		}
	}
	if dcf.Terminal.Method == TerminalExitMultiple || dcf.Terminal.Method == TerminalBoth {
		if v.checkFinite("dcf.terminal.exit_multiple", dcf.Terminal.ExitMultiple) && dcf.Terminal.ExitMultiple <= 0 {
			v.add("dcf.terminal.exit_multiple", "exit_multiple must be > 0", "provide a positive exit multiple")
		}
	}

	if cfg.Relative != nil {
		if strings.TrimSpace(cfg.Relative.Peers) == "" {
			v.add("relative.peers", "peers path is required when relative valuation is configured", "provide a CSV/JSON peer file path")
		}
		if len(cfg.Relative.Multiples) == 0 {
			v.add("relative.multiples", "at least one multiple is required", "specify multiples such as [pe, ev_ebitda]")
		}
		for i, m := range cfg.Relative.Multiples {
			if err := m.Validate(); err != nil {
				v.add(fmt.Sprintf("relative.multiples[%d]", i), err.Error(), "use pe, pb, ev_ebitda, ev_ebit, or ev_sales")
			}
		}
		if cfg.Relative.Statistic != "" {
			if err := cfg.Relative.Statistic.Validate(); err != nil {
				v.add("relative.statistic", err.Error(), "use median, mean, or trimmed_mean")
			}
		}
		if cfg.Relative.Winsorize != nil && v.checkFinite("relative.winsorize", *cfg.Relative.Winsorize) && (*cfg.Relative.Winsorize < 0 || *cfg.Relative.Winsorize >= .5) {
			v.add("relative.winsorize", "winsorize must be in [0, 0.5)", "set an outlier-tail proportion or omit the field")
		}
		if cfg.Relative.RegressionDriver != "" && cfg.Relative.RegressionDriver != "growth" && cfg.Relative.RegressionDriver != "margin" {
			v.add("relative.regression_driver", "regression_driver must be growth or margin", "select one peer characteristic for optional OLS estimation")
		}
	}

	if cfg.Sensitivity != nil {
		for i, g := range cfg.Sensitivity.Grids {
			p := fmt.Sprintf("sensitivity.grids[%d]", i)
			if strings.TrimSpace(g.X) == "" || strings.TrimSpace(g.Y) == "" {
				v.add(p, "grid x and y assumption names are required", "specify both x and y axes")
			}
			if g.X != "" && g.X == g.Y {
				v.add(p, "grid x and y assumptions must be distinct", "choose two different assumptions")
			}
			if g.Steps < 1 {
				v.add(p+".steps", "steps must be >= 1", "use a positive step count")
			}
			if v.checkFinite(p+".x_step", g.XStep) && g.XStep <= 0 {
				v.add(p+".x_step", "x_step must be > 0", "provide a positive step size")
			}
			if v.checkFinite(p+".y_step", g.YStep) && g.YStep <= 0 {
				v.add(p+".y_step", "y_step must be > 0", "provide a positive step size")
			}
		}
		if cfg.Sensitivity.Tornado != nil {
			if len(cfg.Sensitivity.Tornado.Assumptions) == 0 {
				v.add("sensitivity.tornado.assumptions", "at least one tornado assumption is required", "list assumption names to flex")
			}
			if v.checkFinite("sensitivity.tornado.flex", cfg.Sensitivity.Tornado.Flex) && (cfg.Sensitivity.Tornado.Flex <= 0 || cfg.Sensitivity.Tornado.Flex >= 1) {
				v.add("sensitivity.tornado.flex", "flex must be in (0, 1)", "provide a positive decimal flex below 1 such as 0.10")
			}
			seen := make(map[string]bool, len(cfg.Sensitivity.Tornado.Assumptions))
			for i, name := range cfg.Sensitivity.Tornado.Assumptions {
				if strings.TrimSpace(name) == "" || seen[name] {
					v.add(fmt.Sprintf("sensitivity.tornado.assumptions[%d]", i), "assumption names must be non-empty and unique", "remove blank or duplicate assumptions")
				}
				seen[name] = true
			}
		}
	}

	if cfg.MonteCarlo != nil {
		if cfg.MonteCarlo.Simulations < 1 {
			v.add("monte_carlo.simulations", "simulations must be >= 1", "provide a positive simulation count")
		}
		if v.checkFinite("monte_carlo.max_rejection_rate", cfg.MonteCarlo.MaxRejectionRate) && (cfg.MonteCarlo.MaxRejectionRate < 0 || cfg.MonteCarlo.MaxRejectionRate >= 1) {
			v.add("monte_carlo.max_rejection_rate", "max_rejection_rate must be in [0, 1)", "set a tolerated rejected-draw fraction or omit for the default")
		}
		for name, spec := range cfg.MonteCarlo.Distributions {
			v.checkDistSpec("monte_carlo.distributions."+name, spec)
		}
		for i, corr := range cfg.MonteCarlo.Correlations {
			p := fmt.Sprintf("monte_carlo.correlations[%d]", i)
			if strings.TrimSpace(corr.A) == "" || strings.TrimSpace(corr.B) == "" {
				v.add(p, "correlation endpoints a and b are required", "specify both assumption names")
			}
			if v.checkFinite(p+".rho", corr.Rho) && (corr.Rho < -1 || corr.Rho > 1) {
				v.add(p+".rho", "rho must be in [-1, 1]", "set correlation coefficient between -1 and 1")
			}
		}
	}

	return v.result()
}

func hasDriver(d DriverSpec) bool {
	return d.Constant != nil || len(d.Values) > 0 || d.Start != nil || d.End != nil
}

func (v *validator) checkDriver(path string, d DriverSpec, forecastYears int, required bool) {
	if !hasDriver(d) {
		if required {
			v.add(path, "driver is required", "provide a scalar, annual array, or {start, end, path} ramp")
		}
		return
	}
	if d.Constant != nil {
		v.checkFinite(path, *d.Constant)
		return
	}
	if len(d.Values) > 0 {
		if forecastYears > 0 && len(d.Values) != forecastYears {
			v.add(path, fmt.Sprintf("annual driver length (%d) must match forecast_years (%d)", len(d.Values), forecastYears), "provide one value per forecast year")
		}
		for i, val := range d.Values {
			v.checkFinite(fmt.Sprintf("%s[%d]", path, i), val)
		}
		return
	}
	if d.Start == nil || d.End == nil {
		v.add(path, "ramp driver requires both start and end", "provide start, end, and path")
		return
	}
	v.checkFinite(path+".start", *d.Start)
	v.checkFinite(path+".end", *d.End)
	if err := d.Path.Validate(); err != nil {
		v.add(path+".path", err.Error(), "use linear, step, or constant")
	}
}

func (v *validator) checkDistSpec(path string, spec DistributionSpec) {
	if err := spec.Dist.Validate(); err != nil {
		v.add(path+".dist", err.Error(), "use normal, triangular, lognormal, beta, or uniform")
		return
	}
	switch spec.Dist {
	case DistNormal:
		if spec.Mean == nil || spec.SD == nil {
			v.add(path, "normal distribution requires mean and sd", "set mean and positive sd")
			return
		}
		v.checkFinite(path+".mean", *spec.Mean)
		if v.checkFinite(path+".sd", *spec.SD) && *spec.SD <= 0 {
			v.add(path+".sd", "sd must be > 0", "provide a positive standard deviation")
		}
		if spec.Min != nil && spec.Max != nil && v.checkFinite(path+".min", *spec.Min) && v.checkFinite(path+".max", *spec.Max) && *spec.Min >= *spec.Max {
			v.add(path, "truncated normal requires min < max", "set an ordered truncation interval")
		}
	case DistTriangular:
		if spec.Min == nil || spec.Mode == nil || spec.Max == nil {
			v.add(path, "triangular distribution requires min, mode, and max", "set min <= mode <= max with min < max")
			return
		}
		ok := v.checkFinite(path+".min", *spec.Min) &&
			v.checkFinite(path+".mode", *spec.Mode) &&
			v.checkFinite(path+".max", *spec.Max)
		if ok && (*spec.Min > *spec.Mode || *spec.Mode > *spec.Max || *spec.Min >= *spec.Max) {
			v.add(path, "triangular distribution requires min <= mode <= max and min < max", "adjust min, mode, and max")
		}
	case DistUniform:
		if spec.Min == nil || spec.Max == nil {
			v.add(path, "uniform distribution requires min and max", "set min < max")
			return
		}
		if v.checkFinite(path+".min", *spec.Min) && v.checkFinite(path+".max", *spec.Max) && *spec.Min >= *spec.Max {
			v.add(path, "uniform distribution requires min < max", "set min strictly less than max")
		}
	case DistLognormal:
		if spec.Mean == nil || spec.SD == nil {
			v.add(path, "lognormal distribution requires mean and sd", "set positive arithmetic mean and standard deviation")
			return
		}
		if v.checkFinite(path+".mean", *spec.Mean) && *spec.Mean <= 0 {
			v.add(path+".mean", "mean must be > 0", "use a positive arithmetic mean")
		}
		if v.checkFinite(path+".sd", *spec.SD) && *spec.SD <= 0 {
			v.add(path+".sd", "sd must be > 0", "use a positive standard deviation")
		}
	case DistBeta:
		if spec.Alpha == nil || spec.Beta == nil {
			v.add(path, "beta distribution requires alpha and beta", "set positive shape parameters")
			return
		}
		if v.checkFinite(path+".alpha", *spec.Alpha) && *spec.Alpha <= 0 {
			v.add(path+".alpha", "alpha must be > 0", "set a positive shape parameter")
		}
		if v.checkFinite(path+".beta", *spec.Beta) && *spec.Beta <= 0 {
			v.add(path+".beta", "beta must be > 0", "set a positive shape parameter")
		}
		if spec.Min != nil && spec.Max != nil && v.checkFinite(path+".min", *spec.Min) && v.checkFinite(path+".max", *spec.Max) && *spec.Min >= *spec.Max {
			v.add(path, "beta support requires min < max", "set ordered support bounds")
		}
	}
}

func validateRiskWithLocs(file string, cfg RiskRunConfig, locs map[string]yamlPos) error {
	v := validator{file: file, locs: locs}
	v.checkRun(cfg.Run, false)
	v.checkOutput(cfg.Output)

	if err := cfg.Portfolio.BaseCurrency.Validate(); err != nil {
		v.add("portfolio.base_currency", err.Error(), "use a 3-letter uppercase ISO 4217 code")
	}
	if len(cfg.Portfolio.Positions) == 0 {
		v.add("portfolio.positions", "at least one portfolio position is required", "add one or more positions")
	}
	weightSum := 0.0
	allWeightsFinite := true
	for i, pos := range cfg.Portfolio.Positions {
		p := fmt.Sprintf("portfolio.positions[%d]", i)
		if strings.TrimSpace(pos.Ticker) == "" {
			v.add(p+".ticker", "ticker is required", "provide a non-empty ticker")
		}
		if v.checkFinite(p+".weight", pos.Weight) {
			weightSum += pos.Weight
		} else {
			allWeightsFinite = false
		}
		if pos.Quantity != nil {
			v.checkFinite(p+".quantity", *pos.Quantity)
		}
	}
	if len(cfg.Portfolio.Positions) > 0 && allWeightsFinite && math.Abs(weightSum-1.0) > WeightSumTolerance {
		v.add("portfolio.positions", fmt.Sprintf("position weights sum to %.6f, expected 1.0 ± %g", weightSum, WeightSumTolerance), "adjust portfolio position weights so they sum to 1.0")
	}

	r := cfg.Risk
	startOK := r.Window.Start.Validate() == nil
	endOK := r.Window.End.Validate() == nil
	if !startOK {
		v.add("risk.window.start", "valid start date (YYYY-MM-DD) is required", "set risk.window.start in YYYY-MM-DD format")
	}
	if !endOK {
		v.add("risk.window.end", "valid end date (YYYY-MM-DD) is required", "set risk.window.end in YYYY-MM-DD format")
	}
	if startOK && endOK && string(r.Window.Start) >= string(r.Window.End) {
		v.add("risk.window", "window.start must be strictly before window.end", "ensure start date precedes end date")
	}

	if len(r.ConfidenceLevels) == 0 {
		v.add("risk.confidence_levels", "at least one confidence level is required", "for example [0.95, 0.99]")
	}
	for i, cl := range r.ConfidenceLevels {
		p := fmt.Sprintf("risk.confidence_levels[%d]", i)
		if v.checkFinite(p, cl) && (cl <= 0 || cl >= 1) {
			v.add(p, "confidence level must be strictly in (0, 1)", "use decimal values such as 0.95 or 0.99")
		}
	}

	if r.HorizonDays < 1 {
		v.add("risk.horizon_days", "horizon_days must be >= 1", "set a positive integer horizon in days")
	}
	if err := r.Volatility.Method.Validate(); err != nil {
		v.add("risk.volatility.method", err.Error(), "use historical, ewma, parkinson, or garman_klass")
	}
	if r.Volatility.Method == VolatilityEWMA {
		if v.checkFinite("risk.volatility.lambda", r.Volatility.Lambda) && (r.Volatility.Lambda <= 0 || r.Volatility.Lambda >= 1) {
			v.add("risk.volatility.lambda", "EWMA lambda must be in (0, 1)", "standard RiskMetrics default is 0.94")
		}
	}
	if r.Volatility.TradingDays < 1 {
		v.add("risk.volatility.trading_days", "trading_days must be >= 1", "typical value is 252")
	}

	if err := r.Covariance.Estimator.Validate(); err != nil {
		v.add("risk.covariance.estimator", err.Error(), "use sample or ledoit_wolf")
	}
	if r.Covariance.Shrinkage != nil {
		s := *r.Covariance.Shrinkage
		if v.checkFinite("risk.covariance.shrinkage", s) && (s < 0 || s > 1) {
			v.add("risk.covariance.shrinkage", "shrinkage must be in [0, 1]", "provide a value between 0 and 1")
		}
	}

	if len(r.VarMethods) == 0 {
		v.add("risk.var_methods", "at least one VaR method is required", "use historical, parametric, cornish_fisher, or monte_carlo")
	}
	for i, m := range r.VarMethods {
		if err := m.Validate(); err != nil {
			v.add(fmt.Sprintf("risk.var_methods[%d]", i), err.Error(), "use historical, parametric, cornish_fisher, or monte_carlo")
		}
	}

	if r.MonteCarlo != nil {
		if r.MonteCarlo.Simulations < 1 {
			v.add("risk.monte_carlo.simulations", "simulations must be >= 1", "provide a positive simulation count")
		}
		if err := r.MonteCarlo.Innovations.Validate(); err != nil {
			v.add("risk.monte_carlo.innovations", err.Error(), "use normal or student_t")
		}
		if r.MonteCarlo.Innovations == InnovationStudentT {
			if v.checkFinite("risk.monte_carlo.dof", r.MonteCarlo.DoF) && r.MonteCarlo.DoF <= 0 {
				v.add("risk.monte_carlo.dof", "dof must be > 0 for student_t innovations", "provide a positive degrees-of-freedom value")
			}
		}
	}

	v.checkFinite("risk.risk_free", r.RiskFree)

	if r.Backtest != nil && r.Backtest.Enabled && r.Backtest.EstimationWindow < 1 {
		v.add("risk.backtest.estimation_window", "estimation_window must be >= 1 when backtest is enabled", "provide a positive estimation window")
	}

	return v.result()
}

func validateServerWithLocs(file string, cfg ServerFileConfig, locs map[string]yamlPos) error {
	v := validator{file: file, locs: locs}
	srv := cfg.Server

	if _, _, err := net.SplitHostPort(strings.TrimSpace(srv.Addr)); err != nil {
		v.add("server.addr", "invalid host:port listen address", "use host:port such as 127.0.0.1:8080 or :8080")
	}
	if err := srv.Auth.Mode.Validate(); err != nil {
		v.add("server.auth.mode", err.Error(), "use none, api_key, or oidc")
	}

	if srv.Auth.Mode == AuthModeNone && !IsLoopbackAddr(srv.Addr) {
		v.add("server.addr", "auth.mode \"none\" is only allowed on loopback addresses", "bind to 127.0.0.1:8080 for local mode or enable auth.mode: oidc")
	}
	if srv.Auth.Mode == AuthModeAPIKey && len(srv.Auth.APIKeys) == 0 {
		v.add("server.auth.api_keys", "at least one API key is required when auth.mode is api_key", "configure key_hash, org_id, and role entries")
	}

	if srv.Auth.Mode == AuthModeOIDC {
		if srv.Auth.OIDC == nil {
			v.add("server.auth.oidc", "oidc configuration is required when auth.mode is oidc", "configure issuer_url and audience")
		} else {
			u, err := url.ParseRequestURI(strings.TrimSpace(srv.Auth.OIDC.IssuerURL))
			if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil {
				v.add("server.auth.oidc.issuer_url", "valid https issuer_url is required", "provide the HTTPS OIDC provider issuer URL")
			}
			if strings.TrimSpace(srv.Auth.OIDC.Audience) == "" {
				v.add("server.auth.oidc.audience", "audience is required", "provide the expected JWT audience")
			}
		}
	}

	for i, k := range srv.Auth.APIKeys {
		p := fmt.Sprintf("server.auth.api_keys[%d]", i)
		if strings.TrimSpace(k.Name) == "" {
			v.add(p+".name", "api key name is required", "provide a descriptive key identifier")
		}
		if strings.TrimSpace(k.OrgID) == "" {
			v.add(p+".org_id", "org_id is required", "assign a tenant org_id")
		}
		if err := k.Role.Validate(); err != nil {
			v.add(p+".role", err.Error(), "use analyst, pm, auditor, or admin")
		}
		// Never include key_hash contents in error messages or hints.
		if !isValidSHA256Hash(k.KeyHash) {
			v.add(p+".key_hash", "key_hash must be a valid sha256:<64-hex> digest", "store only the SHA-256 hash of the API key")
		}
	}

	if srv.Audit.Enabled && strings.TrimSpace(srv.Audit.Sink) == "" {
		v.add("server.audit.sink", "audit sink is required when audit is enabled", "provide a path or sink target such as ./out/audit.jsonl")
	}

	if srv.Storage.Mode != "" {
		if err := srv.Storage.Mode.Validate(); err != nil {
			v.add("server.storage.mode", err.Error(), "use memory or file")
		}
		if srv.Storage.Mode == StorageModeFile && strings.TrimSpace(srv.Storage.Path) == "" {
			v.add("server.storage.path", "storage path is required when storage.mode is file", "provide a writable directory path such as ./out/store")
		}
	}
	if srv.Storage.MaxRuns < 0 {
		v.add("server.storage.max_runs", "max_runs must be >= 0", "use 0 for default or a positive limit")
	}
	if srv.Storage.MaxDatasets < 0 {
		v.add("server.storage.max_datasets", "max_datasets must be >= 0", "use 0 for default or a positive limit")
	}
	if srv.Storage.RetentionHours < 0 {
		v.add("server.storage.retention_hours", "retention_hours must be >= 0", "use 0 for default or a positive number of hours")
	}

	return v.result()
}

func isValidSHA256Hash(s string) bool {
	const prefix = "sha256:"
	if !strings.HasPrefix(s, prefix) {
		return false
	}
	hexPart := s[len(prefix):]
	if len(hexPart) != 64 {
		return false
	}
	for i := 0; i < len(hexPart); i++ {
		c := hexPart[i]
		isHex := (c >= '0' && c <= '9') || (c >= 'a' && c <= 'f') || (c >= 'A' && c <= 'F')
		if !isHex {
			return false
		}
	}
	return true
}
