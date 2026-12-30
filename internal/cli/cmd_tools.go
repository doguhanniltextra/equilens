// Copyright 2026 doguhanniltextra
// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"strconv"
	"strings"

	"github.com/equilens/equilens/internal/fin"
	"github.com/equilens/equilens/internal/portfolio"
	"github.com/equilens/equilens/internal/valuation"
)

func runTools(args []string, streams IO) int {
	if len(args) == 0 || isHelpArg(args[0]) {
		fmt.Fprintln(streams.Stdout, `Usage: equilens tools <subcommand> [flags]

Subcommands:
  compound          Monthly-compounded savings projection
  real-return       Fisher real return vs benchmark rates
  multiples         Quick P/E, P/B, EV/EBITDA peer comparison
  dividend-income   Dividend yield and multi-year passive income schedule
  pnl               Multi-lot weighted-average cost and P&L summary
  concentration     Single-name and top-3 portfolio concentration check`)
		if len(args) == 0 {
			return ExitUsageError
		}
		return ExitOK
	}

	sub := args[0]
	rest := args[1:]
	switch sub {
	case "compound":
		return runToolCompound(rest, streams)
	case "real-return":
		return runToolRealReturn(rest, streams)
	case "multiples":
		return runToolMultiples(rest, streams)
	case "dividend-income":
		return runToolDividendIncome(rest, streams)
	case "pnl":
		return runToolPnL(rest, streams)
	case "concentration":
		return runToolConcentration(rest, streams)
	default:
		fmt.Fprintf(streams.Stderr, "equilens tools: unknown subcommand %q\n", sub)
		return ExitUsageError
	}
}

func runToolCompound(args []string, streams IO) int {
	fs := flag.NewFlagSet("tools compound", flag.ContinueOnError)
	fs.SetOutput(streams.Stderr)
	currency := fs.String("currency", "USD", "Currency code")
	initial := fs.Float64("initial", 0, "Initial amount")
	monthly := fs.Float64("monthly", 0, "Monthly contribution")
	annualReturn := fs.Float64("return", 0.08, "Annual nominal return (decimal, e.g. 0.08)")
	years := fs.Int("years", 10, "Projection years")
	inflationStr := fs.String("inflation", "", "Optional annual inflation rate (decimal)")
	format := fs.String("format", "table", "Output format: table or json")
	if err := fs.Parse(args); err != nil {
		return ExitUsageError
	}
	infPtr, err := parseOptionalFloat(*inflationStr)
	if err != nil {
		fmt.Fprintf(streams.Stderr, "equilens tools compound: invalid --inflation: %v\n", err)
		return ExitUsageError
	}
	res, err := valuation.CalculateCompoundInterest(valuation.CompoundInputs{
		Currency:            fin.Currency(strings.ToUpper(strings.TrimSpace(*currency))),
		InitialAmount:       *initial,
		MonthlyContribution: *monthly,
		AnnualReturn:        *annualReturn,
		Years:               *years,
		InflationRate:       infPtr,
	})
	if err != nil {
		fmt.Fprintf(streams.Stderr, "equilens tools compound: %v\n", err)
		return ExitRuntimeError
	}
	if strings.EqualFold(strings.TrimSpace(*format), "json") {
		return writeJSONStdout(res, streams)
	}
	fmt.Fprintf(streams.Stdout, "Compound Interest (%s, %d years, %.2f%%/yr)\n", res.Currency, res.Years, res.AnnualReturn*100)
	fmt.Fprintf(streams.Stdout, "  Total Contributed: %.2f\n  Total Earnings:    %.2f\n  Final Balance:     %.2f\n", res.TotalContributed, res.TotalEarnings, res.FinalBalance)
	if res.FinalRealBalance != nil {
		fmt.Fprintf(streams.Stdout, "  Final Real Balance: %.2f\n", *res.FinalRealBalance)
	}
	fmt.Fprintln(streams.Stdout, "\nYear  Contributed      Earnings         Balance          Real")
	for _, y := range res.Schedule {
		realStr := "-"
		if y.RealBalance != nil {
			realStr = fmt.Sprintf("%.2f", *y.RealBalance)
		}
		fmt.Fprintf(streams.Stdout, "%-5d %-16.2f %-16.2f %-16.2f %s\n", y.Year, y.TotalContributed, y.Earnings, y.Balance, realStr)
	}
	return ExitOK
}

