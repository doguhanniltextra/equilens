// Copyright 2026 doguhanniltextra
// SPDX-License-Identifier: Apache-2.0

package risk

import (
	"fmt"
	"math"
	"sort"

	"github.com/equilens/equilens/internal/fin"
)

// ReturnKind selects between simple and continuously compounded (log) returns.
type ReturnKind string

const (
	// ReturnSimple computes r_t = P_t / P_{t-1} - 1.
	ReturnSimple ReturnKind = "simple"
	// ReturnLog computes r_t = ln(P_t / P_{t-1}).
	ReturnLog ReturnKind = "log"
)

// Validate checks that k is a supported return kind.
func (k ReturnKind) Validate() error {
	switch k {
	case ReturnSimple, ReturnLog:
		return nil
	default:
		return fmt.Errorf("%w: unknown return kind %q", ErrInvalidInput, k)
	}
}

// ReturnPoint is one dated return observation. Date is the period end date t
// corresponding to the return from t-1 to t.
type ReturnPoint struct {
	Date  fin.Date `json:"date" yaml:"date"`
	Value float64  `json:"value" yaml:"value"`
}

// ReturnSeries is an ordered sequence of return observations with diagnostics.
type ReturnSeries struct {
	Kind     ReturnKind    `json:"kind" yaml:"kind"`
	Points   []ReturnPoint `json:"points" yaml:"points"`
	Warnings []fin.Warning `json:"warnings,omitempty" yaml:"warnings,omitempty"`
}

// Values returns a fresh slice of return values in chronological order.
func (s ReturnSeries) Values() []float64 {
	out := make([]float64, len(s.Points))
	for i, p := range s.Points {
		out[i] = p.Value
	}
	return out
}

// Dates returns a fresh slice of return dates in chronological order.
func (s ReturnSeries) Dates() []fin.Date {
	out := make([]fin.Date, len(s.Points))
	for i, p := range s.Points {
		out[i] = p.Date
	}
	return out
}

type returnOptions struct {
	useAdjClose bool
}

// ReturnOption customizes return computation.
type ReturnOption func(*returnOptions)

// WithUseAdjClose controls whether ComputeReturns uses AdjClose (default true)
// or raw Close prices.
func WithUseAdjClose(useAdj bool) ReturnOption {
	return func(o *returnOptions) {
		o.useAdjClose = useAdj
	}
}

// ComputeReturns computes simple or log returns from a daily PriceSeries.
// The input is validated and sorted ascending by date via fin.NewPriceSeries,
// rejecting duplicate dates. By default AdjClose is used; pass
// WithUseAdjClose(false) to use raw Close. Non-positive or non-finite prices
// return ErrInvalidPrice without silently substituting values.
func ComputeReturns(prices fin.PriceSeries, kind ReturnKind, opts ...ReturnOption) (ReturnSeries, error) {
	if err := kind.Validate(); err != nil {
		return ReturnSeries{}, err
	}
	cfg := returnOptions{useAdjClose: true}
	for _, opt := range opts {
		if opt != nil {
			opt(&cfg)
		}
	}

	sorted, err := fin.NewPriceSeries(prices)
	if err != nil {
		return ReturnSeries{}, err
	}
	if len(sorted) < 2 {
		return ReturnSeries{}, fmt.Errorf("%w: at least 2 price observations are required", ErrInsufficientData)
	}

	pick := func(p fin.PricePoint) float64 {
		if cfg.useAdjClose {
			return p.AdjClose
		}
		return p.Close
	}

	points := make([]ReturnPoint, 0, len(sorted)-1)
	prev := pick(sorted[0])
	if !isFinite(prev) || prev <= 0 {
		return ReturnSeries{}, fmt.Errorf("%w: non-positive price at %s", ErrInvalidPrice, sorted[0].Date)
	}

	for i := 1; i < len(sorted); i++ {
		curr := pick(sorted[i])
		if !isFinite(curr) || curr <= 0 {
			return ReturnSeries{}, fmt.Errorf("%w: non-positive price at %s", ErrInvalidPrice, sorted[i].Date)
		}
		var r float64
		switch kind {
		case ReturnSimple:
			r = curr/prev - 1.0
		case ReturnLog:
			r = math.Log(curr / prev)
		}
		if !isFinite(r) {
			return ReturnSeries{}, fmt.Errorf("%w: return at %s", ErrNonFinite, sorted[i].Date)
		}
		points = append(points, ReturnPoint{Date: sorted[i].Date, Value: r})
		prev = curr
	}

	return ReturnSeries{
		Kind:   kind,
		Points: points,
	}, nil
}

