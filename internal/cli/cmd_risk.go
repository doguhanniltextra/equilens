// Copyright 2026 doguhanniltextra
// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"context"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/equilens/equilens/internal/config"
	"github.com/equilens/equilens/internal/data/csvprovider"
	"github.com/equilens/equilens/internal/fin"
	"github.com/equilens/equilens/internal/portfolio"
	"github.com/equilens/equilens/internal/report"
	"github.com/equilens/equilens/internal/risk"
)

func runRisk(parentCtx context.Context, args []string, info BuildInfo, streams IO) int {
	sub := "dashboard"
	rest := args
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		switch args[0] {
		case "var", "backtest", "stress", "drawdown", "ratios", "attribution", "rebalance":
			sub = args[0]
			rest = args[1:]
		case "help":
			printRootHelp(streams.Stdout)
			return ExitOK
		default:
			fmt.Fprintf(streams.Stderr, "equilens risk: unknown subcommand %q\n", args[0])
			return ExitUsageError
		}
	}

	fs := flag.NewFlagSet("risk "+sub, flag.ContinueOnError)
	fs.SetOutput(streams.Stderr)
	var g globalFlags
	g.register(fs)

	method := fs.String("method", "all", "Risk method (var/backtest)")
	confStr := fs.String("confidence", "", "Comma-separated confidence levels (e.g. 0.95,0.99)")
	horizon := fs.Int("horizon", 0, "Horizon in days override")
	portValue := fs.Float64("portfolio-value", 100000, "Portfolio value for monetary loss scaling")
	simulations := fs.Int("simulations", 0, "Monte Carlo simulations override")
	innovations := fs.String("innovations", "", "MC innovations: normal or student_t")
	dof := fs.Float64("dof", 0, "Student-t DoF (>2)")
	window := fs.Int("window", 0, "Backtest estimation window")
	topN := fs.Int("top", 5, "Top-N drawdown episodes")
	rf := fs.Float64("rf", 0, "Per-period constant risk-free rate")
	periodsPerYear := fs.Int("periods-per-year", 252, "Annualization factor for ratios")
	scenarioName := fs.String("scenario", "", "Named stress scenario")
	factorStr := fs.String("factor", "", "Comma-separated factor shocks (e.g. equity=-0.20,rates=100bps or market=-10%)")
	betasStr := fs.String("betas", "", "Optional comma-separated factor betas (e.g. AAA:equity=1.2,BBB:equity=0.8)")
	betaSource := fs.String("beta-source", "custom", "Beta source label for factor stress")
	startStr := fs.String("start", "", "Historical stress start date (YYYY-MM-DD)")
	endStr := fs.String("end", "", "Historical stress end date (YYYY-MM-DD)")
	reverse := fs.Bool("reverse", false, "Run reverse stress test")
	targetLoss := fs.Float64("target-loss", 0.15, "Target loss fraction for reverse stress")
	maxShock := fs.Float64("max-shock", 0.50, "Maximum absolute shock scalar for reverse stress")
	costBps := fs.Float64("cost-bps", 10, "Transaction cost in bps for rebalance")
	rebalDatesStr := fs.String("dates", "", "Comma-separated rebalance dates (YYYY-MM-DD)")

	if err := fs.Parse(rest); err != nil {
		return ExitUsageError
	}
	if strings.TrimSpace(g.configPath) == "" {
		fmt.Fprintf(streams.Stderr, "equilens risk %s: --config is required\n", sub)
		return ExitUsageError
	}

	ctx, cancel := withTimeout(parentCtx, g.timeout)
	defer cancel()
	if err := ctx.Err(); err != nil {
		fmt.Fprintf(streams.Stderr, "equilens risk: %v\n", err)
		return errorExitCode(err)
	}

	cfg, err := config.LoadRisk(g.configPath)
	if err != nil {
		fmt.Fprintf(streams.Stderr, "equilens risk: %v\n", err)
		return ExitUsageError
	}
	if g.seedSet {
		cfg.Run.Seed = g.seed
	}
	if g.workersSet {
		cfg.Run.Workers = g.workers
	}
	if *horizon > 0 {
		cfg.Risk.HorizonDays = *horizon
	}
	confs := cfg.Risk.ConfidenceLevels
	if strings.TrimSpace(*confStr) != "" {
		parsed, err := parseFloatCSV(*confStr)
		if err != nil {
			fmt.Fprintf(streams.Stderr, "equilens risk: invalid --confidence: %v\n", err)
			return ExitUsageError
		}
		confs = parsed
	}
	if len(confs) == 0 {
		confs = []float64{0.95, 0.99}
	}

	// Load and convert position price series to simple returns.
	cfgHash, _ := sha256File(g.configPath)
	dataHashes := make(map[string]string, len(cfg.Portfolio.Positions))
	posSpecs := make([]portfolio.PositionSpec, 0, len(cfg.Portfolio.Positions))
	assetReturns := make(map[string]risk.ReturnSeries, len(cfg.Portfolio.Positions))

	for _, pos := range cfg.Portfolio.Positions {
		w := pos.Weight
		posSpecs = append(posSpecs, portfolio.PositionSpec{
			Ticker:   pos.Ticker,
			Weight:   &w,
			Currency: cfg.Portfolio.BaseCurrency,
		})
		pPath := pos.Prices
		if !filepath.IsAbs(pPath) {
			if _, err := os.Stat(pPath); err != nil {
				alt := filepath.Join(filepath.Dir(g.configPath), pPath)
				if _, err2 := os.Stat(alt); err2 == nil {
					pPath = alt
				}
			}
		}
		f, err := os.Open(pPath)
		if err != nil {
			fmt.Fprintf(streams.Stderr, "equilens risk: open prices for %s (%s): %v\n", pos.Ticker, pPath, err)
			return ExitRuntimeError
		}
		var ps fin.PriceSeries
		if strings.EqualFold(filepath.Ext(pPath), ".json") {
			ps, err = csvprovider.ParsePricesJSON(ctx, f)
		} else {
			ps, err = csvprovider.ParsePricesCSV(ctx, f)
		}
		_ = f.Close()
		if err != nil {
			fmt.Fprintf(streams.Stderr, "equilens risk: parse prices for %s: %v\n", pos.Ticker, err)
			return errorExitCode(err)
		}
		rs, err := risk.ComputeReturns(ps, risk.ReturnSimple)
		if err != nil {
			fmt.Fprintf(streams.Stderr, "equilens risk: compute returns for %s: %v\n", pos.Ticker, err)
			return ExitRuntimeError
		}
		assetReturns[pos.Ticker] = rs
		if h, err := sha256File(pPath); err == nil {
			dataHashes[pos.Ticker] = h
		}
	}

	snap, err := portfolio.BuildFromWeights(portfolio.Definition{
		BaseCurrency: cfg.Portfolio.BaseCurrency,
		Positions:    posSpecs,
		Benchmark:    cfg.Portfolio.Benchmark,
	})
	if err != nil {
		fmt.Fprintf(streams.Stderr, "equilens risk: %v\n", err)
		return ExitRuntimeError
	}

	td := cfg.Risk.Volatility.TradingDays
	if td <= 0 {
		td = risk.DefaultTradingDays
	}
	inputs, err := portfolio.PrepareRiskInputs(snap, assetReturns, nil, cfg.Risk.Covariance, td)
	if err != nil {
		fmt.Fprintf(streams.Stderr, "equilens risk: %v\n", err)
		return ExitRuntimeError
	}

	rep := report.NewReport(report.Metadata{
		Title:           fmt.Sprintf("Portfolio Risk (%s)", sub),
		GeneratedAt:     time.Now().UTC(),
		SoftwareVersion: info.Version,
		ConfigHash:      cfgHash,
		DataHashes:      dataHashes,
		Seed:            cfg.Run.Seed,
		Workers:         cfg.Run.Workers,
		BaseCurrency:    cfg.Portfolio.BaseCurrency,
	})
	rep.Warnings = append(rep.Warnings, inputs.Warnings...)
	rep.Limitations = append(rep.Limitations, "VaR is not worst-case loss; review ES and stress scenarios alongside VaR.")

	rep.ExecutiveSummary = report.Section{
		ID:        "executive_summary",
		Title:     "Executive Summary",
		Available: true,
		Metrics: []report.MetricRow{
			{Label: "Assets", Value: strings.Join(inputs.Tickers, ", ")},
			{Label: "Aligned Observations", Value: fmt.Sprintf("%d", len(inputs.AlignedDates))},
			{Label: "Date Range", Value: fmt.Sprintf("%s to %s", inputs.Provenance.StartDate, inputs.Provenance.EndDate)},
			{Label: "Annualized Volatility", Value: fmt.Sprintf("%.4f", inputs.AnnualizedVolatility), Unit: "annual_ratio"},
		},
	}

	if sub == "dashboard" || sub == "var" {
		m := strings.ToLower(strings.TrimSpace(*method))
		varRows := make([][]string, 0)
		addRes := func(res risk.VaRESResult) {
			rep.Warnings = append(rep.Warnings, res.Warnings...)
			for _, p := range res.Points {
				esStr := "unavailable"
				if p.HasES {
					esStr = fmt.Sprintf("%.6f", p.ES)
				}
				varRows = append(varRows, []string{
					string(res.Method),
					fmt.Sprintf("%.2f%%", p.Confidence*100),
					fmt.Sprintf("%d", res.HorizonDays),
					fmt.Sprintf("%.6f", p.VaR),
					esStr,
					fmt.Sprintf("%.2f", p.VaRMonetary),
				})
			}
		}

		if m == "all" || m == "historical" {
			res, err := risk.HistoricalVaRES(inputs.PortfolioReturns, confs, cfg.Risk.HorizonDays, *portValue)
			if err != nil {
				fmt.Fprintf(streams.Stderr, "equilens risk var: %v\n", err)
				return ExitRuntimeError
			}
			addRes(res)
		}
		if m == "all" || m == "parametric" {
			res, err := risk.ParametricNormalVaRES(inputs.PortfolioReturns.Values(), confs, cfg.Risk.HorizonDays, *portValue)
			if err != nil {
				fmt.Fprintf(streams.Stderr, "equilens risk var: %v\n", err)
				return ExitRuntimeError
			}
			addRes(res)
		}
		if m == "all" || m == "cornish_fisher" {
			res, err := risk.CornishFisherVaRES(inputs.PortfolioReturns.Values(), confs, cfg.Risk.HorizonDays, *portValue)
			if err != nil {
				fmt.Fprintf(streams.Stderr, "equilens risk var: %v\n", err)
				return ExitRuntimeError
			}
			addRes(res)
		}
		if m == "all" || m == "monte_carlo" {
			sims := 10000
			innov := config.InnovationNormal
			mcDof := 5.0
			if cfg.Risk.MonteCarlo != nil {
				if cfg.Risk.MonteCarlo.Simulations > 0 {
					sims = cfg.Risk.MonteCarlo.Simulations
				}
				if cfg.Risk.MonteCarlo.Innovations != "" {
					innov = cfg.Risk.MonteCarlo.Innovations
				}
				if cfg.Risk.MonteCarlo.DoF > 0 {
					mcDof = cfg.Risk.MonteCarlo.DoF
				}
			}
			if *simulations > 0 {
				sims = *simulations
			}
			if *innovations != "" {
				innov = config.InnovationDist(strings.ToLower(*innovations))
			}
			if *dof > 0 {
				mcDof = *dof
			}
			means := make([]float64, len(inputs.Tickers))
			res, err := risk.MonteCarloVaRES(ctx, risk.MonteCarloVaRESConfig{
				Means:          means,
				Weights:        inputs.Weights,
				Covariance:     inputs.Covariance.Matrix,
				Simulations:    sims,
				HorizonDays:    cfg.Risk.HorizonDays,
				Confidences:    confs,
				PortfolioValue: *portValue,
				Innovations:    innov,
				DoF:            mcDof,
				Seed:           cfg.Run.Seed,
				Workers:        cfg.Run.Workers,
			})
			if err != nil {
				fmt.Fprintf(streams.Stderr, "equilens risk var (monte_carlo): %v\n", err)
				return errorExitCode(err)
			}
			addRes(res)
		}
		rep.RiskDashboard = report.Section{
			ID:        "risk_dashboard",
			Title:     "Risk Dashboard (VaR / ES)",
			Available: len(varRows) > 0,
			Table: &report.TableData{
				Columns: []string{"Method", "Confidence", "Horizon", "VaR", "ES", "VaR_Monetary"},
				Rows:    varRows,
			},
		}
	}

	if sub == "backtest" {
		w := 50
		if cfg.Risk.Backtest != nil && cfg.Risk.Backtest.EstimationWindow > 0 {
			w = cfg.Risk.Backtest.EstimationWindow
		}
		if *window > 0 {
			w = *window
		}
		conf := confs[len(confs)-1]
		est := risk.ParametricNormalVaREstimator
		if strings.EqualFold(*method, "historical") {
			est = risk.HistoricalVaREstimator
		}
		bt, err := risk.RollingVaRBacktest(inputs.PortfolioReturns, w, conf, est)
		if err != nil {
			fmt.Fprintf(streams.Stderr, "equilens risk backtest: %v\n", err)
			return ExitRuntimeError
		}
		rep.Warnings = append(rep.Warnings, bt.Warnings...)
		rep.Backtest = report.Section{
			ID:        "backtest",
			Title:     "VaR Backtest",
			Available: true,
			Metrics: []report.MetricRow{
				{Label: "Observations (T)", Value: fmt.Sprintf("%d", bt.Observations)},
				{Label: "Exceptions (x)", Value: fmt.Sprintf("%d", bt.Exceptions)},
				{Label: "Expected Exceptions", Value: fmt.Sprintf("%.2f", bt.ExpectedExceptions)},
				{Label: "Kupiec POF LR / p-value", Value: fmt.Sprintf("%.4f / %.4f", bt.Kupiec.LR, bt.Kupiec.PValue)},
				{Label: "Christoffersen Ind LR / p-value", Value: fmt.Sprintf("%.4f / %.4f", bt.ChristoffersenInd.LR, bt.ChristoffersenInd.PValue)},
				{Label: "Conditional Coverage LR / p-value", Value: fmt.Sprintf("%.4f / %.4f", bt.ConditionalCoverage.LR, bt.ConditionalCoverage.PValue)},
				{Label: "Traffic-Light Zone", Value: string(bt.Zone)},
			},
		}
	}

	if sub == "drawdown" {
		dd, err := risk.ComputeDrawdownFromReturns(inputs.PortfolioReturns, 1.0, *topN)
		if err != nil {
			fmt.Fprintf(streams.Stderr, "equilens risk drawdown: %v\n", err)
			return ExitRuntimeError
		}
		rows := make([][]string, len(dd.Episodes))
		for i, ep := range dd.Episodes {
			rows[i] = []string{string(ep.StartDate), string(ep.TroughDate), string(ep.RecoveryDate), fmt.Sprintf("%v", ep.Recovered), fmt.Sprintf("%.4f", ep.MaxDrawdown), fmt.Sprintf("%d", ep.DurationBars)}
		}
		rep.ExtraSections = append(rep.ExtraSections, report.Section{
			ID:        "drawdown",
			Title:     "Drawdown Analysis",
			Available: true,
			Metrics: []report.MetricRow{
				{Label: "Max Drawdown", Value: fmt.Sprintf("%.4f", dd.MaxDrawdown)},
				{Label: "Max Duration (bars)", Value: fmt.Sprintf("%d", dd.MaxDrawdownDurationBars)},
				{Label: "Longest Recovery (bars)", Value: fmt.Sprintf("%d", dd.LongestRecoveryBars)},
			},
			Table: &report.TableData{
				Columns: []string{"Start", "Trough", "Recovery", "Recovered", "MaxDD", "DurationBars"},
				Rows:    rows,
			},
		})
	}

	if sub == "ratios" {
		rr, err := risk.ComputePerformanceRatios(inputs.PortfolioReturns, risk.RatiosConfig{
			PeriodsPerYear:   *periodsPerYear,
			ConstantRiskFree: *rf,
		})
		if err != nil {
			fmt.Fprintf(streams.Stderr, "equilens risk ratios: %v\n", err)
			return ExitRuntimeError
		}
		rep.Warnings = append(rep.Warnings, rr.Warnings...)
		fmtRatio := func(rv risk.RatioValue) string {
			if !rv.Available {
				return "unavailable (" + rv.Reason + ")"
			}
			return fmt.Sprintf("%.4f", rv.Value)
		}
		rep.ExtraSections = append(rep.ExtraSections, report.Section{
			ID:        "ratios",
			Title:     "Performance Ratios",
			Available: true,
			Metrics: []report.MetricRow{
				{Label: "Annualized Return", Value: fmt.Sprintf("%.4f", rr.AnnualizedReturn)},
				{Label: "CAGR", Value: fmt.Sprintf("%.4f", rr.CAGR)},
				{Label: "Sharpe", Value: fmtRatio(rr.Sharpe)},
				{Label: "Sortino", Value: fmtRatio(rr.Sortino)},
				{Label: "Calmar", Value: fmtRatio(rr.Calmar)},
				{Label: "Treynor", Value: fmtRatio(rr.Treynor)},
				{Label: "Information Ratio", Value: fmtRatio(rr.InformationRatio)},
			},
		})
	}

	if sub == "attribution" {
		means := make([]float64, len(inputs.Tickers))
		attr, err := risk.DecomposeParametricVaR(inputs.Tickers, inputs.Weights, means, inputs.Covariance.Matrix, confs[len(confs)-1], cfg.Risk.HorizonDays, *portValue)
		if err != nil {
			fmt.Fprintf(streams.Stderr, "equilens risk attribution: %v\n", err)
			return ExitRuntimeError
		}
		rep.Warnings = append(rep.Warnings, attr.Warnings...)
		rows := make([][]string, len(attr.Contributions))
		for i, c := range attr.Contributions {
			rows[i] = []string{c.Ticker, fmt.Sprintf("%.4f", c.Weight), fmt.Sprintf("%.6f", c.MarginalVol), fmt.Sprintf("%.6f", c.ComponentVol), fmt.Sprintf("%.2f%%", c.VolShare*100), fmt.Sprintf("%.2f", c.ComponentVaR)}
		}
		rep.ExtraSections = append(rep.ExtraSections, report.Section{
			ID:        "attribution",
			Title:     "Risk Attribution (Euler)",
			Available: true,
			Table: &report.TableData{
				Columns: []string{"Ticker", "Weight", "MarginalVol", "ComponentVol", "VolShare", "ComponentVaR"},
				Rows:    rows,
			},
			Note: strings.Join(attr.Assumptions, "; "),
		})
	}

	if sub == "stress" {
		if *reverse {
			sens := make([]float64, len(inputs.Tickers))
			for i := range sens {
				sens[i] = 1.0
			}
			rs, err := risk.RunReverseStress(inputs.Tickers, inputs.Weights, sens, *targetLoss, *maxShock, 1e-9)
			if err != nil {
				fmt.Fprintf(streams.Stderr, "equilens risk stress --reverse: %v\n", err)
				return ExitRuntimeError
			}
			rep.ExtraSections = append(rep.ExtraSections, report.Section{
				ID:        "stress",
				Title:     "Reverse Stress Test",
				Available: true,
				Metrics: []report.MetricRow{
					{Label: "Target Loss", Value: fmt.Sprintf("%.4f", rs.TargetLoss)},
					{Label: "Required Shock", Value: fmt.Sprintf("%.4f", rs.ShockScalar)},
					{Label: "Residual", Value: fmt.Sprintf("%.3e", rs.Residual)},
				},
				Note: rs.Note,
			})
		} else if strings.TrimSpace(*factorStr) != "" {
			shocks, err := parseFactorShocks(*factorStr)
			if err != nil {
				fmt.Fprintf(streams.Stderr, "equilens risk stress --factor: %v\n", err)
				return ExitUsageError
			}
			betas, source, err := parseFactorBetas(*betasStr, inputs.Tickers, shocks, *betaSource)
			if err != nil {
				fmt.Fprintf(streams.Stderr, "equilens risk stress --betas: %v\n", err)
				return ExitUsageError
			}
			name := *scenarioName
			if name == "" {
				name = "factor_stress"
			}
			fsRes, err := risk.RunFactorStress(name, inputs.Tickers, inputs.Weights, shocks, betas, source, *portValue)
			if err != nil {
				fmt.Fprintf(streams.Stderr, "equilens risk stress --factor: %v\n", err)
				return ExitRuntimeError
			}
			rep.Warnings = append(rep.Warnings, fsRes.Warnings...)
			rows := make([][]string, len(inputs.Tickers))
			for i, tk := range inputs.Tickers {
				rows[i] = []string{tk, fmt.Sprintf("%.4f", inputs.Weights[i]), fmt.Sprintf("%.6f", fsRes.AssetImpacts[tk])}
			}
			rep.ExtraSections = append(rep.ExtraSections, report.Section{
				ID:        "stress",
				Title:     "Factor Stress Test",
				Available: true,
				Metrics: []report.MetricRow{
					{Label: "Scenario", Value: fsRes.ScenarioName},
					{Label: "Beta Source", Value: fsRes.BetaSource},
					{Label: "Portfolio Return", Value: fmt.Sprintf("%.4f", fsRes.PortfolioReturn)},
					{Label: "Portfolio Loss", Value: fmt.Sprintf("%.4f", fsRes.PortfolioLoss)},
					{Label: "Loss Monetary", Value: fmt.Sprintf("%.2f", fsRes.LossMonetary)},
				},
				Table: &report.TableData{
					Columns: []string{"Ticker", "Weight", "Impact"},
					Rows:    rows,
				},
				Note: fsRes.Note,
			})
		} else {
			sd := inputs.Provenance.StartDate
			ed := inputs.Provenance.EndDate
			if *startStr != "" {
				sd = fin.Date(*startStr)
			}
			if *endStr != "" {
				ed = fin.Date(*endStr)
			}
			name := *scenarioName
			if name == "" {
				name = "historical_replay"
			}
			hs, err := risk.RunHistoricalStress(name, inputs.Tickers, inputs.Weights, assetReturns, sd, ed, *portValue)
			if err != nil {
				fmt.Fprintf(streams.Stderr, "equilens risk stress: %v\n", err)
				return ExitRuntimeError
			}
			rep.ExtraSections = append(rep.ExtraSections, report.Section{
				ID:        "stress",
				Title:     "Historical Stress Replay",
				Available: true,
				Metrics: []report.MetricRow{
					{Label: "Scenario", Value: hs.ScenarioName},
					{Label: "Window", Value: fmt.Sprintf("%s to %s (%d bars)", hs.StartDate, hs.EndDate, hs.Observations)},
					{Label: "Weight Basis", Value: hs.WeightBasis},
					{Label: "Cumulative Return", Value: fmt.Sprintf("%.4f", hs.CumulativeReturn)},
					{Label: "Estimated Loss", Value: fmt.Sprintf("%.4f", hs.EstimatedLoss)},
					{Label: "Loss Monetary", Value: fmt.Sprintf("%.2f", hs.LossMonetary)},
				},
				Note: hs.Note,
			})
		}
	}

	if sub == "rebalance" {
		var rDates []fin.Date
		if strings.TrimSpace(*rebalDatesStr) != "" {
			for _, part := range strings.Split(*rebalDatesStr, ",") {
				if t := strings.TrimSpace(part); t != "" {
					rDates = append(rDates, fin.Date(t))
				}
			}
		}
		reb, err := portfolio.SimulateRebalance(inputs.Tickers, inputs.Weights, assetReturns, portfolio.RebalanceSchedule{
			RebalanceDates:     rDates,
			TransactionCostBps: *costBps,
			InitialValue:       *portValue,
		})
		if err != nil {
			fmt.Fprintf(streams.Stderr, "equilens risk rebalance: %v\n", err)
			return ExitRuntimeError
		}
		rep.ExtraSections = append(rep.ExtraSections, report.Section{
			ID:        "rebalance",
			Title:     "Rebalance Simulation",
			Available: true,
			Metrics: []report.MetricRow{
				{Label: "Events", Value: fmt.Sprintf("%d", len(reb.Events))},
				{Label: "Total Turnover (one-way)", Value: fmt.Sprintf("%.4f", reb.TotalTurnover)},
				{Label: "Total Cost", Value: fmt.Sprintf("%.2f", reb.TotalCost)},
				{Label: "Final Equity", Value: fmt.Sprintf("%.2f", reb.FinalEquity)},
			},
		})
	}

	return writeReportOutput(rep, &g, fmt.Sprintf("risk-%s", sub), streams)
}

