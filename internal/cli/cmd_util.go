// Copyright 2026 doguhanniltextra
// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"time"

	"github.com/equilens/equilens/internal/api"
	"github.com/equilens/equilens/internal/config"
	"github.com/equilens/equilens/internal/data/csvprovider"
	"github.com/equilens/equilens/internal/data/validate"
	"github.com/equilens/equilens/internal/data/xlsx"
	"github.com/equilens/equilens/internal/report"
)

func runVersion(args []string, info BuildInfo, streams IO) int {
	fs := flag.NewFlagSet("version", flag.ContinueOnError)
	fs.SetOutput(streams.Stderr)
	format := fs.String("format", "text", "Output format: text or json")
	if err := fs.Parse(args); err != nil {
		return ExitUsageError
	}
	switch strings.ToLower(strings.TrimSpace(*format)) {
	case "json":
		payload := map[string]string{
			"version":    info.Version,
			"commit":     info.Commit,
			"build_date": info.BuildDate,
			"go_version": runtime.Version(),
			"os":         runtime.GOOS,
			"arch":       runtime.GOARCH,
		}
		b, _ := json.MarshalIndent(payload, "", "  ")
		fmt.Fprintln(streams.Stdout, string(b))
	case "text", "table":
		fmt.Fprintf(streams.Stdout, "equilens %s (commit %s, built %s, %s %s/%s)\n",
			info.Version, info.Commit, info.BuildDate, runtime.Version(), runtime.GOOS, runtime.GOARCH)
	default:
		fmt.Fprintf(streams.Stderr, "equilens version: unsupported format %q (use text or json)\n", *format)
		return ExitUsageError
	}
	return ExitOK
}