// AggregateReturns aggregates returns over non-overlapping blocks of length
// horizon (horizon >= 1). Simple returns compound as prod(1+r_i)-1; log returns
// sum as sum(r_i). Each output point is dated at the end of its block. Any
// trailing partial block shorter than horizon is excluded and reported via a
// structured warning.
func AggregateReturns(series ReturnSeries, horizon int) (ReturnSeries, error) {
	if err := series.Kind.Validate(); err != nil {
		return ReturnSeries{}, err
	}
	if horizon < 1 {
		return ReturnSeries{}, fmt.Errorf("%w: horizon must be >= 1", ErrInvalidInput)
	}
	if len(series.Points) < horizon {
		return ReturnSeries{}, fmt.Errorf("%w: need at least %d returns for horizon %d, got %d", ErrInsufficientData, horizon, horizon, len(series.Points))
	}

	warnings := append([]fin.Warning(nil), series.Warnings...)
	if rem := len(series.Points) % horizon; rem != 0 {
		warnings = append(warnings, fin.Warning{
			Code:     "RETURN_AGG_TRAILING_DROPPED",
			Message:  fmt.Sprintf("dropped %d trailing return observation(s) that did not form a full %d-period horizon", rem, horizon),
			Severity: fin.SeverityInfo,
		})
	}

	blocks := len(series.Points) / horizon
	out := make([]ReturnPoint, 0, blocks)
	for b := 0; b < blocks; b++ {
		start := b * horizon
		end := start + horizon
		var agg float64
		switch series.Kind {
		case ReturnSimple:
			prod := 1.0
			for i := start; i < end; i++ {
				if !isFinite(series.Points[i].Value) {
					return ReturnSeries{}, fmt.Errorf("%w: return at %s", ErrNonFinite, series.Points[i].Date)
				}
				prod *= 1.0 + series.Points[i].Value
			}
			agg = prod - 1.0
		case ReturnLog:
			sum := 0.0
			c := 0.0
			for i := start; i < end; i++ {
				v := series.Points[i].Value
				if !isFinite(v) {
					return ReturnSeries{}, fmt.Errorf("%w: return at %s", ErrNonFinite, series.Points[i].Date)
				}
				t := sum + v
				if math.Abs(sum) >= math.Abs(v) {
					c += (sum - t) + v
				} else {
					c += (v - t) + sum
				}
				sum = t
			}
			agg = sum + c
		}
		if !isFinite(agg) {
			return ReturnSeries{}, fmt.Errorf("%w: aggregated return ending %s", ErrNonFinite, series.Points[end-1].Date)
		}
		out = append(out, ReturnPoint{
			Date:  series.Points[end-1].Date,
			Value: agg,
		})
	}

	return ReturnSeries{
		Kind:     series.Kind,
		Points:   out,
		Warnings: warnings,
	}, nil
}

// AlignmentPolicy specifies how AlignPrices handles non-synchronous trading calendars.
type AlignmentPolicy string

const (
	// AlignInner keeps only dates present in every series.
	AlignInner AlignmentPolicy = "inner"
	// AlignForwardFill uses the union of dates from the latest first observation
	// onward, carrying the last observed PricePoint forward and recording each
	// fill in FillRecords and Warnings.
	AlignForwardFill AlignmentPolicy = "forward_fill"
)

// Validate checks that p is a supported alignment policy.
func (p AlignmentPolicy) Validate() error {
	switch p {
	case AlignInner, AlignForwardFill:
		return nil
	default:
		return fmt.Errorf("%w: unknown alignment policy %q", ErrInvalidInput, p)
	}
}

