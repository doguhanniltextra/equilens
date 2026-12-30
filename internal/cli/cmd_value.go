// Copyright 2026 doguhanniltextra
// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"context"
	"flag"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/equilens/equilens/internal/config"
	"github.com/equilens/equilens/internal/data/csvprovider"
	"github.com/equilens/equilens/internal/fin"
	"github.com/equilens/equilens/internal/report"
	"github.com/equilens/equilens/internal/valuation"
	"gopkg.in/yaml.v3"
)

func runValue(parentCtx context.Context, args []string, info BuildInfo, streams IO) int {
	fs := flag.NewFlagSet("value", flag.ContinueOnError)
	fs.SetOutput(streams.Stderr)
	var g globalFlags
	g.register(fs)
	method := fs.String("method", "all", "Valuation method: all or dcf")
	tickerOverride := fs.String("ticker", "", "Override ticker symbol from config")
	withSensitivity := fs.Bool("sensitivity", false, "Include sensitivity grid in report")
	withMC := fs.Bool("monte-carlo", false, "Include Monte Carlo valuation distribution in report")
	batchFile := fs.String("batch", "", "Batch file containing YAML list or comma-separated valuation config paths")
	if err := fs.Parse(args); err != nil {
		return ExitUsageError
	}

	ctx, cancel := withTimeout(parentCtx, g.timeout)
	defer cancel()
	if err := ctx.Err(); err != nil {
		fmt.Fprintf(streams.Stderr, "equilens value: %v\n", err)
		return errorExitCode(err)
	}

	if strings.TrimSpace(*batchFile) != "" {
		return runValueBatch(ctx, *batchFile, &g, *method, *tickerOverride, *withSensitivity, *withMC, info, streams)
	}

	if strings.TrimSpace(g.configPath) == "" {
		fmt.Fprintln(streams.Stderr, "equilens value: --config or --batch is required")
		return ExitUsageError
	}

	rep, ticker, code := buildValueReport(ctx, g.configPath, &g, *method, *tickerOverride, *withSensitivity, *withMC, info, streams)
	if code != ExitOK {
		return code
	}
	return writeReportOutput(rep, &g, fmt.Sprintf("value-%s", ticker), streams)
}

func runValueBatch(ctx context.Context, batchPath string, g *globalFlags, method, tickerOverride string, withSensitivity, withMC bool, info BuildInfo, streams IO) int {
	paths, err := loadBatchConfigPaths(batchPath)
	if err != nil {
		fmt.Fprintf(streams.Stderr, "equilens value --batch: %v\n", err)
		return ExitUsageError
	}
	if len(paths) == 0 {
		fmt.Fprintln(streams.Stderr, "equilens value --batch: no config paths found")
		return ExitUsageError
	}

	firstErrCode := ExitOK
	succeeded := 0
	failed := 0
	for i, cfgPath := range paths {
		if err := ctx.Err(); err != nil {
			fmt.Fprintf(streams.Stderr, "equilens value --batch: %v\n", err)
			return errorExitCode(err)
		}
		rep, ticker, code := buildValueReport(ctx, cfgPath, g, method, tickerOverride, withSensitivity, withMC, info, streams)
		if code != ExitOK {
			failed++
			if firstErrCode == ExitOK {
				firstErrCode = code
			}
			fmt.Fprintf(streams.Stderr, "equilens value --batch: [%d/%d] %s failed (exit %d)\n", i+1, len(paths), cfgPath, code)
			if g.failFast {
				return code
			}
			continue
		}
		writeCode := writeReportOutput(rep, g, fmt.Sprintf("value-%s", ticker), streams)
		if writeCode != ExitOK {
			failed++
			if firstErrCode == ExitOK {
				firstErrCode = writeCode
			}
			if g.failFast {
				return writeCode
			}
			continue
		}
		succeeded++
	}
	if g.verbose || failed > 0 {
		fmt.Fprintf(streams.Stderr, "equilens value --batch: completed %d succeeded, %d failed\n", succeeded, failed)
	}
	return firstErrCode
}