func parseFloatCSV(s string) ([]float64, error) {
	parts := strings.Split(s, ",")
	out := make([]float64, 0, len(parts))
	for _, p := range parts {
		t := strings.TrimSpace(p)
		if t == "" {
			continue
		}
		v, err := strconv.ParseFloat(t, 64)
		if err != nil {
			return nil, fmt.Errorf("invalid float %q: %w", t, err)
		}
		out = append(out, v)
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("empty list")
	}
	return out, nil
}

func parseFactorShocks(s string) ([]risk.FactorShock, error) {
	parts := strings.Split(s, ",")
	shocks := make([]risk.FactorShock, 0, len(parts))
	for _, p := range parts {
		item := strings.TrimSpace(p)
		if item == "" {
			continue
		}
		eq := strings.IndexByte(item, '=')
		if eq <= 0 || eq == len(item)-1 {
			return nil, fmt.Errorf("invalid factor shock %q (expected factor=value[%%|bps])", item)
		}
		name := strings.TrimSpace(item[:eq])
		rawVal := strings.TrimSpace(item[eq+1:])
		unit := risk.ShockFraction
		switch {
		case strings.HasSuffix(strings.ToLower(rawVal), "bps"):
			unit = risk.ShockBps
			rawVal = strings.TrimSpace(rawVal[:len(rawVal)-3])
		case strings.HasSuffix(rawVal, "%"):
			unit = risk.ShockPercent
			rawVal = strings.TrimSpace(rawVal[:len(rawVal)-1])
		}
		val, err := strconv.ParseFloat(rawVal, 64)
		if err != nil {
			return nil, fmt.Errorf("invalid shock value %q for factor %q: %w", item[eq+1:], name, err)
		}
		shocks = append(shocks, risk.FactorShock{Factor: name, Value: val, Unit: unit})
	}
	if len(shocks) == 0 {
		return nil, fmt.Errorf("no factor shocks provided")
	}
	return shocks, nil
}