// FillRecord documents a single forward-filled price observation.
type FillRecord struct {
	Asset      string   `json:"asset" yaml:"asset"`
	Date       fin.Date `json:"date" yaml:"date"`
	SourceDate fin.Date `json:"source_date" yaml:"source_date"`
	Close      float64  `json:"close" yaml:"close"`
	AdjClose   float64  `json:"adj_close" yaml:"adj_close"`
}

// AlignedPrices holds multiple asset PriceSeries aligned onto a shared sorted
// date index along with explicit forward-fill diagnostics.
type AlignedPrices struct {
	Assets      []string                   `json:"assets" yaml:"assets"`
	Dates       []fin.Date                 `json:"dates" yaml:"dates"`
	Series      map[string]fin.PriceSeries `json:"series" yaml:"series"`
	FillRecords []FillRecord               `json:"fill_records,omitempty" yaml:"fill_records,omitempty"`
	Warnings    []fin.Warning              `json:"warnings,omitempty" yaml:"warnings,omitempty"`
}

// AlignPrices validates and sorts each named PriceSeries, then aligns them
// according to policy. Asset iteration order is deterministic (sorted tickers).
// AlignForwardFill never fabricates leading prices before an asset's first
// available date; it starts the common grid at max_i(firstDate_i) and records
// every carried observation in FillRecords and Warnings.
func AlignPrices(named map[string]fin.PriceSeries, policy AlignmentPolicy) (AlignedPrices, error) {
	if err := policy.Validate(); err != nil {
		return AlignedPrices{}, err
	}
	if len(named) == 0 {
		return AlignedPrices{}, fmt.Errorf("%w: no price series supplied", ErrInsufficientData)
	}

	assets := make([]string, 0, len(named))
	for name := range named {
		assets = append(assets, name)
	}
	sort.Strings(assets)

	sortedMap := make(map[string]fin.PriceSeries, len(assets))
	dateMaps := make(map[string]map[fin.Date]fin.PricePoint, len(assets))
	unionSet := make(map[fin.Date]struct{})
	var maxFirstDate fin.Date

	for i, name := range assets {
		s, err := fin.NewPriceSeries(named[name])
		if err != nil {
			return AlignedPrices{}, fmt.Errorf("asset %s: %w", name, err)
		}
		if len(s) == 0 {
			return AlignedPrices{}, fmt.Errorf("%w: asset %s has no price observations", ErrInsufficientData, name)
		}
		sortedMap[name] = s
		dm := make(map[fin.Date]fin.PricePoint, len(s))
		for _, p := range s {
			dm[p.Date] = p
			unionSet[p.Date] = struct{}{}
		}
		dateMaps[name] = dm
		if i == 0 || s[0].Date > maxFirstDate {
			maxFirstDate = s[0].Date
		}
	}

	allDates := make([]fin.Date, 0, len(unionSet))
	for d := range unionSet {
		allDates = append(allDates, d)
	}
	sort.Slice(allDates, func(i, j int) bool { return allDates[i] < allDates[j] })

	var commonDates []fin.Date
	var fillRecords []FillRecord
	var warnings []fin.Warning
	outSeries := make(map[string]fin.PriceSeries, len(assets))
	for _, name := range assets {
		outSeries[name] = make(fin.PriceSeries, 0)
	}

	switch policy {
	case AlignInner:
		for _, d := range allDates {
			presentAll := true
			for _, name := range assets {
				if _, ok := dateMaps[name][d]; !ok {
					presentAll = false
					break
				}
			}
			if !presentAll {
				continue
			}
			commonDates = append(commonDates, d)
			for _, name := range assets {
				outSeries[name] = append(outSeries[name], dateMaps[name][d])
			}
		}
	case AlignForwardFill:
		droppedLeading := 0
		lastSeen := make(map[string]fin.PricePoint, len(assets))
		for _, d := range allDates {
			if d < maxFirstDate {
				droppedLeading++
				for _, name := range assets {
					if pt, ok := dateMaps[name][d]; ok {
						lastSeen[name] = pt
					}
				}
				continue
			}
			commonDates = append(commonDates, d)
			for _, name := range assets {
				if pt, ok := dateMaps[name][d]; ok {
					lastSeen[name] = pt
					outSeries[name] = append(outSeries[name], pt)
					continue
				}
				prev := lastSeen[name]
				filled := prev
				filled.Date = d
				filled.Volume = 0
				outSeries[name] = append(outSeries[name], filled)
				fillRecords = append(fillRecords, FillRecord{
					Asset:      name,
					Date:       d,
					SourceDate: prev.Date,
					Close:      prev.Close,
					AdjClose:   prev.AdjClose,
				})
			}
		}
		if droppedLeading > 0 {
			warnings = append(warnings, fin.Warning{
				Code:     "ALIGN_LEADING_DATES_DROPPED",
				Message:  fmt.Sprintf("dropped %d date(s) prior to %s to avoid fabricating pre-listing prices", droppedLeading, maxFirstDate),
				Severity: fin.SeverityInfo,
			})
		}
		if len(fillRecords) > 0 {
			warnings = append(warnings, fin.Warning{
				Code:     "PRICE_FORWARD_FILLED",
				Message:  fmt.Sprintf("forward-filled %d missing price observation(s) across %d asset(s)", len(fillRecords), len(assets)),
				Severity: fin.SeverityWarn,
			})
		}
	}

	if len(commonDates) == 0 {
		return AlignedPrices{}, ErrNoCommonDates
	}

	return AlignedPrices{
		Assets:      assets,
		Dates:       commonDates,
		Series:      outSeries,
		FillRecords: fillRecords,
		Warnings:    warnings,
	}, nil
}

