package cli

import (
	"context"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/equilens/equilens/internal/config"
	"github.com/equilens/equilens/internal/data/csvprovider"
	"github.com/equilens/equilens/internal/fin"
	"github.com/equilens/equilens/internal/report"
	"github.com/equilens/equilens/internal/valuation"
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
	if err := fs.Parse(args); err != nil {
		return ExitUsageError
	}
	if strings.TrimSpace(g.configPath) == "" {
		fmt.Fprintln(streams.Stderr, "equilens value: --config is required")
		return ExitUsageError
	}

	ctx, cancel := withTimeout(parentCtx, g.timeout)
	defer cancel()
	if err := ctx.Err(); err != nil {
		fmt.Fprintf(streams.Stderr, "equilens value: %v\n", err)
		return errorExitCode(err)
	}

	cfg, err := config.LoadValuation(g.configPath)
	if err != nil {
		fmt.Fprintf(streams.Stderr, "equilens value: %v\n", err)
		return ExitUsageError
	}
	if g.seedSet {
		cfg.Run.Seed = g.seed
	}
	if g.workersSet {
		cfg.Run.Workers = g.workers
	}
	ticker := cfg.Company.Ticker
	if strings.TrimSpace(*tickerOverride) != "" {
		ticker = strings.TrimSpace(*tickerOverride)
	}

	fundPath := cfg.Company.Fundamentals
	if !filepath.IsAbs(fundPath) {
		if _, err := os.Stat(fundPath); err != nil {
			alt := filepath.Join(filepath.Dir(g.configPath), fundPath)
			if _, err2 := os.Stat(alt); err2 == nil {
				fundPath = alt
			}
		}
	}
	fundFile, err := os.Open(fundPath)
	if err != nil {
		fmt.Fprintf(streams.Stderr, "equilens value: open fundamentals %s: %v\n", fundPath, err)
		return ExitRuntimeError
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
		return errorExitCode(err)
	}
	if len(fund.Periods) == 0 {
		fmt.Fprintln(streams.Stderr, "equilens value: fundamentals contain no periods")
		return ExitRuntimeError
	}

	cfgHash, _ := sha256File(g.configPath)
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
		return ExitRuntimeError
	}
	rep.Trace = append(rep.Trace, cocRes.Trace...)
	rep.Assumptions = append(rep.Assumptions,
		report.Assumption{Name: "Risk-Free Rate", Value: fmt.Sprintf("%.4f", cfg.CostOfCapital.RiskFree), Unit: "annual_ratio", Source: g.configPath},
		report.Assumption{Name: "Equity Risk Premium", Value: fmt.Sprintf("%.4f", cfg.CostOfCapital.EquityRiskPremium), Unit: "annual_ratio", Source: g.configPath},
		report.Assumption{Name: "WACC", Value: fmt.Sprintf("%.4f", cocRes.WACC), Unit: "annual_ratio", Source: "CAPM"},
		report.Assumption{Name: "Terminal Growth", Value: fmt.Sprintf("%.4f", cfg.DCF.Terminal.Growth), Unit: "annual_ratio", Source: g.configPath},
	)

	m := strings.ToLower(strings.TrimSpace(*method))
	if m == "" || m == "all" || m == "dcf" {
		dcfRes, err := valuation.CalculateDCF(valuation.DCFInputs{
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
		})
		if err != nil {
			fmt.Fprintf(streams.Stderr, "equilens value: DCF: %v\n", err)
			return ExitRuntimeError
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

	if *withSensitivity {
		rep.Sensitivity.UnavailableReason = "enable via internal/valuation.RunSensitivityGrid in full batch mode"
	}
	if *withMC {
		rep.MonteCarlo.UnavailableReason = "enable via internal/valuation.RunMonteCarlo in full batch mode"
	}
	rep.Limitations = append(rep.Limitations, "Educational and analytical output only; not investment advice.")

	if g.verbose {
		fmt.Fprintf(streams.Stderr, "value run completed for %s (seed=%d, workers=%d)\n", ticker, cfg.Run.Seed, cfg.Run.Workers)
	}
	return writeReportOutput(rep, &g, fmt.Sprintf("value-%s", ticker), streams)
}
