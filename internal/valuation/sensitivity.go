// Copyright 2026 doguhanniltextra
// SPDX-License-Identifier: Apache-2.0

package valuation

import (
	"context"
	"fmt"
	"math"
	"strings"

	"github.com/equilens/equilens/internal/config"
	"github.com/equilens/equilens/internal/fin"
	"github.com/equilens/equilens/internal/mathx/parallel"
)

const maxSensitivityCells = 250_000

// SensitivityCell is one row-major scenario in a two-way grid. Invalid model
// inputs remain visible as status/error cells instead of disappearing.
type SensitivityCell struct {
	X        float64  `json:"x"`
	Y        float64  `json:"y"`
	Status   string   `json:"status"`
	PerShare *float64 `json:"per_share,omitempty"`
	Error    string   `json:"error,omitempty"`
}

// SensitivityGridResult retains input-axis order and y-major/x-minor cells.
type SensitivityGridResult struct {
	XName   string              `json:"x_name"`
	YName   string              `json:"y_name"`
	XValues []float64           `json:"x_values"`
	YValues []float64           `json:"y_values"`
	Cells   [][]SensitivityCell `json:"cells"`
}

// CalculateSensitivityGrid evaluates a centered (2*Steps+1) square grid. Axis
// values are base + integer offset × step; outputs remain row-major and are
// indexed independently of worker completion order.
func CalculateSensitivityGrid(ctx context.Context, in DCFInputs, grid config.SensitivityGrid, workers int) (SensitivityGridResult, error) {
	if grid.Steps < 1 {
		return SensitivityGridResult{}, invalidDCF("sensitivity steps must be positive")
	}
	if grid.Steps > (maxSensitivityCells-1)/2 {
		return SensitivityGridResult{}, invalidDCF("sensitivity grid exceeds cell limit")
	}
	if strings.TrimSpace(grid.X) == "" || strings.TrimSpace(grid.Y) == "" || grid.X == grid.Y {
		return SensitivityGridResult{}, invalidDCF("sensitivity grid requires two distinct assumption names")
	}
	side := 2*grid.Steps + 1
	if side > maxSensitivityCells/side {
		return SensitivityGridResult{}, invalidDCF("sensitivity grid exceeds cell limit")
	}
	if !finite(grid.XStep) || !finite(grid.YStep) || grid.XStep <= 0 || grid.YStep <= 0 {
		return SensitivityGridResult{}, invalidDCF("sensitivity grid steps must be finite and > 0")
	}
	xbase, err := assumptionValue(in, grid.X)
	if err != nil {
		return SensitivityGridResult{}, err
	}
	ybase, err := assumptionValue(in, grid.Y)
	if err != nil {
		return SensitivityGridResult{}, err
	}
	xs, ys := axisValues(xbase, grid.XStep, grid.Steps), axisValues(ybase, grid.YStep, grid.Steps)
	count := side * side
	cells, errs, err := parallel.Map(ctx, make([]int, count), workers, false, func(ctx context.Context, index, _ int) (SensitivityCell, error) {
		yi, xi := index/side, index%side
		x, y := xs[xi], ys[yi]
		cell := SensitivityCell{X: x, Y: y, Status: "ok"}
		scenario := cloneDCFInputs(in)
		if e := setAssumption(&scenario, grid.X, x); e != nil {
			cell.Status = "error"
			cell.Error = e.Error()
			return cell, nil
		}
		if e := setAssumption(&scenario, grid.Y, y); e != nil {
			cell.Status = "error"
			cell.Error = e.Error()
			return cell, nil
		}
		select {
		case <-ctx.Done():
			return SensitivityCell{}, ctx.Err()
		default:
		}
		result, e := calculateDCF(scenario, false)
		if e != nil {
			cell.Status = "error"
			cell.Error = e.Error()
			return cell, nil
		}
		value := result.Valuation.PerShare
		cell.PerShare = &value
		return cell, nil
	})
	if err != nil {
		return SensitivityGridResult{}, err
	}
	if len(errs) > 0 {
		return SensitivityGridResult{}, parallel.BatchError{Items: errs}
	}
	rows := make([][]SensitivityCell, side)
	for y := range rows {
		rows[y] = append([]SensitivityCell(nil), cells[y*side:(y+1)*side]...)
	}
	return SensitivityGridResult{XName: grid.X, YName: grid.Y, XValues: xs, YValues: ys, Cells: rows}, nil
}