func runToolRealReturn(args []string, streams IO) int {
	fs := flag.NewFlagSet("tools real-return", flag.ContinueOnError)
	fs.SetOutput(streams.Stderr)
	nominalStr := fs.String("nominal", "", "Nominal return (decimal, e.g. 0.45)")
	startStr := fs.String("start", "", "Start value (alternative to --nominal)")
	endStr := fs.String("end", "", "End value (alternative to --nominal)")
	benchStr := fs.String("benchmark", "", "Comma-separated label=rate pairs (e.g. inflation=0.30,usd=0.20)")
	format := fs.String("format", "table", "Output format: table or json")
	if err := fs.Parse(args); err != nil {
		return ExitUsageError
	}
	nomPtr, err := parseOptionalFloat(*nominalStr)
	if err != nil {
		fmt.Fprintf(streams.Stderr, "equilens tools real-return: invalid --nominal: %v\n", err)
		return ExitUsageError
	}
	startPtr, err := parseOptionalFloat(*startStr)
	if err != nil {
		fmt.Fprintf(streams.Stderr, "equilens tools real-return: invalid --start: %v\n", err)
		return ExitUsageError
	}
	endPtr, err := parseOptionalFloat(*endStr)
	if err != nil {
		fmt.Fprintf(streams.Stderr, "equilens tools real-return: invalid --end: %v\n", err)
		return ExitUsageError
	}
	benchmarks, err := parseBenchmarks(*benchStr)
	if err != nil {
		fmt.Fprintf(streams.Stderr, "equilens tools real-return: %v\n", err)
		return ExitUsageError
	}
	res, err := valuation.CalculateRealReturns(valuation.RealReturnInputs{
		NominalReturn: nomPtr,
		StartValue:    startPtr,
		EndValue:      endPtr,
		Benchmarks:    benchmarks,
	})
	if err != nil {
		fmt.Fprintf(streams.Stderr, "equilens tools real-return: %v\n", err)
		return ExitRuntimeError
	}
	if strings.EqualFold(strings.TrimSpace(*format), "json") {
		return writeJSONStdout(res, streams)
	}
	fmt.Fprintf(streams.Stdout, "Nominal Return: %.2f%%\n", res.NominalReturn*100)
	fmt.Fprintln(streams.Stdout, "\nBenchmark        Rate        Real Return  PP Index  Status")
	for _, r := range res.Results {
		fmt.Fprintf(streams.Stdout, "%-16s %-11.2f%% %-11.2f%% %-9.4f %s\n", r.Label, r.BenchmarkRate*100, r.RealReturn*100, r.PurchasingPowerIndex, r.Status)
	}
	return ExitOK
}