func loadBatchConfigPaths(batchPath string) ([]string, error) {
	raw, err := os.ReadFile(batchPath)
	if err != nil {
		return nil, err
	}
	baseDir := filepath.Dir(batchPath)

	var items []string
	if err := yaml.Unmarshal(raw, &items); err == nil && len(items) > 0 {
		return resolveBatchPaths(items, baseDir), nil
	}

	// Fallback: comma-separated and/or newline-separated list (ignoring blank lines and # comments).
	for _, line := range strings.Split(string(raw), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		for _, part := range strings.Split(line, ",") {
			p := strings.TrimSpace(part)
			if p != "" {
				items = append(items, p)
			}
		}
	}
	return resolveBatchPaths(items, baseDir), nil
}

func resolveBatchPaths(items []string, baseDir string) []string {
	out := make([]string, 0, len(items))
	for _, p := range items {
		p = strings.TrimSpace(p)
		if p == "" {
			continue
		}
		if !filepath.IsAbs(p) {
			if _, err := os.Stat(p); err != nil {
				alt := filepath.Join(baseDir, p)
				if _, err2 := os.Stat(alt); err2 == nil {
					p = alt
				}
			}
		}
		out = append(out, p)
	}
	return out
}

func buildValueReport(ctx context.Context, cfgPath string, g *globalFlags, method, tickerOverride string, withSensitivity, withMC bool, info BuildInfo, streams IO) (*report.Report, string, int) {
	cfg, err := config.LoadValuation(cfgPath)
	if err != nil {
		fmt.Fprintf(streams.Stderr, "equilens value: %v\n", err)
		return nil, "", ExitUsageError
	}
	if g.seedSet {
		cfg.Run.Seed = g.seed
	}
	if g.workersSet {
		cfg.Run.Workers = g.workers
	}
	ticker := cfg.Company.Ticker
	if strings.TrimSpace(tickerOverride) != "" {
		ticker = strings.TrimSpace(tickerOverride)
	}

	fundPath := cfg.Company.Fundamentals
	if !filepath.IsAbs(fundPath) {
		if _, err := os.Stat(fundPath); err != nil {
			alt := filepath.Join(filepath.Dir(cfgPath), fundPath)
			if _, err2 := os.Stat(alt); err2 == nil {
				fundPath = alt
			}
		}
	}
	fundFile, err := os.Open(fundPath)
	if err != nil {
		fmt.Fprintf(streams.Stderr, "equilens value: open fundamentals %s: %v\n", fundPath, err)
		return nil, "", ExitRuntimeError
	}
	defer fundFile.Close()

	var fund *fin.Fundamentals
	if strings.EqualFold(filepath.Ext(fundPath), ".csv") {
		fund, err = csvprovider.ParseFundamentalsCSV(ctx, fundFile)
	} else {
		fund, err = csvprovider.ParseFundamentalsJSON(ctx, fundFile)
	}
	if err != nil {
		fmt.Fprintf(streams.Stderr, "equilens value: parse fundamentals: %v\n", err)
		return nil, "", errorExitCode(err)
	}
	if len(fund.Periods) == 0 {
		fmt.Fprintln(streams.Stderr, "equilens value: fundamentals contain no periods")
		return nil, "", ExitRuntimeError
	}

	cfgHash, _ := sha256File(cfgPath)
	fundHash, _ := sha256File(fundPath)
	rep := report.NewReport(report.Metadata{
		Title:           fmt.Sprintf("Valuation: %s", ticker),
		Ticker:          ticker,
		GeneratedAt:     time.Now().UTC(),
		SoftwareVersion: info.Version,
		ConfigHash:      cfgHash,
		DataHashes:      map[string]string{"fundamentals": fundHash},
		Seed:            cfg.Run.Seed,
		Workers:         cfg.Run.Workers,
		BaseCurrency:    cfg.Run.Currency,
	})

	last := fund.Periods[len(fund.Periods)-1]
	cocBeta := 1.0
	if cfg.CostOfCapital.Beta.Value != nil {
		cocBeta = *cfg.CostOfCapital.Beta.Value
	}
	betaMethod := valuation.BetaRaw
	switch cfg.CostOfCapital.Beta.Source {
	case config.BetaSourceBlume:
		betaMethod = valuation.BetaBlume
	case config.BetaSourcePeers:
		betaMethod = valuation.BetaPeer
	}
	capMethod := valuation.CapitalTarget
	switch cfg.CostOfCapital.CapitalStructure.Mode {
	case config.CapitalStructureMarket:
		capMethod = valuation.CapitalMarket
	case config.CapitalStructureBook:
		capMethod = valuation.CapitalBook
	}
	cocRes, err := valuation.CalculateCostOfCapital(valuation.CostOfCapitalInputs{
		RiskFreeRate:        cfg.CostOfCapital.RiskFree,
		EquityRiskPremium:   cfg.CostOfCapital.EquityRiskPremium,
		CountryRiskPremium:  cfg.CostOfCapital.CountryRiskPremium,
		SizePremium:         cfg.CostOfCapital.SizePremium,
		PreTaxCostOfDebt:    cfg.CostOfCapital.PreTaxCostOfDebt,
		TaxRate:             cfg.CostOfCapital.TaxRate,
		BetaMethod:          betaMethod,
		Beta:                cocBeta,
		PeerDebtToEquity:    0.3,
		PeerTaxRate:         cfg.CostOfCapital.TaxRate,
		ReleverBeta:         cfg.CostOfCapital.Beta.ReleverToTarget,
		CapitalMethod:       capMethod,
		TargetDebtToCapital: cfg.CostOfCapital.CapitalStructure.DebtToCapital,
		MarketDebt:          last.Debt,
		MarketEquity:        last.BookValueEquity,
	})
	if err != nil {
		fmt.Fprintf(streams.Stderr, "equilens value: cost of capital: %v\n", err)
		return nil, "", ExitRuntimeError
	}
	rep.Trace = append(rep.Trace, cocRes.Trace...)
	rep.Assumptions = append(rep.Assumptions,
		report.Assumption{Name: "Risk-Free Rate", Value: fmt.Sprintf("%.4f", cfg.CostOfCapital.RiskFree), Unit: "annual_ratio", Source: cfgPath},
		report.Assumption{Name: "Equity Risk Premium", Value: fmt.Sprintf("%.4f", cfg.CostOfCapital.EquityRiskPremium), Unit: "annual_ratio", Source: cfgPath},
		report.Assumption{Name: "WACC", Value: fmt.Sprintf("%.4f", cocRes.WACC), Unit: "annual_ratio", Source: "CAPM"},
		report.Assumption{Name: "Terminal Growth", Value: fmt.Sprintf("%.4f", cfg.DCF.Terminal.Growth), Unit: "annual_ratio", Source: cfgPath},
	)

	dcfIn := valuation.DCFInputs{
		Config:           cfg.DCF,
		CashFlow:         valuation.CashFlowFCFF,
		Currency:         cfg.Run.Currency,
		CashFlowBasis:    fund.Inflation,
		DiscountBasis:    fund.Inflation,
		HistoricalBasis:  fund.Inflation,
		BaseRevenue:      last.Revenue,
		TaxRate:          cfg.CostOfCapital.TaxRate,
		DiscountRate:     cocRes.WACC,
		CostOfEquity:     cocRes.CostOfEquity,
		Debt:             last.Debt,
		Cash:             last.Cash,
		MinorityInterest: last.MinorityInterest,
		PreferredEquity:  last.PreferredEquity,
		DilutedShares:    fund.DilutedShares,
	}

	m := strings.ToLower(strings.TrimSpace(method))
	if m == "" || m == "all" || m == "dcf" {
		dcfRes, err := valuation.CalculateDCF(dcfIn)
		if err != nil {
			fmt.Fprintf(streams.Stderr, "equilens value: DCF: %v\n", err)
			return nil, "", ExitRuntimeError
		}
		rep.Trace = append(rep.Trace, dcfRes.Valuation.Trace...)
		rep.Warnings = append(rep.Warnings, dcfRes.Valuation.Warnings...)

		tvShare := "unavailable"
		if dcfRes.TerminalValueShare != nil {
			tvShare = fmt.Sprintf("%.2f%%", (*dcfRes.TerminalValueShare)*100)
		}
		rep.ExecutiveSummary = report.Section{
			ID:        "executive_summary",
			Title:     "Executive Summary",
			Available: true,
			Metrics: []report.MetricRow{
				{Label: "Enterprise Value", Value: fmt.Sprintf("%.2f", dcfRes.Valuation.EnterpriseValue), Unit: string(cfg.Run.Currency), Currency: string(cfg.Run.Currency)},
				{Label: "Equity Value", Value: fmt.Sprintf("%.2f", dcfRes.Valuation.EquityValue), Unit: string(cfg.Run.Currency), Currency: string(cfg.Run.Currency)},
				{Label: "Value Per Share", Value: fmt.Sprintf("%.4f", dcfRes.Valuation.PerShare), Unit: string(cfg.Run.Currency), Currency: string(cfg.Run.Currency)},
				{Label: "Terminal Value Share of EV", Value: tvShare, Unit: "percent"},
			},
		}

		rows := make([][]string, len(dcfRes.Forecast))
		for i, yr := range dcfRes.Forecast {
			rows[i] = []string{
				fmt.Sprintf("%d", yr.Year),
				yr.Phase,
				fmt.Sprintf("%.2f", yr.Revenue),
				fmt.Sprintf("%.2f", yr.EBIT),
				fmt.Sprintf("%.2f", yr.FCFF),
				fmt.Sprintf("%.2f", yr.PresentValue),
			}
		}
		rep.DCFBreakdown = report.Section{
			ID:        "dcf_breakdown",
			Title:     "DCF Breakdown",
			Available: true,
			Table: &report.TableData{
				Columns: []string{"Year", "Phase", "Revenue", "EBIT", "FCFF", "PV"},
				Rows:    rows,
			},
		}

		rep.FootballField = report.Section{
			ID:        "football_field",
			Title:     "Football Field Valuation",
			Available: true,
			Bars: []report.BarItem{
				{Label: "DCF (Base)", Low: dcfRes.Valuation.PerShare * 0.9, Mid: dcfRes.Valuation.PerShare, High: dcfRes.Valuation.PerShare * 1.1, Unit: string(cfg.Run.Currency)},
			},
			Note: "Base DCF range shown at ±10% illustrative band when peer multiples are not provided.",
		}
	}

	if withSensitivity {
		gridCfg := config.SensitivityGrid{
			X:     "wacc",
			Y:     "terminal_growth",
			XStep: 0.005,
			YStep: 0.0025,
			Steps: 2,
		}
		if cfg.Sensitivity != nil && len(cfg.Sensitivity.Grids) > 0 {
			gridCfg = cfg.Sensitivity.Grids[0]
		}
		grid, err := valuation.CalculateSensitivityGrid(ctx, dcfIn, gridCfg, cfg.Run.Workers)
		if err != nil {
			fmt.Fprintf(streams.Stderr, "equilens value: sensitivity: %v\n", err)
			return nil, "", errorExitCode(err)
		}
		cols := make([]string, 0, len(grid.XValues)+1)
		cols = append(cols, fmt.Sprintf("%s \\ %s", grid.YName, grid.XName))
		for _, xv := range grid.XValues {
			cols = append(cols, fmt.Sprintf("%.4f", xv))
		}
		rows := make([][]string, len(grid.YValues))
		for yi, yv := range grid.YValues {
			row := make([]string, len(grid.XValues)+1)
			row[0] = fmt.Sprintf("%.4f", yv)
			for xi, cell := range grid.Cells[yi] {
				if cell.PerShare != nil && cell.Status == "ok" {
					row[xi+1] = fmt.Sprintf("%.4f", *cell.PerShare)
				} else {
					row[xi+1] = "err"
				}
			}
			rows[yi] = row
		}
		rep.Sensitivity = report.Section{
			ID:        "sensitivity",
			Title:     "Sensitivity & Scenario Analysis",
			Available: true,
			Table: &report.TableData{
				Columns: cols,
				Rows:    rows,
			},
			Note: fmt.Sprintf("Two-way sensitivity grid: X=%s, Y=%s (%dx%d cells).", grid.XName, grid.YName, len(grid.YValues), len(grid.XValues)),
		}
	}

	if withMC {
		mcCfg := defaultMonteCarloConfig(dcfIn)
		if cfg.MonteCarlo != nil && len(cfg.MonteCarlo.Distributions) > 0 {
			mcCfg = *cfg.MonteCarlo
			if mcCfg.Simulations <= 0 {
				mcCfg.Simulations = 2000
			}
		}
		mcRes, err := valuation.CalculateMonteCarloDCF(ctx, valuation.MonteCarloInputs{
			DCF:           dcfIn,
			Config:        mcCfg,
			Seed:          cfg.Run.Seed,
			Workers:       cfg.Run.Workers,
			RetainSamples: false,
		})
		if err != nil {
			fmt.Fprintf(streams.Stderr, "equilens value: monte-carlo: %v\n", err)
			return nil, "", errorExitCode(err)
		}
		rep.MonteCarlo = report.Section{
			ID:        "monte_carlo",
			Title:     "Monte Carlo Distribution",
			Available: true,
			Metrics: []report.MetricRow{
				{Label: "Simulations", Value: fmt.Sprintf("%d", mcRes.Simulations)},
				{Label: "Valid Draws", Value: fmt.Sprintf("%d", mcRes.Summary.Count)},
				{Label: "Rejected Draws", Value: fmt.Sprintf("%d (%.2f%%)", mcRes.Rejected, mcRes.RejectionRate*100)},
				{Label: "Mean Per Share", Value: fmt.Sprintf("%.4f", mcRes.Summary.Mean), Unit: string(cfg.Run.Currency), Currency: string(cfg.Run.Currency)},
				{Label: "Median Per Share", Value: fmt.Sprintf("%.4f", mcRes.Summary.Median), Unit: string(cfg.Run.Currency), Currency: string(cfg.Run.Currency)},
				{Label: "Std Dev", Value: fmt.Sprintf("%.4f", mcRes.Summary.StdDev), Unit: string(cfg.Run.Currency), Currency: string(cfg.Run.Currency)},
				{Label: "P5 / P25 / P50 / P75 / P95", Value: fmt.Sprintf("%.4f / %.4f / %.4f / %.4f / %.4f", mcRes.Summary.P5, mcRes.Summary.P25, mcRes.Summary.P50, mcRes.Summary.P75, mcRes.Summary.P95), Unit: string(cfg.Run.Currency)},
				{Label: "Quantile Method", Value: mcRes.Summary.QuantileMethod},
				{Label: "Seed", Value: fmt.Sprintf("%d", mcRes.Seed)},
			},
			Note: fmt.Sprintf("Sampled assumptions: %s.", strings.Join(mcRes.Assumptions, ", ")),
		}
	}

	rep.Limitations = append(rep.Limitations, "Educational and analytical output only; not investment advice.")

	if g.verbose {
		fmt.Fprintf(streams.Stderr, "value run completed for %s (seed=%d, workers=%d)\n", ticker, cfg.Run.Seed, cfg.Run.Workers)
	}
	return rep, ticker, ExitOK
}

func defaultMonteCarloConfig(in valuation.DCFInputs) config.MonteCarloValuationConfig {
	rateName := "wacc"
	baseRate := in.DiscountRate
	if in.CashFlow == valuation.CashFlowFCFE {
		rateName = "cost_of_equity"
		baseRate = in.CostOfEquity
	}
	sd := 0.01
	lo := math.Max(0.01, baseRate-0.02)
	hi := baseRate + 0.02
	if in.Config.Terminal.Method == config.TerminalGordon || in.Config.Terminal.Method == config.TerminalBoth {
		if minAllowed := in.Config.Terminal.Growth + 0.005; lo < minAllowed {
			lo = minAllowed
		}
	}
	if lo >= hi {
		hi = lo + 0.02
		baseRate = (lo + hi) / 2
	}
	mean := baseRate
	return config.MonteCarloValuationConfig{
		Simulations: 2000,
		Distributions: map[string]config.DistributionSpec{
			rateName: {
				Dist: config.DistNormal,
				Mean: &mean,
				SD:   &sd,
				Min:  &lo,
				Max:  &hi,
			},
		},
		MaxRejectionRate: 0.25,
	}
}