func runData(ctx context.Context, args []string, streams IO) int {
	if len(args) == 0 || isHelpArg(args[0]) {
		fmt.Fprintln(streams.Stdout, "Usage: equilens data validate --provider {csv,json,xlsx} --path <file> [--kind {prices,fundamentals}] [--calendar {weekdays,skip_gap_check}] [--strict] [--format {table,json}]")
		if len(args) == 0 {
			return ExitUsageError
		}
		return ExitOK
	}
	if args[0] != "validate" {
		fmt.Fprintf(streams.Stderr, "equilens data: unknown subcommand %q (expected 'validate')\n", args[0])
		return ExitUsageError
	}

	fs := flag.NewFlagSet("data validate", flag.ContinueOnError)
	fs.SetOutput(streams.Stderr)
	provider := fs.String("provider", "csv", "Data format: csv, json, or xlsx")
	path := fs.String("path", "", "Path to market price or fundamental file")
	kind := fs.String("kind", "prices", "Dataset kind: prices or fundamentals")
	calendar := fs.String("calendar", "weekdays", "Gap policy: weekdays or skip_gap_check")
	strict := fs.Bool("strict", false, "Fail with exit code 1 on warnings too")
	format := fs.String("format", "table", "Output format: table or json")
	if err := fs.Parse(args[1:]); err != nil {
		return ExitUsageError
	}
	if strings.TrimSpace(*path) == "" {
		fmt.Fprintln(streams.Stderr, "equilens data validate: --path is required")
		return ExitUsageError
	}

	f, err := os.Open(*path)
	if err != nil {
		fmt.Fprintf(streams.Stderr, "equilens data validate: %v\n", err)
		return ExitRuntimeError
	}
	defer f.Close()

	cfg := validate.DefaultConfig()
	switch strings.ToLower(strings.TrimSpace(*calendar)) {
	case "weekdays":
		cfg.PriceGaps.Calendar.Policy = validate.CalendarWeekdays
	case "skip_gap_check":
		cfg.PriceGaps.Calendar.Policy = validate.CalendarSkipGapCheck
	default:
		fmt.Fprintf(streams.Stderr, "equilens data validate: unknown calendar %q\n", *calendar)
		return ExitUsageError
	}

	var res validate.ValidationResult
	prov := strings.ToLower(strings.TrimSpace(*provider))
	if prov == "" || (prov == "csv" && strings.EqualFold(filepath.Ext(*path), ".xlsx")) {
		prov = "xlsx"
	}
	dsKind := strings.ToLower(strings.TrimSpace(*kind))
	readXLSXAsCSV := func() (io.Reader, error) {
		raw, err := io.ReadAll(f)
		if err != nil {
			return nil, err
		}
		csvBytes, err := xlsx.ReadFirstSheet(raw)
		if err != nil {
			return nil, err
		}
		return bytes.NewReader(csvBytes), nil
	}
	switch dsKind {
	case "prices":
		switch prov {
		case "csv":
			series, err := csvprovider.ParsePricesCSV(ctx, f)
			if err != nil {
				fmt.Fprintf(streams.Stderr, "equilens data validate: %v\n", err)
				return ExitRuntimeError
			}
			res = validate.ValidatePrices(filepath.Base(*path), series, cfg)
		case "xlsx":
			r, err := readXLSXAsCSV()
			if err != nil {
				fmt.Fprintf(streams.Stderr, "equilens data validate: %v\n", err)
				return ExitRuntimeError
			}
			series, err := csvprovider.ParsePricesCSV(ctx, r)
			if err != nil {
				fmt.Fprintf(streams.Stderr, "equilens data validate: %v\n", err)
				return ExitRuntimeError
			}
			res = validate.ValidatePrices(filepath.Base(*path), series, cfg)
		case "json":
			series, err := csvprovider.ParsePricesJSON(ctx, f)
			if err != nil {
				fmt.Fprintf(streams.Stderr, "equilens data validate: %v\n", err)
				return ExitRuntimeError
			}
			res = validate.ValidatePrices(filepath.Base(*path), series, cfg)
		default:
			fmt.Fprintf(streams.Stderr, "equilens data validate: unknown provider %q (use csv, json, or xlsx)\n", *provider)
			return ExitUsageError
		}
	case "fundamentals":
		switch prov {
		case "json":
			fund, err := csvprovider.ParseFundamentalsJSON(ctx, f)
			if err != nil {
				fmt.Fprintf(streams.Stderr, "equilens data validate: %v\n", err)
				return ExitRuntimeError
			}
			res = validate.ValidateFundamentals(filepath.Base(*path), *fund, cfg)
		case "csv":
			fund, err := csvprovider.ParseFundamentalsCSV(ctx, f)
			if err != nil {
				fmt.Fprintf(streams.Stderr, "equilens data validate: %v\n", err)
				return ExitRuntimeError
			}
			res = validate.ValidateFundamentals(filepath.Base(*path), *fund, cfg)
		case "xlsx":
			r, err := readXLSXAsCSV()
			if err != nil {
				fmt.Fprintf(streams.Stderr, "equilens data validate: %v\n", err)
				return ExitRuntimeError
			}
			fund, err := csvprovider.ParseFundamentalsCSV(ctx, r)
			if err != nil {
				fmt.Fprintf(streams.Stderr, "equilens data validate: %v\n", err)
				return ExitRuntimeError
			}
			res = validate.ValidateFundamentals(filepath.Base(*path), *fund, cfg)
		default:
			fmt.Fprintf(streams.Stderr, "equilens data validate: unknown provider %q (use csv, json, or xlsx)\n", *provider)
			return ExitUsageError
		}
	default:
		fmt.Fprintf(streams.Stderr, "equilens data validate: unknown kind %q (use prices or fundamentals)\n", *kind)
		return ExitUsageError
	}

	if strings.ToLower(strings.TrimSpace(*format)) == "json" {
		b, _ := json.MarshalIndent(res, "", "  ")
		fmt.Fprintln(streams.Stdout, string(b))
	} else {
		fmt.Fprintf(streams.Stdout, "Source: %s | Issues: %d (errors=%d, warnings=%d)\n",
			*path, len(res.Issues), countSeverity(res, "error"), countSeverity(res, "warn"))
		for _, iss := range res.Issues {
			fmt.Fprintf(streams.Stdout, "  [%s] %s (%s): %s\n", iss.Severity, iss.Code, iss.Field, iss.Message)
		}
	}

	if res.HasErrors() || (*strict && len(res.Issues) > 0) {
		return ExitRuntimeError
	}
	return ExitOK
}

