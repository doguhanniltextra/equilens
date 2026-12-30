// Copyright 2026 doguhanniltextra
// SPDX-License-Identifier: Apache-2.0

package csvprovider

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/equilens/equilens/internal/data"
	"github.com/equilens/equilens/internal/fin"
)

// Config maps tickers and benchmark symbols to local CSV or JSON file paths.
// Optional BaseDir enables convention-based lookup when explicit map entries
// are omitted.
type Config struct {
	PricesFiles       map[string]string
	BenchmarkFiles    map[string]string
	FundamentalsFiles map[string]string
	BaseDir           string
}

// Provider is an offline data.DataProvider backed by local CSV and JSON files.
type Provider struct {
	prices       map[string]string
	benchmarks   map[string]string
	fundamentals map[string]string
	baseDir      string
}

// New constructs a Provider with normalized, caller-isolated path maps.
func New(cfg Config) *Provider {
	return &Provider{
		prices:       normalizeMap(cfg.PricesFiles),
		benchmarks:   normalizeMap(cfg.BenchmarkFiles),
		fundamentals: normalizeMap(cfg.FundamentalsFiles),
		baseDir:      strings.TrimSpace(cfg.BaseDir),
	}
}

func normalizeMap(in map[string]string) map[string]string {
	out := make(map[string]string, len(in))
	for k, v := range in {
		key := strings.ToUpper(strings.TrimSpace(k))
		if key != "" && strings.TrimSpace(v) != "" {
			out[key] = strings.TrimSpace(v)
		}
	}
	return out
}

// Prices reads, validates, sorts, and date-filters price points for ticker.
func (p *Provider) Prices(ctx context.Context, ticker string, from, to time.Time) ([]fin.PricePoint, error) {
	return p.loadSeries(ctx, p.prices, ticker, "prices", from, to)
}

// Benchmark reads, validates, sorts, and date-filters price points for symbol.
func (p *Provider) Benchmark(ctx context.Context, symbol string, from, to time.Time) ([]fin.PricePoint, error) {
	return p.loadSeries(ctx, p.benchmarks, symbol, "benchmark", from, to)
}

func (p *Provider) loadSeries(ctx context.Context, explicit map[string]string, key, kind string, from, to time.Time) ([]fin.PricePoint, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if !from.IsZero() && !to.IsZero() && from.After(to) {
		return nil, fmt.Errorf("%w: from %s is after to %s", data.ErrInvalidDateRange, from.Format(time.RFC3339), to.Format(time.RFC3339))
	}
	normKey := strings.ToUpper(strings.TrimSpace(key))
	if normKey == "" {
		return nil, fmt.Errorf("%w: empty ticker/symbol", data.ErrInvalidData)
	}

	path, ok := p.resolvePath(explicit, normKey, kind)
	if !ok {
		return nil, fmt.Errorf("%w: no %s file configured for %q", data.ErrNotFound, kind, key)
	}

	f, err := os.Open(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, fmt.Errorf("%w: %s", data.ErrNotFound, path)
		}
		return nil, fmt.Errorf("open %s: %w", path, err)
	}
	defer f.Close()

	var series fin.PriceSeries
	switch strings.ToLower(filepath.Ext(path)) {
	case ".json":
		series, err = ParsePricesJSON(ctx, f)
	case ".csv":
		series, err = ParsePricesCSV(ctx, f)
	default:
		return nil, fmt.Errorf("%w: unsupported price file extension %q", data.ErrInvalidData, filepath.Ext(path))
	}
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}

	return filterPriceRange(series, from, to), nil
}

// Fundamentals reads, normalizes, and validates fundamentals for ticker.
func (p *Provider) Fundamentals(ctx context.Context, ticker string) (*fin.Fundamentals, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	normKey := strings.ToUpper(strings.TrimSpace(ticker))
	if normKey == "" {
		return nil, fmt.Errorf("%w: empty ticker", data.ErrInvalidData)
	}

	path, ok := p.resolvePath(p.fundamentals, normKey, "fundamentals")
	if !ok {
		return nil, fmt.Errorf("%w: no fundamentals file configured for %q", data.ErrNotFound, ticker)
	}

	f, err := os.Open(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, fmt.Errorf("%w: %s", data.ErrNotFound, path)
		}
		return nil, fmt.Errorf("open %s: %w", path, err)
	}
	defer f.Close()

	var fund *fin.Fundamentals
	switch strings.ToLower(filepath.Ext(path)) {
	case ".json":
		fund, err = ParseFundamentalsJSON(ctx, f)
	case ".csv":
		fund, err = ParseFundamentalsCSV(ctx, f)
	default:
		return nil, fmt.Errorf("%w: unsupported fundamentals extension %q", data.ErrInvalidData, filepath.Ext(path))
	}
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	if !strings.EqualFold(strings.TrimSpace(fund.Ticker), normKey) {
		return nil, fmt.Errorf("%w: fundamentals ticker %q does not match requested %q", data.ErrInvalidData, fund.Ticker, ticker)
	}
	return fund, nil
}

func (p *Provider) resolvePath(explicit map[string]string, normKey, kind string) (string, bool) {
	if path, ok := explicit[normKey]; ok {
		return path, true
	}
	if p.baseDir == "" {
		return "", false
	}
	lower := strings.ToLower(normKey)
	candidates := []string{
		filepath.Join(p.baseDir, fmt.Sprintf("%s_%s.csv", lower, kind)),
		filepath.Join(p.baseDir, fmt.Sprintf("%s_%s.json", lower, kind)),
		filepath.Join(p.baseDir, fmt.Sprintf("%s.json", lower)),
		filepath.Join(p.baseDir, fmt.Sprintf("%s.csv", lower)),
	}
	for _, c := range candidates {
		if _, err := os.Stat(c); err == nil {
			return c, true
		}
	}
	return "", false
}

func filterPriceRange(series fin.PriceSeries, from, to time.Time) []fin.PricePoint {
	if from.IsZero() && to.IsZero() {
		return append([]fin.PricePoint(nil), series...)
	}
	var fromDate, toDate fin.Date
	if !from.IsZero() {
		fromDate = fin.Date(from.UTC().Format("2006-01-02"))
	}
	if !to.IsZero() {
		toDate = fin.Date(to.UTC().Format("2006-01-02"))
	}
	out := make([]fin.PricePoint, 0, len(series))
	for _, pt := range series {
		if fromDate != "" && pt.Date < fromDate {
			continue
		}
		if toDate != "" && pt.Date > toDate {
			continue
		}
		out = append(out, pt)
	}
	return out
}