func parseFactorBetas(s string, tickers []string, shocks []risk.FactorShock, betaSource string) (map[string]map[string]float64, string, error) {
	betas := make(map[string]map[string]float64, len(tickers))
	if strings.TrimSpace(s) == "" {
		for _, tk := range tickers {
			m := make(map[string]float64, len(shocks))
			for _, sh := range shocks {
				m[sh.Factor] = 1.0
			}
			betas[tk] = m
		}
		return betas, "unit_default", nil
	}
	for _, part := range strings.Split(s, ",") {
		item := strings.TrimSpace(part)
		if item == "" {
			continue
		}
		colon := strings.IndexByte(item, ':')
		eq := strings.IndexByte(item, '=')
		if colon <= 0 || eq <= colon+1 || eq == len(item)-1 {
			return nil, "", fmt.Errorf("invalid beta mapping %q (expected TICKER:factor=value)", item)
		}
		tk := strings.TrimSpace(item[:colon])
		fac := strings.TrimSpace(item[colon+1 : eq])
		val, err := strconv.ParseFloat(strings.TrimSpace(item[eq+1:]), 64)
		if err != nil {
			return nil, "", fmt.Errorf("invalid beta value %q: %w", item, err)
		}
		if betas[tk] == nil {
			betas[tk] = make(map[string]float64)
		}
		betas[tk][fac] = val
	}
	if betaSource == "" {
		betaSource = "custom"
	}
	return betas, betaSource, nil
}