// TornadoItem records low/base/high per-share values for one assumption.
// Flex is relative to the absolute base value, with low/high numeric bounds.
type TornadoItem struct {
	Assumption     string   `json:"assumption"`
	LowAssumption  float64  `json:"low_assumption"`
	HighAssumption float64  `json:"high_assumption"`
	LowPerShare    *float64 `json:"low_per_share,omitempty"`
	BasePerShare   float64  `json:"base_per_share"`
	HighPerShare   *float64 `json:"high_per_share,omitempty"`
	Impact         float64  `json:"impact"`
	Error          string   `json:"error,omitempty"`
}

// CalculateTornado changes one assumption at a time by ±flex×|base|, records
// failures explicitly, and ranks results by absolute per-share range.
func CalculateTornado(ctx context.Context, in DCFInputs, assumptions []string, flex float64, workers int) (float64, []TornadoItem, error) {
	if len(assumptions) == 0 {
		return 0, nil, invalidDCF("tornado requires at least one assumption")
	}
	if !finite(flex) || flex <= 0 || flex >= 1 {
		return 0, nil, invalidDCF("tornado flex must be finite and in (0,1)")
	}
	seen := make(map[string]bool, len(assumptions))
	for _, name := range assumptions {
		if strings.TrimSpace(name) == "" || seen[name] {
			return 0, nil, invalidDCF("tornado assumptions must be non-empty and unique")
		}
		seen[name] = true
	}
	baseResult, err := calculateDCF(in, false)
	if err != nil {
		return 0, nil, err
	}
	base := baseResult.Valuation.PerShare
	items, errs, err := parallel.Map(ctx, assumptions, workers, false, func(ctx context.Context, _ int, name string) (TornadoItem, error) {
		item := TornadoItem{Assumption: name, BasePerShare: base}
		v, e := assumptionValue(in, name)
		if e != nil {
			item.Error = e.Error()
			return item, nil
		}
		delta := math.Abs(v) * flex
		if delta == 0 {
			item.Error = "relative flex is undefined for a zero-valued assumption"
			return item, nil
		}
		item.LowAssumption = v - delta
		item.HighAssumption = v + delta
		lowInput := cloneDCFInputs(in)
		if e = setAssumption(&lowInput, name, item.LowAssumption); e == nil {
			var r DCFResult
			r, e = calculateDCF(lowInput, false)
			if e == nil {
				x := r.Valuation.PerShare
				item.LowPerShare = &x
			}
		}
		if e != nil {
			item.Error = "low flex: " + e.Error()
		}
		highInput := cloneDCFInputs(in)
		if e = setAssumption(&highInput, name, item.HighAssumption); e == nil {
			var r DCFResult
			r, e = calculateDCF(highInput, false)
			if e == nil {
				x := r.Valuation.PerShare
				item.HighPerShare = &x
			}
		}
		if e != nil {
			if item.Error != "" {
				item.Error += "; "
			}
			item.Error += "high flex: " + e.Error()
		}
		if item.LowPerShare != nil && item.HighPerShare != nil {
			item.Impact = math.Abs(*item.HighPerShare - *item.LowPerShare)
		}
		select {
		case <-ctx.Done():
			return TornadoItem{}, ctx.Err()
		default:
		}
		return item, nil
	})
	if err != nil {
		return base, nil, err
	}
	if len(errs) > 0 {
		return base, items, parallel.BatchError{Items: errs}
	}
	sortTornado(items)
	return base, items, nil
}

// Scenario defines one weighted set of numeric assumption overrides.
type Scenario struct {
	Name        string             `json:"name"`
	Weight      float64            `json:"weight"`
	Assumptions map[string]float64 `json:"assumptions"`
}

// ScenarioResult reports one immutable scenario valuation or a visible error.
type ScenarioResult struct {
	Name     string   `json:"name"`
	Weight   float64  `json:"weight"`
	PerShare *float64 `json:"per_share,omitempty"`
	Error    string   `json:"error,omitempty"`
}

// ScenarioAnalysisResult contains ordered scenarios and their weighted expected
// per-share value when every scenario is valid.
type ScenarioAnalysisResult struct {
	Scenarios        []ScenarioResult `json:"scenarios"`
	ExpectedPerShare *float64         `json:"expected_per_share,omitempty"`
	Trace            []fin.TraceStep  `json:"trace"`
}