func runToolMultiples(args []string, streams IO) int {
	fs := flag.NewFlagSet("tools multiples", flag.ContinueOnError)
	fs.SetOutput(streams.Stderr)
	currency := fs.String("currency", "USD", "Currency code")
	ticker := fs.String("ticker", "", "Target ticker symbol")
	priceStr := fs.String("price", "", "Current share price")
	epsStr := fs.String("eps", "", "Earnings per share")
	bvpsStr := fs.String("bvps", "", "Book value per share")
	ebitdaStr := fs.String("ebitda", "", "EBITDA per share")
	netDebt := fs.Float64("net-debt", 0, "Net debt per share")
	pePeersStr := fs.String("pe-peers", "", "Comma-separated P/E peer multiples (e.g. 12,15,18 or A=12,B=15)")
	pbPeersStr := fs.String("pb-peers", "", "Comma-separated P/B peer multiples")
	evPeersStr := fs.String("ev-ebitda-peers", "", "Comma-separated EV/EBITDA peer multiples")
	format := fs.String("format", "table", "Output format: table or json")
	if err := fs.Parse(args); err != nil {
		return ExitUsageError
	}
	pricePtr, err := parseOptionalFloat(*priceStr)
	if err != nil {
		fmt.Fprintf(streams.Stderr, "equilens tools multiples: invalid --price: %v\n", err)
		return ExitUsageError
	}
	epsPtr, err := parseOptionalFloat(*epsStr)
	if err != nil {
		fmt.Fprintf(streams.Stderr, "equilens tools multiples: invalid --eps: %v\n", err)
		return ExitUsageError
	}
	bvpsPtr, err := parseOptionalFloat(*bvpsStr)
	if err != nil {
		fmt.Fprintf(streams.Stderr, "equilens tools multiples: invalid --bvps: %v\n", err)
		return ExitUsageError
	}
	ebitdaPtr, err := parseOptionalFloat(*ebitdaStr)
	if err != nil {
		fmt.Fprintf(streams.Stderr, "equilens tools multiples: invalid --ebitda: %v\n", err)
		return ExitUsageError
	}
	pePeers, err := parsePeerMultiples(*pePeersStr)
	if err != nil {
		fmt.Fprintf(streams.Stderr, "equilens tools multiples: invalid --pe-peers: %v\n", err)
		return ExitUsageError
	}
	pbPeers, err := parsePeerMultiples(*pbPeersStr)
	if err != nil {
		fmt.Fprintf(streams.Stderr, "equilens tools multiples: invalid --pb-peers: %v\n", err)
		return ExitUsageError
	}
	evPeers, err := parsePeerMultiples(*evPeersStr)
	if err != nil {
		fmt.Fprintf(streams.Stderr, "equilens tools multiples: invalid --ev-ebitda-peers: %v\n", err)
		return ExitUsageError
	}
	res, err := valuation.CalculateSimpleMultiples(valuation.SimpleMultiplesInputs{
		Currency:        fin.Currency(strings.ToUpper(strings.TrimSpace(*currency))),
		Ticker:          *ticker,
		CurrentPrice:    pricePtr,
		EPS:             epsPtr,
		BVPS:            bvpsPtr,
		EBITDAPerShare:  ebitdaPtr,
		NetDebtPerShare: *netDebt,
		PEPeers:         pePeers,
		PBPeers:         pbPeers,
		EVEBITDAPeers:   evPeers,
	})
	if err != nil {
		fmt.Fprintf(streams.Stderr, "equilens tools multiples: %v\n", err)
		return ExitRuntimeError
	}
	if strings.EqualFold(strings.TrimSpace(*format), "json") {
		return writeJSONStdout(res, streams)
	}
	fmt.Fprintf(streams.Stdout, "Multiples Comparison (%s %s)\n", res.Ticker, res.Currency)
	fmt.Fprintln(streams.Stdout, "\nMultiple             Status          Target   PeerMed  Implied   Diff%     Assessment")
	for _, r := range res.Rows {
		tStr, pStr, iStr, dStr := "-", "-", "-", "-"
		if r.TargetMultiple != nil {
			tStr = fmt.Sprintf("%.2f", *r.TargetMultiple)
		}
		if r.PeerMedian != nil {
			pStr = fmt.Sprintf("%.2f", *r.PeerMedian)
		}
		if r.ImpliedPerShare != nil {
			iStr = fmt.Sprintf("%.2f", *r.ImpliedPerShare)
		}
		if r.DiffPct != nil {
			dStr = fmt.Sprintf("%.1f%%", *r.DiffPct*100)
		}
		fmt.Fprintf(streams.Stdout, "%-20s %-15s %-8s %-8s %-9s %-9s %s\n", r.Label, r.Status, tStr, pStr, iStr, dStr, r.Assessment)
	}
	return ExitOK
}

