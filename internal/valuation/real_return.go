// Copyright 2026 doguhanniltextra
// SPDX-License-Identifier: Apache-2.0

package valuation

import (
	"math"
	"strings"
)

// RealReturnBenchmark is one benchmark rate (inflation, FX, gold, etc.) to
// compare a nominal return against. Rate is a decimal fraction (0.45 = 45%).
type RealReturnBenchmark struct {
	Label string  `json:"label"`
	Rate  float64 `json:"rate"`
}

// RealReturnInputs supplies either NominalReturn directly or StartValue and
// EndValue, along with one or more benchmark rates. When Years > 0, annualized
// nominal and real CAGRs are also computed.
type RealReturnInputs struct {
	NominalReturn *float64              `json:"nominal_return,omitempty"`
	StartValue    *float64              `json:"start_value,omitempty"`
	EndValue      *float64              `json:"end_value,omitempty"`
	Years         float64               `json:"years,omitempty"`
	Benchmarks    []RealReturnBenchmark `json:"benchmarks"`
}

// RealReturnItem holds the Fisher real return for a single benchmark.
type RealReturnItem struct {
	Label                string   `json:"label"`
	BenchmarkRate        float64  `json:"benchmark_rate"`
	RealReturn           float64  `json:"real_return"`
	AnnualizedRealReturn *float64 `json:"annualized_real_return,omitempty"`
	PurchasingPowerIndex float64  `json:"purchasing_power_index"` // 1 + real_return
	Status               string   `json:"status"`                 // "gain", "flat", or "loss"
}

// RealReturnResult summarizes the nominal return and real returns per benchmark.
type RealReturnResult struct {
	NominalReturn           float64          `json:"nominal_return"`
	AnnualizedNominalReturn *float64         `json:"annualized_nominal_return,omitempty"`
	Results                 []RealReturnItem `json:"results"`
}

// CalculateRealReturns compares a nominal return against each benchmark using
// the exact Fisher relation via ConvertNominalToReal.
func CalculateRealReturns(in RealReturnInputs) (RealReturnResult, error) {
	if len(in.Benchmarks) == 0 {
		return RealReturnResult{}, invalidDCF("at least one benchmark rate is required")
	}
	if !finite(in.Years) || in.Years < 0 {
		return RealReturnResult{}, invalidDCF("years must be finite and >= 0")
	}

	var nominal float64
	switch {
	case in.NominalReturn != nil:
		nominal = *in.NominalReturn
	case in.StartValue != nil && in.EndValue != nil:
		if !finite(*in.StartValue) || !finite(*in.EndValue) || *in.StartValue <= 0 || *in.EndValue < 0 {
			return RealReturnResult{}, invalidDCF("start value must be > 0 and end value must be >= 0")
		}
		nominal = (*in.EndValue - *in.StartValue) / *in.StartValue
	default:
		return RealReturnResult{}, invalidDCF("provide nominal_return or both start_value and end_value")
	}
	if !finite(nominal) || nominal <= -1 {
		return RealReturnResult{}, invalidDCF("nominal return must be finite and > -1")
	}

	var annNominal *float64
	if in.Years > 0 {
		cagr, err := CalculateCAGR(1, 1+nominal, in.Years)
		if err != nil {
			return RealReturnResult{}, err
		}
		annNominal = &cagr
	}

	items := make([]RealReturnItem, 0, len(in.Benchmarks))
	for _, b := range in.Benchmarks {
		label := strings.TrimSpace(b.Label)
		if label == "" {
			label = "Benchmark"
		}
		real, err := ConvertNominalToReal(nominal, b.Rate)
		if err != nil {
			return RealReturnResult{}, err
		}
		status := "flat"
		switch {
		case math.Abs(real) < 1e-12:
			real = 0
			status = "flat"
		case real > 0:
			status = "gain"
		default:
			status = "loss"
		}
		item := RealReturnItem{
			Label:                label,
			BenchmarkRate:        b.Rate,
			RealReturn:           real,
			PurchasingPowerIndex: 1 + real,
			Status:               status,
		}
		if in.Years > 0 {
			annReal, err := CalculateCAGR(1, 1+real, in.Years)
			if err != nil {
				return RealReturnResult{}, err
			}
			item.AnnualizedRealReturn = &annReal
		}
		items = append(items, item)
	}
	return RealReturnResult{
		NominalReturn:           nominal,
		AnnualizedNominalReturn: annNominal,
		Results:                 items,
	}, nil
}
