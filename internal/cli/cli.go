// Copyright 2026 doguhanniltextra
// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/equilens/equilens/internal/report"
)

// Documented exit codes matching .agents/tasks/25-cli.md.
const (
	ExitOK             = 0
	ExitRuntimeError   = 1
	ExitUsageError     = 2
	ExitFileConflict   = 3
	ExitTimeout        = 124
	ExitSignalCanceled = 130
)

// BuildInfo supplies release metadata injected at link time.
type BuildInfo struct {
	Version   string
	Commit    string
	BuildDate string
}

// IO bundles standard streams for deterministic testing.
type IO struct {
	Stdout io.Writer
	Stderr io.Writer
}

type globalFlags struct {
	configPath string
	format     string
	outPath    string
	overwrite  bool
	seed       uint64
	seedSet    bool
	workers    int
	workersSet bool
	timeout    time.Duration
	verbose    bool
	failFast   bool
}

func (g *globalFlags) register(fs *flag.FlagSet) {
	fs.StringVar(&g.configPath, "config", "", "YAML configuration file path")
	fs.StringVar(&g.configPath, "c", "", "YAML configuration file path (shorthand)")
	fs.StringVar(&g.format, "format", "table", "Output format: table, json, csv, md, html")
	fs.StringVar(&g.format, "f", "table", "Output format (shorthand)")
	fs.StringVar(&g.outPath, "out", "", "Output file or directory path (default stdout)")
	fs.StringVar(&g.outPath, "o", "", "Output file or directory path (shorthand)")
	fs.BoolVar(&g.overwrite, "overwrite", false, "Allow overwriting an existing --out file")
	fs.Func("seed", "Override deterministic Monte Carlo master seed", func(s string) error {
		var v uint64
		if _, err := fmt.Sscanf(s, "%d", &v); err != nil {
			return fmt.Errorf("invalid seed %q: %w", s, err)
		}
		g.seed = v
		g.seedSet = true
		return nil
	})
	fs.Func("workers", "Override parallel worker limit (0 = GOMAXPROCS)", func(s string) error {
		var v int
		if _, err := fmt.Sscanf(s, "%d", &v); err != nil || v < 0 {
			return fmt.Errorf("invalid workers %q: must be >= 0", s)
		}
		g.workers = v
		g.workersSet = true
		return nil
	})
	fs.DurationVar(&g.timeout, "timeout", 0, "Execution timeout (e.g. 5s, 2m)")
	fs.BoolVar(&g.verbose, "verbose", false, "Write diagnostic details to stderr")
	fs.BoolVar(&g.verbose, "v", false, "Write diagnostic details to stderr (shorthand)")
	fs.BoolVar(&g.failFast, "fail-fast", false, "Cancel remaining batch items on first error")
}

// Run executes the CLI command specified by args and returns a documented exit code.
func Run(ctx context.Context, args []string, info BuildInfo, streams IO) int {
	if streams.Stdout == nil {
		streams.Stdout = os.Stdout
	}
	if streams.Stderr == nil {
		streams.Stderr = os.Stderr
	}
	if info.Version == "" {
		info.Version = "dev"
	}
	if info.Commit == "" {
		info.Commit = "unknown"
	}
	if info.BuildDate == "" {
		info.BuildDate = "unknown"
	}

	if len(args) == 0 || isHelpArg(args[0]) {
		printRootHelp(streams.Stdout)
		if len(args) == 0 {
			return ExitUsageError
		}
		return ExitOK
	}

	sigCtx, stop := signal.NotifyContext(ctx, os.Interrupt, syscall.SIGTERM)
	defer stop()

	cmd := args[0]
	rest := args[1:]
	switch cmd {
	case "version":
		return runVersion(rest, info, streams)
	case "value":
		return runValue(sigCtx, rest, info, streams)
	case "risk":
		return runRisk(sigCtx, rest, info, streams)
	case "data":
		return runData(sigCtx, rest, streams)
	case "explain":
		return runExplain(rest, streams)
	case "tools":
		return runTools(rest, streams)
	case "ui":
		return runUI(rest, info, streams)
	case "serve":
		return runServe(rest, info, streams)
	case "help":
		printRootHelp(streams.Stdout)
		return ExitOK
	default:
		fmt.Fprintf(streams.Stderr, "equilens: unknown command %q; run 'equilens --help'\n", cmd)
		return ExitUsageError
	}
}

func isHelpArg(s string) bool {
	return s == "-h" || s == "--help"
}