func runToolDividendIncome(args []string, streams IO) int {
	fs := flag.NewFlagSet("tools dividend-income", flag.ContinueOnError)
	fs.SetOutput(streams.Stderr)
	currency := fs.String("currency", "USD", "Currency code")
	shares := fs.Float64("shares", 0, "Number of shares")
	price := fs.Float64("price", 0, "Current share price")
	dps := fs.Float64("dps", 0, "Annual dividend per share")
	growth := fs.Float64("growth", 0, "Annual dividend growth rate (decimal)")
	tax := fs.Float64("tax", 0, "Withholding tax rate (decimal in [0,1))")
	years := fs.Int("years", 5, "Projection years")
	reqReturnStr := fs.String("required-return", "", "Optional required return for Gordon DDM")
	format := fs.String("format", "table", "Output format: table or json")
	if err := fs.Parse(args); err != nil {
		return ExitUsageError
	}
	reqRetPtr, err := parseOptionalFloat(*reqReturnStr)
	if err != nil {
		fmt.Fprintf(streams.Stderr, "equilens tools dividend-income: invalid --required-return: %v\n", err)
		return ExitUsageError
	}
	res, err := valuation.CalculateDividendIncome(valuation.DividendIncomeInputs{
		Currency:         fin.Currency(strings.ToUpper(strings.TrimSpace(*currency))),
		Shares:           *shares,
		CurrentPrice:     *price,
		DividendPerShare: *dps,
		GrowthRate:       *growth,
		TaxRate:          *tax,
		Years:            *years,
		RequiredReturn:   reqRetPtr,
	})
	if err != nil {
		fmt.Fprintf(streams.Stderr, "equilens tools dividend-income: %v\n", err)
		return ExitRuntimeError
	}
	if strings.EqualFold(strings.TrimSpace(*format), "json") {
		return writeJSONStdout(res, streams)
	}
	fmt.Fprintf(streams.Stdout, "Dividend Income (%s, %.0f shares @ %.2f)\n", res.Currency, res.Shares, res.CurrentPrice)
	fmt.Fprintf(streams.Stdout, "  Gross Yield: %.2f%% | Net Yield: %.2f%%\n", res.DividendYield*100, res.NetDividendYield*100)
	fmt.Fprintf(streams.Stdout, "  Total Gross: %.2f | Total Net: %.2f\n", res.TotalGross, res.TotalNet)
	if res.DDMPerShare != nil {
		fmt.Fprintf(streams.Stdout, "  Gordon DDM Per Share: %.2f\n", *res.DDMPerShare)
	}
	fmt.Fprintln(streams.Stdout, "\nYear  DPS       Gross       Net         CumNet")
	for _, y := range res.Schedule {
		fmt.Fprintf(streams.Stdout, "%-5d %-9.4f %-11.2f %-11.2f %.2f\n", y.Year, y.DividendPerShare, y.GrossIncome, y.NetIncome, y.CumulativeNet)
	}
	return ExitOK
}

func runToolPnL(args []string, streams IO) int {
	fs := flag.NewFlagSet("tools pnl", flag.ContinueOnError)
	fs.SetOutput(streams.Stderr)
	currency := fs.String("currency", "USD", "Base currency code")
	lotsStr := fs.String("lots", "", "Comma-separated TICKER:QTY:BUY:CURRENT[:COMM] or JSON array of lots")
	filePath := fs.String("file", "", "Optional JSON file containing lots array")
	format := fs.String("format", "table", "Output format: table or json")
	if err := fs.Parse(args); err != nil {
		return ExitUsageError
	}
	cur := fin.Currency(strings.ToUpper(strings.TrimSpace(*currency)))
	var lots []portfolio.PnLLotInput
	var err error
	if strings.TrimSpace(*filePath) != "" {
		raw, rErr := os.ReadFile(*filePath)
		if rErr != nil {
			fmt.Fprintf(streams.Stderr, "equilens tools pnl: %v\n", rErr)
			return ExitRuntimeError
		}
		if err = json.Unmarshal(raw, &lots); err != nil {
			fmt.Fprintf(streams.Stderr, "equilens tools pnl: invalid JSON file: %v\n", err)
			return ExitUsageError
		}
		for i := range lots {
			if lots[i].Currency == "" {
				lots[i].Currency = cur
			}
		}
	} else {
		lots, err = parsePnLLots(*lotsStr, cur)
		if err != nil {
			fmt.Fprintf(streams.Stderr, "equilens tools pnl: %v\n", err)
			return ExitUsageError
		}
	}
	res, err := portfolio.CalculatePnL(cur, lots)
	if err != nil {
		fmt.Fprintf(streams.Stderr, "equilens tools pnl: %v\n", err)
		return ExitRuntimeError
	}
	if strings.EqualFold(strings.TrimSpace(*format), "json") {
		return writeJSONStdout(res, streams)
	}
	totalPct := "-"
	if res.TotalPnLPct != nil {
		totalPct = fmt.Sprintf("%.2f%%", *res.TotalPnLPct*100)
	}
	fmt.Fprintf(streams.Stdout, "Portfolio P&L (%s)\n  Total Cost: %.2f | Market Value: %.2f | Total P&L: %.2f (%s)\n",
		res.BaseCurrency, res.TotalCost, res.TotalMarketValue, res.TotalPnL, totalPct)
	fmt.Fprintln(streams.Stdout, "\nTicker    Qty      AvgCost    Cost        Price      MktVal      PnL         PnL%")
	for _, p := range res.Positions {
		pct := "-"
		if p.PnLPct != nil {
			pct = fmt.Sprintf("%.2f%%", *p.PnLPct*100)
		}
		fmt.Fprintf(streams.Stdout, "%-9s %-8.2f %-10.4f %-11.2f %-10.4f %-11.2f %-11.2f %s\n",
			p.Ticker, p.Quantity, p.AverageCost, p.TotalCost, p.CurrentPrice, p.MarketValue, p.PnL, pct)
	}
	return ExitOK
}