func countSeverity(res validate.ValidationResult, sev string) int {
	c := 0
	for _, iss := range res.Issues {
		if string(iss.Severity) == sev {
			c++
		}
	}
	return c
}

func runExplain(args []string, streams IO) int {
	fs := flag.NewFlagSet("explain", flag.ContinueOnError)
	fs.SetOutput(streams.Stderr)
	runPath := fs.String("run", "", "Saved JSON report file path")
	section := fs.String("section", "all", "Section: all, trace, assumptions, warnings, reproducibility")
	verifyHash := fs.Bool("verify-hash", false, "Compute and print canonical JSON SHA-256 hash")
	if err := fs.Parse(args); err != nil {
		return ExitUsageError
	}
	if strings.TrimSpace(*runPath) == "" {
		fmt.Fprintln(streams.Stderr, "equilens explain: --run is required")
		return ExitUsageError
	}
	raw, err := os.ReadFile(*runPath)
	if err != nil {
		fmt.Fprintf(streams.Stderr, "equilens explain: %v\n", err)
		return ExitRuntimeError
	}
	var rep report.Report
	if err := json.Unmarshal(raw, &rep); err != nil {
		fmt.Fprintf(streams.Stderr, "equilens explain: invalid report JSON: %v\n", err)
		return ExitRuntimeError
	}

	sec := strings.ToLower(strings.TrimSpace(*section))
	fmt.Fprintf(streams.Stdout, "Report: %s (schema %s)\n", rep.Metadata.Title, rep.SchemaVersion)

	if sec == "all" || sec == "reproducibility" {
		fmt.Fprintf(streams.Stdout, "\n[Reproducibility]\n  version=%s seed=%d workers=%d config_hash=%s\n",
			rep.Metadata.SoftwareVersion, rep.Metadata.Seed, rep.Metadata.Workers, rep.Metadata.ConfigHash)
		for _, dh := range rep.Metadata.SortedDataHashes() {
			fmt.Fprintf(streams.Stdout, "  data_hash[%s]=%s\n", dh[0], dh[1])
		}
	}
	if sec == "all" || sec == "assumptions" {
		fmt.Fprintf(streams.Stdout, "\n[Assumptions] (%d)\n", len(rep.Assumptions))
		for _, a := range rep.Assumptions {
			fmt.Fprintf(streams.Stdout, "  - %s = %s %s (source: %s)\n", a.Name, a.Value, a.Unit, a.Source)
		}
	}
	if sec == "all" || sec == "warnings" {
		fmt.Fprintf(streams.Stdout, "\n[Warnings] (%d)\n", len(rep.Warnings))
		for _, w := range rep.Warnings {
			fmt.Fprintf(streams.Stdout, "  - [%s] %s: %s\n", w.Severity, w.Code, w.Message)
		}
	}
	if sec == "all" || sec == "trace" {
		fmt.Fprintf(streams.Stdout, "\n[Calculation Trace] (%d steps)\n", len(rep.Trace))
		for i, tr := range rep.Trace {
			fmt.Fprintf(streams.Stdout, "  %d. %s = %g %s  [%s]\n", i+1, tr.Name, tr.Value, tr.Unit, tr.Formula)
		}
	}
	if *verifyHash {
		h, err := rep.JSONHash()
		if err != nil {
			fmt.Fprintf(streams.Stderr, "equilens explain: hash error: %v\n", err)
			return ExitRuntimeError
		}
		fmt.Fprintf(streams.Stdout, "\nCanonical JSON SHA-256: %s\n", h)
	}
	return ExitOK
}