// CalculateScenarios evaluates overrides on deep copies; it never mutates the
// baseline config. Scenario weights must sum to one within 1e-6.
func CalculateScenarios(ctx context.Context, in DCFInputs, scenarios []Scenario, workers int) (ScenarioAnalysisResult, error) {
	if len(scenarios) == 0 {
		return ScenarioAnalysisResult{}, invalidDCF("at least one scenario is required")
	}
	total := 0.0
	names := make(map[string]bool, len(scenarios))
	for _, s := range scenarios {
		if strings.TrimSpace(s.Name) == "" || names[s.Name] {
			return ScenarioAnalysisResult{}, invalidDCF("scenario names must be non-empty and unique")
		}
		names[s.Name] = true
		if !finite(s.Weight) || s.Weight < 0 {
			return ScenarioAnalysisResult{}, invalidDCF("scenario weights must be finite and non-negative")
		}
		total += s.Weight
		for name, v := range s.Assumptions {
			if strings.TrimSpace(name) == "" || !finite(v) {
				return ScenarioAnalysisResult{}, invalidDCF("scenario assumption names and values must be valid")
			}
		}
	}
	if !finite(total) || math.Abs(total-1) > 1e-6 {
		return ScenarioAnalysisResult{}, invalidDCF("scenario weights must sum to 1 within 1e-6")
	}
	results, errs, err := parallel.Map(ctx, scenarios, workers, false, func(ctx context.Context, _ int, s Scenario) (ScenarioResult, error) {
		r := ScenarioResult{Name: s.Name, Weight: s.Weight}
		scenario := cloneDCFInputs(in)
		keys := make([]string, 0, len(s.Assumptions))
		for k := range s.Assumptions {
			keys = append(keys, k)
		}
		sortStrings(keys)
		for _, k := range keys {
			if e := setAssumption(&scenario, k, s.Assumptions[k]); e != nil {
				r.Error = e.Error()
				return r, nil
			}
		}
		select {
		case <-ctx.Done():
			return ScenarioResult{}, ctx.Err()
		default:
		}
		valuation, e := CalculateDCF(scenario)
		if e != nil {
			r.Error = e.Error()
			return r, nil
		}
		value := valuation.Valuation.PerShare
		r.PerShare = &value
		return r, nil
	})
	if err != nil {
		return ScenarioAnalysisResult{}, err
	}
	if len(errs) > 0 {
		return ScenarioAnalysisResult{}, parallel.BatchError{Items: errs}
	}
	out := ScenarioAnalysisResult{Scenarios: results}
	expected := 0.0
	for _, r := range results {
		if r.PerShare == nil {
			out.Trace = append(out.Trace, fin.TraceStep{Name: "scenario_error_" + r.Name, Description: "Scenario could not be valued", Formula: r.Error, Value: 0, Unit: "unavailable"})
			return out, nil
		}
		expected += r.Weight * *r.PerShare
		out.Trace = append(out.Trace, fin.TraceStep{Name: "scenario_" + r.Name, Description: "Weighted scenario per-share value", Formula: "weight × per-share value", Value: r.Weight * *r.PerShare, Unit: string(in.Currency) + "/share"})
	}
	if !finite(expected) {
		return ScenarioAnalysisResult{}, invalidDCF("weighted expected value is not finite")
	}
	out.ExpectedPerShare = &expected
	out.Trace = append(out.Trace, fin.TraceStep{Name: "expected_per_share", Description: "Probability-weighted expected per-share value", Formula: "sum(weight × scenario per-share value)", Value: expected, Unit: string(in.Currency) + "/share"})
	return out, nil
}