func runToolConcentration(args []string, streams IO) int {
	fs := flag.NewFlagSet("tools concentration", flag.ContinueOnError)
	fs.SetOutput(streams.Stderr)
	weightsStr := fs.String("weights", "", "Comma-separated TICKER=WEIGHT pairs (e.g. AAPL=0.45,MSFT=0.35,GOOG=0.20)")
	format := fs.String("format", "table", "Output format: table or json")
	if err := fs.Parse(args); err != nil {
		return ExitUsageError
	}
	positions, err := parseConcentrationWeights(*weightsStr)
	if err != nil {
		fmt.Fprintf(streams.Stderr, "equilens tools concentration: %v\n", err)
		return ExitUsageError
	}
	res, err := portfolio.AnalyzeConcentration(positions)
	if err != nil {
		fmt.Fprintf(streams.Stderr, "equilens tools concentration: %v\n", err)
		return ExitRuntimeError
	}
	if strings.EqualFold(strings.TrimSpace(*format), "json") {
		return writeJSONStdout(res, streams)
	}
	fmt.Fprintf(streams.Stdout, "Concentration Check (status: %s)\n", res.Status)
	fmt.Fprintf(streams.Stdout, "  Positions:        %d\n  Top Ticker:       %s (%.2f%%)\n  Top-3 Weight:     %.2f%%\n  20%% Drop Impact:  %.2f%%\n",
		res.PositionCount, res.TopTicker, res.MaxWeight*100, res.Top3Weight*100, res.Impact20PctDrop*100)
	for _, w := range res.Warnings {
		fmt.Fprintf(streams.Stdout, "  [warn] %s\n", w)
	}
	return ExitOK
}

func writeJSONStdout(v any, streams IO) int {
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		fmt.Fprintf(streams.Stderr, "equilens tools: json encode: %v\n", err)
		return ExitRuntimeError
	}
	fmt.Fprintln(streams.Stdout, string(b))
	return ExitOK
}

func parseOptionalFloat(s string) (*float64, error) {
	t := strings.TrimSpace(s)
	if t == "" {
		return nil, nil
	}
	v, err := strconv.ParseFloat(t, 64)
	if err != nil {
		return nil, err
	}
	return &v, nil
}

func parseBenchmarks(s string) ([]valuation.RealReturnBenchmark, error) {
	if strings.TrimSpace(s) == "" {
		return nil, fmt.Errorf("--benchmark is required (e.g. inflation=0.30,usd=0.20)")
	}
	var out []valuation.RealReturnBenchmark
	for _, part := range strings.Split(s, ",") {
		item := strings.TrimSpace(part)
		if item == "" {
			continue
		}
		eq := strings.IndexByte(item, '=')
		if eq <= 0 || eq == len(item)-1 {
			return nil, fmt.Errorf("invalid benchmark %q (expected label=rate)", item)
		}
		rate, err := strconv.ParseFloat(strings.TrimSpace(item[eq+1:]), 64)
		if err != nil {
			return nil, fmt.Errorf("invalid benchmark rate in %q: %w", item, err)
		}
		out = append(out, valuation.RealReturnBenchmark{
			Label: strings.TrimSpace(item[:eq]),
			Rate:  rate,
		})
	}
	return out, nil
}