func runUI(args []string, info BuildInfo, streams IO) int {
	fs := flag.NewFlagSet("ui", flag.ContinueOnError)
	fs.SetOutput(streams.Stderr)
	addr := fs.String("addr", "127.0.0.1:8080", "Loopback bind address for local Web UI")
	noOpen := fs.Bool("no-open", false, "Do not automatically open the browser")
	if err := fs.Parse(args); err != nil {
		return ExitUsageError
	}
	if !config.IsLoopbackAddr(*addr) {
		fmt.Fprintf(streams.Stderr, "equilens ui: refusing non-loopback address %q; local UI mode has auth disabled and must bind to loopback (e.g. 127.0.0.1:8080)\n", *addr)
		return ExitUsageError
	}
	cfg := config.DefaultServerConfig().Server
	cfg.Addr = *addr
	cfg.ServeUI = true
	srv, err := api.New(api.Options{Config: cfg, SoftwareVersion: info.Version})
	if err != nil {
		fmt.Fprintf(streams.Stderr, "equilens ui: %v\n", err)
		return ExitRuntimeError
	}
	url := "http://" + *addr
	fmt.Fprintf(streams.Stderr, "equilens ui: serving at %s\n", url)
	if !*noOpen {
		go openBrowser(url, streams)
	}
	return serveHTTP(srv, 30*time.Second, streams)
}

func openBrowser(url string, streams IO) {
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "darwin":
		cmd = exec.Command("open", url)
	case "windows":
		cmd = exec.Command("rundll32", "url.dll,FileProtocolHandler", url)
	default:
		cmd = exec.Command("xdg-open", url)
	}
	if err := cmd.Run(); err != nil {
		fmt.Fprintf(streams.Stderr, "equilens ui: could not open browser: %v\nOpen %s manually.\n", err, url)
	}
}

func runServe(args []string, info BuildInfo, streams IO) int {
	fs := flag.NewFlagSet("serve", flag.ContinueOnError)
	fs.SetOutput(streams.Stderr)
	cfgPath := fs.String("config", "", "Server YAML configuration path")
	addr := fs.String("addr", "", "Bind address override")
	readTimeout := fs.Duration("read-timeout", 30*time.Second, "Maximum request read duration")
	writeTimeout := fs.Duration("write-timeout", 60*time.Second, "Maximum response write duration")
	shutdownTimeout := fs.Duration("shutdown-timeout", 30*time.Second, "Graceful shutdown deadline")
	if err := fs.Parse(args); err != nil {
		return ExitUsageError
	}
	scfg := config.DefaultServerConfig()
	if *cfgPath != "" {
		loaded, err := config.LoadServer(*cfgPath)
		if err != nil {
			fmt.Fprintf(streams.Stderr, "equilens serve: %v\n", err)
			return ExitUsageError
		}
		scfg = loaded
	}
	bind := scfg.Server.Addr
	if *addr != "" {
		bind = *addr
	}
	if scfg.Server.Auth.Mode == config.AuthModeNone && !config.IsLoopbackAddr(bind) {
		fmt.Fprintf(streams.Stderr, "equilens serve: auth.mode=none without API keys is forbidden on non-loopback address %q\n", bind)
		return ExitUsageError
	}
	scfg.Server.Addr = bind
	srv, err := api.New(api.Options{Config: scfg.Server, SoftwareVersion: info.Version, ReadTimeout: *readTimeout, WriteTimeout: *writeTimeout, ShutdownTimeout: *shutdownTimeout})
	if err != nil {
		fmt.Fprintf(streams.Stderr, "equilens serve: %v\n", err)
		return ExitUsageError
	}
	fmt.Fprintf(streams.Stderr, "equilens serve: listening on %s\n", bind)
	return serveHTTP(srv, *shutdownTimeout, streams)
}

func serveHTTP(srv *api.Server, shutdownTimeout time.Duration, streams IO) int {
	errCh := make(chan error, 1)
	go func() { errCh <- srv.ListenAndServe() }()
	sigCtx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	select {
	case <-sigCtx.Done():
		ctx, cancel := context.WithTimeout(context.Background(), shutdownTimeout)
		defer cancel()
		if err := srv.Shutdown(ctx); err != nil {
			fmt.Fprintf(streams.Stderr, "equilens serve: shutdown: %v\n", err)
			return ExitRuntimeError
		}
		return ExitOK
	case err := <-errCh:
		if err != nil && !errors.Is(err, http.ErrServerClosed) {
			fmt.Fprintf(streams.Stderr, "equilens serve: %v\n", err)
			return ExitRuntimeError
		}
		return ExitOK
	}
}
