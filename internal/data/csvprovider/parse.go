// Copyright 2026 doguhanniltextra
// SPDX-License-Identifier: Apache-2.0

package csvprovider

import (
	"context"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
	"time"

	"github.com/equilens/equilens/internal/data"
	"github.com/equilens/equilens/internal/fin"
)

var requiredPriceCols = []string{"date", "open", "high", "low", "close", "adj_close", "volume"}

var requiredFundCols = []string{
	"ticker", "currency", "shares_out", "diluted_shares", "inflation",
	"fiscal_year", "start", "end", "period_type",
	"revenue", "ebitda", "ebit", "net_income", "d_and_a", "cap_ex", "change_nwc",
	"cash", "debt", "minority_interest", "preferred_equity", "book_value_equity",
	"dividends_per_share",
}

// ParsePricesCSV reads, validates, and sorts OHLCV price rows from a CSV reader.
func ParsePricesCSV(ctx context.Context, r io.Reader) (fin.PriceSeries, error) {
	cr := csv.NewReader(r)
	cr.ReuseRecord = true

	header, err := cr.Read()
	if err != nil {
		if errors.Is(err, io.EOF) {
			return nil, fmt.Errorf("%w: empty CSV", data.ErrInvalidData)
		}
		return nil, fmt.Errorf("%w: reading CSV header: %v", data.ErrInvalidData, err)
	}
	colIdx, err := mapHeader(header, requiredPriceCols)
	if err != nil {
		return nil, err
	}

	var points []fin.PricePoint
	rowNum := 1
	for {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		rec, err := cr.Read()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("%w: row %d: %v", data.ErrInvalidData, rowNum+1, err)
		}
		rowNum++
		pt, err := parsePriceRow(rec, colIdx)
		if err != nil {
			return nil, fmt.Errorf("row %d: %w", rowNum, err)
		}
		points = append(points, pt)
	}
	if len(points) == 0 {
		return nil, fmt.Errorf("%w: no price rows found", data.ErrInvalidData)
	}
	return buildPriceSeries(points)
}

func parsePriceRow(rec []string, colIdx map[string]int) (fin.PricePoint, error) {
	get := func(name string) string { return strings.TrimSpace(rec[colIdx[name]]) }

	openVal, err := parseFloatField("open", get("open"))
	if err != nil {
		return fin.PricePoint{}, err
	}
	highVal, err := parseFloatField("high", get("high"))
	if err != nil {
		return fin.PricePoint{}, err
	}
	lowVal, err := parseFloatField("low", get("low"))
	if err != nil {
		return fin.PricePoint{}, err
	}
	closeVal, err := parseFloatField("close", get("close"))
	if err != nil {
		return fin.PricePoint{}, err
	}
	adjVal, err := parseFloatField("adj_close", get("adj_close"))
	if err != nil {
		return fin.PricePoint{}, err
	}
	volVal, err := parseFloatField("volume", get("volume"))
	if err != nil {
		return fin.PricePoint{}, err
	}

	return fin.PricePoint{
		Date:     fin.Date(get("date")),
		Open:     openVal,
		High:     highVal,
		Low:      lowVal,
		Close:    closeVal,
		AdjClose: adjVal,
		Volume:   volVal,
	}, nil
}

// ParsePricesJSON reads, validates, and sorts OHLCV price points from a JSON array.
func ParsePricesJSON(ctx context.Context, r io.Reader) (fin.PriceSeries, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	var points []fin.PricePoint
	dec := json.NewDecoder(r)
	dec.DisallowUnknownFields()
	if err := dec.Decode(&points); err != nil {
		return nil, fmt.Errorf("%w: invalid JSON prices: %v", data.ErrInvalidData, err)
	}
	if len(points) == 0 {
		return nil, fmt.Errorf("%w: no price points found", data.ErrInvalidData)
	}
	return buildPriceSeries(points)
}

func buildPriceSeries(points []fin.PricePoint) (fin.PriceSeries, error) {
	series, err := fin.NewPriceSeries(points)
	if err != nil {
		if strings.Contains(err.Error(), "duplicate") {
			return nil, fmt.Errorf("%w: %v", data.ErrDuplicateRecord, err)
		}
		return nil, fmt.Errorf("%w: %v", data.ErrInvalidData, err)
	}
	return series, nil
}

// ParseFundamentalsJSON reads, normalizes, and validates a fin.Fundamentals JSON document.
func ParseFundamentalsJSON(ctx context.Context, r io.Reader) (*fin.Fundamentals, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	var raw fin.Fundamentals
	dec := json.NewDecoder(r)
	dec.DisallowUnknownFields()
	if err := dec.Decode(&raw); err != nil {
		return nil, fmt.Errorf("%w: invalid JSON fundamentals: %v", data.ErrInvalidData, err)
	}
	return normalizeFundamentals(raw)
}