func axisValues(base, step float64, steps int) []float64 {
	out := make([]float64, 2*steps+1)
	for i := -steps; i <= steps; i++ {
		out[i+steps] = base + float64(i)*step
	}
	return out
}
func assumptionValue(in DCFInputs, name string) (float64, error) {
	switch name {
	case "wacc", "discount_rate", "cost_of_equity":
		if in.CashFlow == CashFlowFCFE {
			return in.CostOfEquity, nil
		}
		return in.DiscountRate, nil
	case "terminal_growth":
		return in.Config.Terminal.Growth, nil
	case "exit_multiple":
		return in.Config.Terminal.ExitMultiple, nil
	case "revenue_growth":
		return driverRepresentative(in.Config.Drivers.RevenueGrowth)
	case "ebit_margin":
		return driverRepresentative(in.Config.Drivers.EBITMargin)
	case "capex_to_sales":
		return driverRepresentative(in.Config.Drivers.CapexToSales)
	case "nwc_to_sales":
		return driverRepresentative(in.Config.Drivers.NWCToSales)
	default:
		return 0, fmt.Errorf("unsupported DCF assumption %q", name)
	}
}
func setAssumption(in *DCFInputs, name string, value float64) error {
	if !finite(value) {
		return invalidDCF("assumption override must be finite")
	}
	switch name {
	case "wacc", "discount_rate", "cost_of_equity":
		if in.CashFlow == CashFlowFCFE {
			in.CostOfEquity = value
		} else {
			in.DiscountRate = value
		}
	case "terminal_growth":
		in.Config.Terminal.Growth = value
	case "exit_multiple":
		in.Config.Terminal.ExitMultiple = value
	case "revenue_growth":
		in.Config.Drivers.RevenueGrowth = scaleDriver(in.Config.Drivers.RevenueGrowth, value)
	case "ebit_margin":
		in.Config.Drivers.EBITMargin = scaleDriver(in.Config.Drivers.EBITMargin, value)
	case "capex_to_sales":
		in.Config.Drivers.CapexToSales = scaleDriver(in.Config.Drivers.CapexToSales, value)
	case "nwc_to_sales":
		in.Config.Drivers.NWCToSales = scaleDriver(in.Config.Drivers.NWCToSales, value)
	default:
		return fmt.Errorf("unsupported DCF assumption %q", name)
	}
	return nil
}
func driverRepresentative(d config.DriverSpec) (float64, error) {
	v, err := resolveDriver(d, 1)
	if err == nil {
		return v[0], nil
	}
	if len(d.Values) > 0 {
		sum := 0.0
		for _, x := range d.Values {
			sum += x
		}
		return sum / float64(len(d.Values)), nil
	}
	if d.Start != nil && d.End != nil {
		return (*d.Start + *d.End) / 2, nil
	}
	return 0, err
}
func scaleDriver(d config.DriverSpec, target float64) config.DriverSpec {
	base, _ := driverRepresentative(d)
	if base == 0 {
		return config.DriverSpec{Constant: &target}
	}
	factor := target / base
	out := d.Clone()
	if out.Constant != nil {
		*out.Constant *= factor
	}
	for i := range out.Values {
		out.Values[i] *= factor
	}
	if out.Start != nil {
		*out.Start *= factor
	}
	if out.End != nil {
		*out.End *= factor
	}
	return out
}
func cloneDCFInputs(in DCFInputs) DCFInputs {
	out := in
	out.Config.Drivers.RevenueGrowth = in.Config.Drivers.RevenueGrowth.Clone()
	out.Config.Drivers.EBITMargin = in.Config.Drivers.EBITMargin.Clone()
	out.Config.Drivers.CapexToSales = in.Config.Drivers.CapexToSales.Clone()
	out.Config.Drivers.NWCToSales = in.Config.Drivers.NWCToSales.Clone()
	out.Config.Drivers.DAToSales = in.Config.Drivers.DAToSales.Clone()
	out.Interest = append([]float64(nil), in.Interest...)
	out.NetBorrowing = append([]float64(nil), in.NetBorrowing...)
	if in.BaseNWCToSales != nil {
		v := *in.BaseNWCToSales
		out.BaseNWCToSales = &v
	}
	if in.LongRunGDPGrowth != nil {
		v := *in.LongRunGDPGrowth
		out.LongRunGDPGrowth = &v
	}
	if in.ROIC != nil {
		v := *in.ROIC
		out.ROIC = &v
	}
	if in.ReinvestmentRate != nil {
		v := *in.ReinvestmentRate
		out.ReinvestmentRate = &v
	}
	return out
}
func sortTornado(items []TornadoItem) {
	for i := 1; i < len(items); i++ {
		for j := i; j > 0 && items[j].Impact > items[j-1].Impact; j-- {
			items[j], items[j-1] = items[j-1], items[j]
		}
	}
}
func sortStrings(values []string) {
	for i := 1; i < len(values); i++ {
		for j := i; j > 0 && values[j] < values[j-1]; j-- {
			values[j], values[j-1] = values[j-1], values[j]
		}
	}
}