// AlignReturnSeries inner-joins multiple ReturnSeries onto their common dates
// in deterministic sorted asset order. It returns the sorted common dates, a
// T x N row-major slice of aligned return rows, and the sorted asset names.
func AlignReturnSeries(named map[string]ReturnSeries) ([]fin.Date, [][]float64, []string, error) {
	if len(named) == 0 {
		return nil, nil, nil, fmt.Errorf("%w: no return series supplied", ErrInsufficientData)
	}
	assets := make([]string, 0, len(named))
	for name := range named {
		assets = append(assets, name)
	}
	sort.Strings(assets)

	maps := make(map[string]map[fin.Date]float64, len(assets))
	for _, name := range assets {
		s := named[name]
		if len(s.Points) == 0 {
			return nil, nil, nil, fmt.Errorf("%w: return series %s is empty", ErrInsufficientData, name)
		}
		dm := make(map[fin.Date]float64, len(s.Points))
		for _, p := range s.Points {
			if err := p.Date.Validate(); err != nil {
				return nil, nil, nil, fmt.Errorf("asset %s: %w", name, err)
			}
			if !isFinite(p.Value) {
				return nil, nil, nil, fmt.Errorf("%w: asset %s at %s", ErrNonFinite, name, p.Date)
			}
			if _, dup := dm[p.Date]; dup {
				return nil, nil, nil, fmt.Errorf("%w: duplicate return date %s for asset %s", ErrInvalidInput, p.Date, name)
			}
			dm[p.Date] = p.Value
		}
		maps[name] = dm
	}

	first := maps[assets[0]]
	dates := make([]fin.Date, 0, len(first))
	for d := range first {
		common := true
		for _, name := range assets[1:] {
			if _, ok := maps[name][d]; !ok {
				common = false
				break
			}
		}
		if common {
			dates = append(dates, d)
		}
	}
	if len(dates) == 0 {
		return nil, nil, nil, ErrNoCommonDates
	}
	sort.Slice(dates, func(i, j int) bool { return dates[i] < dates[j] })

	rows := make([][]float64, len(dates))
	for i, d := range dates {
		row := make([]float64, len(assets))
		for j, name := range assets {
			row[j] = maps[name][d]
		}
		rows[i] = row
	}
	return dates, rows, assets, nil
}

func isFinite(v float64) bool {
	return !math.IsNaN(v) && !math.IsInf(v, 0)
}