// ParseFundamentalsCSV reads, normalizes, and validates fundamentals rows from a CSV reader.
func ParseFundamentalsCSV(ctx context.Context, r io.Reader) (*fin.Fundamentals, error) {
	cr := csv.NewReader(r)
	cr.ReuseRecord = true

	header, err := cr.Read()
	if err != nil {
		if errors.Is(err, io.EOF) {
			return nil, fmt.Errorf("%w: empty CSV", data.ErrInvalidData)
		}
		return nil, fmt.Errorf("%w: reading CSV header: %v", data.ErrInvalidData, err)
	}
	colIdx, err := mapHeader(header, requiredFundCols)
	if err != nil {
		return nil, err
	}

	var fund fin.Fundamentals
	hasHeaderMeta := false
	rowNum := 1
	for {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		rec, err := cr.Read()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("%w: row %d: %v", data.ErrInvalidData, rowNum+1, err)
		}
		rowNum++
		get := func(name string) string { return strings.TrimSpace(rec[colIdx[name]]) }

		ticker := get("ticker")
		currency := fin.Currency(get("currency"))
		inflation := fin.InflationBasis(get("inflation"))
		sharesOut, err := parseFloatField("shares_out", get("shares_out"))
		if err != nil {
			return nil, fmt.Errorf("row %d: %w", rowNum, err)
		}
		diluted, err := parseFloatField("diluted_shares", get("diluted_shares"))
		if err != nil {
			return nil, fmt.Errorf("row %d: %w", rowNum, err)
		}

		if !hasHeaderMeta {
			fund.Ticker = ticker
			fund.Currency = currency
			fund.Inflation = inflation
			fund.SharesOut = sharesOut
			fund.DilutedShares = diluted
			hasHeaderMeta = true
		} else if !strings.EqualFold(fund.Ticker, ticker) || fund.Currency != currency || fund.Inflation != inflation {
			return nil, fmt.Errorf("%w: row %d has inconsistent ticker/currency/inflation metadata", data.ErrInvalidData, rowNum)
		}

		fy, err := strconv.Atoi(get("fiscal_year"))
		if err != nil {
			return nil, fmt.Errorf("%w: row %d fiscal_year: %v", data.ErrInvalidData, rowNum, err)
		}
		start, err := parseTimestamp(get("start"))
		if err != nil {
			return nil, fmt.Errorf("%w: row %d start: %v", data.ErrInvalidData, rowNum, err)
		}
		end, err := parseTimestamp(get("end"))
		if err != nil {
			return nil, fmt.Errorf("%w: row %d end: %v", data.ErrInvalidData, rowNum, err)
		}

		fp := fin.FinancialPeriod{
			FiscalYear: fy,
			Period:     fin.Period{Start: start, End: end, Kind: get("period_type")},
			PeriodType: fin.PeriodType(get("period_type")),
		}
		floatTargets := []struct {
			col string
			dst *float64
		}{
			{"revenue", &fp.Revenue},
			{"ebitda", &fp.EBITDA},
			{"ebit", &fp.EBIT},
			{"net_income", &fp.NetIncome},
			{"d_and_a", &fp.DandA},
			{"cap_ex", &fp.CapEx},
			{"change_nwc", &fp.ChangeNWC},
			{"cash", &fp.Cash},
			{"debt", &fp.Debt},
			{"minority_interest", &fp.MinorityInterest},
			{"preferred_equity", &fp.PreferredEquity},
			{"book_value_equity", &fp.BookValueEquity},
			{"dividends_per_share", &fp.DividendsPerShare},
		}
		for _, ft := range floatTargets {
			val, err := parseFloatField(ft.col, get(ft.col))
			if err != nil {
				return nil, fmt.Errorf("row %d: %w", rowNum, err)
			}
			*ft.dst = val
		}
		fund.Periods = append(fund.Periods, fp)
	}
	if !hasHeaderMeta || len(fund.Periods) == 0 {
		return nil, fmt.Errorf("%w: no fundamentals rows found", data.ErrInvalidData)
	}
	return normalizeFundamentals(fund)
}

func normalizeFundamentals(raw fin.Fundamentals) (*fin.Fundamentals, error) {
	norm, err := raw.Normalize()
	if err != nil {
		if strings.Contains(err.Error(), "duplicate") {
			return nil, fmt.Errorf("%w: %v", data.ErrDuplicateRecord, err)
		}
		return nil, fmt.Errorf("%w: %v", data.ErrInvalidData, err)
	}
	return &norm, nil
}

func mapHeader(header []string, required []string) (map[string]int, error) {
	idx := make(map[string]int, len(header))
	for i, col := range header {
		norm := strings.ToLower(strings.TrimSpace(col))
		if norm == "" {
			continue
		}
		if _, exists := idx[norm]; exists {
			return nil, fmt.Errorf("%w: duplicate CSV column %q", data.ErrInvalidData, norm)
		}
		idx[norm] = i
	}
	missing := make([]string, 0)
	for _, req := range required {
		if _, ok := idx[req]; !ok {
			missing = append(missing, req)
		}
	}
	if len(missing) > 0 {
		return nil, fmt.Errorf("%w: missing required CSV columns: %s", data.ErrInvalidData, strings.Join(missing, ", "))
	}
	return idx, nil
}

func parseFloatField(name, raw string) (float64, error) {
	v, err := strconv.ParseFloat(raw, 64)
	if err != nil {
		return 0, fmt.Errorf("%w: invalid %s %q", data.ErrInvalidData, name, raw)
	}
	return v, nil
}

func parseTimestamp(raw string) (time.Time, error) {
	if t, err := time.Parse(time.RFC3339, raw); err == nil {
		return t, nil
	}
	if t, err := time.Parse("2006-01-02", raw); err == nil {
		return t.UTC(), nil
	}
	return time.Time{}, fmt.Errorf("expected RFC3339 or YYYY-MM-DD, got %q", raw)
}