func parsePeerMultiples(s string) ([]valuation.SimpleMultiplePeerInput, error) {
	if strings.TrimSpace(s) == "" {
		return nil, nil
	}
	var out []valuation.SimpleMultiplePeerInput
	for _, part := range strings.Split(s, ",") {
		item := strings.TrimSpace(part)
		if item == "" {
			continue
		}
		label := "peer"
		raw := item
		if eq := strings.IndexByte(item, '='); eq > 0 {
			label = strings.TrimSpace(item[:eq])
			raw = strings.TrimSpace(item[eq+1:])
		}
		v, err := strconv.ParseFloat(raw, 64)
		if err != nil {
			return nil, fmt.Errorf("invalid peer multiple %q: %w", item, err)
		}
		out = append(out, valuation.SimpleMultiplePeerInput{Label: label, Multiple: v})
	}
	return out, nil
}

func parsePnLLots(s string, cur fin.Currency) ([]portfolio.PnLLotInput, error) {
	trimmed := strings.TrimSpace(s)
	if trimmed == "" {
		return nil, fmt.Errorf("--lots or --file is required")
	}
	if strings.HasPrefix(trimmed, "[") {
		var lots []portfolio.PnLLotInput
		if err := json.Unmarshal([]byte(trimmed), &lots); err != nil {
			return nil, fmt.Errorf("invalid JSON --lots: %w", err)
		}
		for i := range lots {
			if lots[i].Currency == "" {
				lots[i].Currency = cur
			}
		}
		return lots, nil
	}
	var out []portfolio.PnLLotInput
	for _, part := range strings.Split(trimmed, ",") {
		item := strings.TrimSpace(part)
		if item == "" {
			continue
		}
		fields := strings.Split(item, ":")
		if len(fields) < 4 || len(fields) > 5 {
			return nil, fmt.Errorf("invalid lot %q (expected TICKER:QTY:BUY:CURRENT[:COMM])", item)
		}
		qty, err := strconv.ParseFloat(strings.TrimSpace(fields[1]), 64)
		if err != nil {
			return nil, fmt.Errorf("invalid quantity in %q: %w", item, err)
		}
		buy, err := strconv.ParseFloat(strings.TrimSpace(fields[2]), 64)
		if err != nil {
			return nil, fmt.Errorf("invalid buy price in %q: %w", item, err)
		}
		curr, err := strconv.ParseFloat(strings.TrimSpace(fields[3]), 64)
		if err != nil {
			return nil, fmt.Errorf("invalid current price in %q: %w", item, err)
		}
		comm := 0.0
		if len(fields) == 5 {
			comm, err = strconv.ParseFloat(strings.TrimSpace(fields[4]), 64)
			if err != nil {
				return nil, fmt.Errorf("invalid commission in %q: %w", item, err)
			}
		}
		out = append(out, portfolio.PnLLotInput{
			Ticker:       strings.TrimSpace(fields[0]),
			Currency:     cur,
			Quantity:     qty,
			BuyPrice:     buy,
			Commission:   comm,
			CurrentPrice: curr,
		})
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("no valid lots provided")
	}
	return out, nil
}

func parseConcentrationWeights(s string) ([]portfolio.ConcentrationPosition, error) {
	if strings.TrimSpace(s) == "" {
		return nil, fmt.Errorf("--weights is required (e.g. AAPL=0.45,MSFT=0.35,GOOG=0.20)")
	}
	var out []portfolio.ConcentrationPosition
	for _, part := range strings.Split(s, ",") {
		item := strings.TrimSpace(part)
		if item == "" {
			continue
		}
		eq := strings.IndexByte(item, '=')
		if eq <= 0 || eq == len(item)-1 {
			return nil, fmt.Errorf("invalid weight entry %q (expected TICKER=WEIGHT)", item)
		}
		w, err := strconv.ParseFloat(strings.TrimSpace(item[eq+1:]), 64)
		if err != nil {
			return nil, fmt.Errorf("invalid weight in %q: %w", item, err)
		}
		out = append(out, portfolio.ConcentrationPosition{
			Ticker: strings.TrimSpace(item[:eq]),
			Weight: w,
		})
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("no weights provided")
	}
	return out, nil
}
