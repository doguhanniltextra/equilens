// Copyright 2026 doguhanniltextra
// SPDX-License-Identifier: Apache-2.0

package valuation

import (
	"context"
	"math"
	"reflect"
	"testing"

	"github.com/equilens/equilens/internal/config"
)

func TestSensitivityGridOrderInvalidCellsAndDeterminism(t *testing.T) {
	in := testDCFInputs()
	grid := config.SensitivityGrid{X: "wacc", Y: "terminal_growth", XStep: .01, YStep: .1, Steps: 1}
	a, err := CalculateSensitivityGrid(context.Background(), in, grid, 1)
	if err != nil {
		t.Fatal(err)
	}
	b, err := CalculateSensitivityGrid(context.Background(), in, grid, 4)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(a, b) {
		t.Fatal("grid differs by worker count")
	}
	if a.XName != "wacc" || a.YName != "terminal_growth" || math.Abs(a.XValues[0]-.09) > 1e-12 || math.Abs(a.XValues[2]-.11) > 1e-12 || math.Abs(a.YValues[0]+.08) > 1e-12 || math.Abs(a.YValues[2]-.12) > 1e-12 {
		t.Fatalf("axis labels/order not retained: %+v", a)
	}
	// The high growth edge crosses WACC in the upper right cell and stays visible.
	cell := a.Cells[2][2]
	if cell.Status != "error" || cell.Error == "" || cell.PerShare != nil {
		t.Fatalf("invalid cell was not represented: %+v", cell)
	}
	if _, err := CalculateSensitivityGrid(context.Background(), in, config.SensitivityGrid{X: "wacc", Y: "wacc", XStep: .01, YStep: .01, Steps: 1}, 1); err == nil {
		t.Fatal("expected duplicate-axis rejection")
	}
	if _, err := CalculateSensitivityGrid(context.Background(), in, config.SensitivityGrid{X: "wacc", Y: "terminal_growth", XStep: .01, YStep: .01, Steps: 1_000_000}, 1); err == nil {
		t.Fatal("expected oversized-grid rejection")
	}
	for _, pair := range [][2]string{{"wacc", "exit_multiple"}, {"revenue_growth", "ebit_margin"}} {
		generic, e := CalculateSensitivityGrid(context.Background(), in, config.SensitivityGrid{X: pair[0], Y: pair[1], XStep: .01, YStep: .01, Steps: 1}, 2)
		if e != nil || generic.XName != pair[0] || generic.YName != pair[1] || len(generic.Cells) != 3 {
			t.Fatalf("generic grid %v: %+v, %v", pair, generic, e)
		}
	}
	cancelled, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := CalculateSensitivityGrid(cancelled, in, grid, 2); err == nil {
		t.Fatal("expected cancelled grid error")
	}
}

func TestTornadoFlexesOneAssumptionAndSortsByImpact(t *testing.T) {
	in := testDCFInputs()
	original := cloneDCFInputs(in)
	base, items, err := CalculateTornado(context.Background(), in, []string{"terminal_growth", "wacc"}, .1, 3)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(in, original) {
		t.Fatal("tornado mutated baseline inputs")
	}
	if len(items) != 2 || items[0].Impact < items[1].Impact {
		t.Fatalf("not sorted by per-share impact: %+v", items)
	}
	for _, item := range items {
		if item.Error != "" || item.LowPerShare == nil || item.HighPerShare == nil || item.BasePerShare != base {
			t.Fatalf("incomplete flex item: %+v", item)
		}
		if item.Assumption == "wacc" && (math.Abs(item.LowAssumption-.09) > 1e-12 || math.Abs(item.HighAssumption-.11) > 1e-12) {
			t.Fatalf("wrong wacc flex: %+v", item)
		}
	}
	if _, _, err := CalculateTornado(context.Background(), in, []string{"wacc"}, 1, 1); err == nil {
		t.Fatal("expected invalid flex rejection")
	}
	if _, _, err := CalculateTornado(context.Background(), in, []string{"wacc", "wacc"}, .1, 1); err == nil {
		t.Fatal("expected duplicate assumption rejection")
	}
}

func TestScenariosAreImmutableWeightedAndTraceable(t *testing.T) {
	in := testDCFInputs()
	original := cloneDCFInputs(in)
	scenarios := []Scenario{{Name: "bear", Weight: .25, Assumptions: map[string]float64{"wacc": .12}}, {Name: "base", Weight: .75}}
	got, err := CalculateScenarios(context.Background(), in, scenarios, 2)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(in, original) {
		t.Fatal("scenario evaluation mutated baseline inputs")
	}
	if got.ExpectedPerShare == nil || len(got.Scenarios) != 2 || len(got.Trace) != 3 {
		t.Fatalf("missing expected value or trace: %+v", got)
	}
	want := .25**got.Scenarios[0].PerShare + .75**got.Scenarios[1].PerShare
	if *got.ExpectedPerShare != want {
		t.Fatalf("expected value %v, want %v", *got.ExpectedPerShare, want)
	}
	if _, err := CalculateScenarios(context.Background(), in, []Scenario{{Name: "a", Weight: .5}, {Name: "b", Weight: .5}}, 1); err != nil {
		t.Fatalf("weight tolerance should allow sum 1: %v", err)
	}
	if _, err := CalculateScenarios(context.Background(), in, []Scenario{{Name: "a", Weight: .4}, {Name: "b", Weight: .4}}, 1); err == nil {
		t.Fatal("expected invalid total weights rejection")
	}
	cancelled, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := CalculateScenarios(cancelled, in, scenarios, 1); err == nil {
		t.Fatal("expected context cancellation")
	}
}