func printRootHelp(w io.Writer) {
	fmt.Fprintln(w, `Equilens — equity valuation and portfolio risk tools

Usage:
  equilens <command> [subcommand] [flags]

Commands:
  value           Run equity valuation from YAML config (DCF, football field, sensitivity, MC, batch)
  risk            Run portfolio risk analysis and dashboard
    var           Compute VaR and Expected Shortfall (historical, parametric, cornish_fisher, monte_carlo)
    backtest      Run out-of-sample rolling VaR backtest (Kupiec, Christoffersen, Basel zone)
    stress        Run historical replay, factor shocks (--factor), or bounded reverse stress (--reverse)
    drawdown      Compute underwater curve and deterministic top-N drawdown episodes
    ratios        Compute Sharpe, Sortino, Treynor, Calmar, tracking error, information ratio
    attribution   Compute Euler marginal/component volatility and parametric VaR attribution
    rebalance     Simulate drifting weights with transaction-cost rebalancing
  tools           Run quick standalone calculators (table or json output)
    compound        Monthly-compounded savings projection with optional real balance
    real-return     Fisher real return against one or more benchmark rates
    multiples       Quick P/E, P/B, EV/EBITDA comparison vs peer median
    dividend-income Dividend yield, gross/net schedule, optional Gordon DDM
    pnl             Multi-lot weighted-average cost and P&L summary
    concentration   Single-name and top-3 portfolio concentration check
  data validate   Validate CSV/JSON/XLSX market prices or fundamentals
  explain         Inspect a saved JSON report (trace, assumptions, warnings, hashes)
  ui              Start the local HTTP API and UI landing page (loopback only)
  serve           Start the configured HTTP API server
  version         Print build version information

Global flags (available on analysis commands):
  -c, --config string     YAML configuration file path
  -f, --format string     Output format: table, json, csv, md, html (default "table")
  -o, --out string        Output file or directory (default stdout)
      --overwrite         Allow overwriting an existing --out file
      --seed uint         Override Monte Carlo master seed
      --workers int       Override parallel worker limit (0 = GOMAXPROCS)
      --timeout duration  Execution timeout (e.g. 5s, 2m)
  -v, --verbose           Write diagnostics to stderr
      --fail-fast         Cancel remaining batch items on first error`)
}

func withTimeout(parent context.Context, d time.Duration) (context.Context, context.CancelFunc) {
	if d > 0 {
		return context.WithTimeout(parent, d)
	}
	return context.WithCancel(parent)
}

func errorExitCode(err error) int {
	switch {
	case errors.Is(err, context.DeadlineExceeded):
		return ExitTimeout
	case errors.Is(err, context.Canceled):
		return ExitSignalCanceled
	case errors.Is(err, errFileConflict):
		return ExitFileConflict
	default:
		return ExitRuntimeError
	}
}

var errFileConflict = errors.New("output file already exists (pass --overwrite to replace)")

func writeReportOutput(r *report.Report, g *globalFlags, defaultStem string, streams IO) int {
	format, err := report.ParseFormat(g.format)
	if err != nil {
		fmt.Fprintf(streams.Stderr, "equilens: %v\n", err)
		return ExitUsageError
	}
	payload, err := report.Render(r, format)
	if err != nil {
		fmt.Fprintf(streams.Stderr, "equilens: render error: %v\n", err)
		return ExitRuntimeError
	}

	if strings.TrimSpace(g.outPath) == "" {
		_, err = streams.Stdout.Write(payload)
		if err != nil {
			fmt.Fprintf(streams.Stderr, "equilens: write stdout: %v\n", err)
			return ExitRuntimeError
		}
		return ExitOK
	}

	target := g.outPath
	if fi, err := os.Stat(target); err == nil && fi.IsDir() {
		target = filepath.Join(target, fmt.Sprintf("%s.%s", defaultStem, format))
	} else if strings.HasSuffix(target, string(os.PathSeparator)) || strings.HasSuffix(target, "/") {
		if err := os.MkdirAll(target, 0o755); err != nil {
			fmt.Fprintf(streams.Stderr, "equilens: mkdir %s: %v\n", target, err)
			return ExitRuntimeError
		}
		target = filepath.Join(target, fmt.Sprintf("%s.%s", defaultStem, format))
	}

	if _, err := os.Stat(target); err == nil && !g.overwrite {
		fmt.Fprintf(streams.Stderr, "equilens: %s: %v\n", target, errFileConflict)
		return ExitFileConflict
	}

	if err := writeFileAtomic(target, payload); err != nil {
		fmt.Fprintf(streams.Stderr, "equilens: write %s: %v\n", target, err)
		return ExitRuntimeError
	}
	if g.verbose {
		fmt.Fprintf(streams.Stderr, "wrote %d bytes to %s\n", len(payload), target)
	}
	fmt.Fprintf(streams.Stdout, "%s\n", target)
	return ExitOK
}

func writeFileAtomic(path string, data []byte) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".equilens-*.tmp")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmpName)
		return err
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpName)
		return err
	}
	if err := os.Rename(tmpName, path); err != nil {
		_ = os.Remove(tmpName)
		return err
	}
	return nil
}

func sha256File(path string) (string, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:]), nil
}
