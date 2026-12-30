// Copyright 2026 doguhanniltextra
// SPDX-License-Identifier: Apache-2.0

package valuation

import (
	"context"
	"math"
	"reflect"
	"strings"
	"testing"

	"github.com/equilens/equilens/internal/config"
	"github.com/equilens/equilens/internal/mathx/stats"
)

func TestMonteCarloDistributionValidationAndSupport(t *testing.T) {
	zero, one, two, three := 0.0, 1.0, 2.0, 3.0
	specs := []struct {
		name      string
		spec      config.DistributionSpec
		low, high float64
	}{
		{"normal", config.DistributionSpec{Dist: config.DistNormal, Mean: &one, SD: &one}, math.Inf(-1), math.Inf(1)},
		{"truncated normal", config.DistributionSpec{Dist: config.DistNormal, Mean: &one, SD: &one, Min: &zero, Max: &two}, 0, 2},
		{"uniform", config.DistributionSpec{Dist: config.DistUniform, Min: &zero, Max: &two}, 0, 2},
		{"triangular", config.DistributionSpec{Dist: config.DistTriangular, Min: &zero, Mode: &one, Max: &two}, 0, 2},
		{"lognormal", config.DistributionSpec{Dist: config.DistLognormal, Mean: &two, SD: &one}, 0, math.Inf(1)},
		{"beta", config.DistributionSpec{Dist: config.DistBeta, Alpha: &two, Beta: &three, Min: &zero, Max: &one}, 0, 1},
	}
	for _, tc := range specs {
		t.Run(tc.name, func(t *testing.T) {
			if err := validateDistribution(tc.spec); err != nil {
				t.Fatal(err)
			}
			for _, u := range []float64{1e-12, .1, .5, .9, 1 - 1e-12} {
				v, err := sampleConfigured(tc.spec, u)
				if err != nil {
					t.Fatal(err)
				}
				if math.IsNaN(v) || v < tc.low || v > tc.high {
					t.Fatalf("u=%g produced %g outside [%g,%g]", u, v, tc.low, tc.high)
				}
			}
		})
	}
	if err := validateDistribution(config.DistributionSpec{Dist: "invalid"}); err == nil {
		t.Fatal("expected unknown distribution rejection")
	}
	if err := validateDistribution(config.DistributionSpec{Dist: config.DistNormal, Mean: &one, SD: &one, Min: &zero}); err == nil {
		t.Fatal("expected incomplete truncation rejection")
	}
	if err := validateDistribution(config.DistributionSpec{Dist: config.DistLognormal, Mean: &zero, SD: &one}); err == nil {
		t.Fatal("expected invalid lognormal rejection")
	}
	if err := validateDistribution(config.DistributionSpec{Dist: config.DistBeta, Alpha: &one, Beta: &one, Min: &two, Max: &one}); err == nil {
		t.Fatal("expected invalid beta support rejection")
	}
	if err := validateDistribution(config.DistributionSpec{Dist: config.DistLognormal, Mean: &huge, SD: &zeroTiny}); err == nil {
		t.Fatal("expected unstable lognormal rejection")
	}
}

func TestMonteCarloCorrelationAndRejectionThreshold(t *testing.T) {
	names := []string{"wacc", "terminal_growth", "revenue_growth"}
	if _, err := correlationFactor(names, []config.CorrelationPair{{A: names[0], B: names[1], Rho: .9}, {A: names[0], B: names[2], Rho: .9}, {A: names[1], B: names[2], Rho: -.9}}); err == nil {
		t.Fatal("expected non-PSD correlation rejection")
	}
	if _, err := correlationFactor(names[:2], []config.CorrelationPair{{A: "wacc", B: "terminal_growth", Rho: .2}, {A: "terminal_growth", B: "wacc", Rho: .2}}); err == nil {
		t.Fatal("expected duplicate pair rejection")
	}
	factor, err := correlationFactor(names[:2], []config.CorrelationPair{{A: "wacc", B: "terminal_growth", Rho: .75}})
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		for j := 0; j < 2; j++ {
			covariance := 0.0
			for k := 0; k < 2; k++ {
				a, _ := factor.At(i, k)
				b, _ := factor.At(j, k)
				covariance += a * b
			}
			want := 1.0
			if i != j {
				want = .75
			}
			if math.Abs(covariance-want) > 1e-10 {
				t.Fatalf("factor covariance (%d,%d)=%g, want %g", i, j, covariance, want)
			}
		}
	}
	if _, err := correlationFactor(names[:2], []config.CorrelationPair{{A: "wacc", B: "terminal_growth", Rho: 1}}); err != nil {
		t.Fatalf("singular PSD correlation should be accepted: %v", err)
	}
	dcf := testDCFInputs()
	waccMean, waccSD, growthMean, growthSD := .1, .005, .02, .005
	singularConfig := config.MonteCarloValuationConfig{Simulations: 96, MaxRejectionRate: .2, Correlations: []config.CorrelationPair{{A: "wacc", B: "terminal_growth", Rho: 1}}, Distributions: map[string]config.DistributionSpec{
		"wacc": {Dist: config.DistNormal, Mean: &waccMean, SD: &waccSD}, "terminal_growth": {Dist: config.DistNormal, Mean: &growthMean, SD: &growthSD},
	}}
	if _, err := CalculateMonteCarloDCF(context.Background(), MonteCarloInputs{DCF: dcf, Config: singularConfig, Seed: 71, Workers: 2}); err != nil {
		t.Fatalf("Monte Carlo should accept singular PSD correlation: %v", err)
	}
	mean, sd := .005, .001
	cfg := config.MonteCarloValuationConfig{Simulations: 128, MaxRejectionRate: .1, Distributions: map[string]config.DistributionSpec{"wacc": {Dist: config.DistNormal, Mean: &mean, SD: &sd}}}
	got, err := CalculateMonteCarloDCF(context.Background(), MonteCarloInputs{DCF: dcf, Config: cfg, Seed: 8, Workers: 2})
	if err == nil || !strings.Contains(err.Error(), "rejected 128/128") {
		t.Fatalf("expected threshold diagnostic, got result=%+v err=%v", got, err)
	}
	mean, sd = .03, .01
	cfg.Simulations, cfg.MaxRejectionRate = 512, .5
	partial, err := CalculateMonteCarloDCF(context.Background(), MonteCarloInputs{DCF: dcf, Config: cfg, Seed: 8, Workers: 3})
	if err != nil {
		t.Fatal(err)
	}
	if partial.Rejected == 0 || partial.Rejected == partial.Simulations || partial.Summary.Count+partial.Rejected != partial.Simulations || math.Abs(partial.RejectionRate-float64(partial.Rejected)/float64(partial.Simulations)) > 1e-12 {
		t.Fatalf("partial rejections not accounted for: %+v", partial)
	}
	reasonTotal := 0
	for _, reason := range partial.RejectionReasons {
		reasonTotal += reason.Count
	}
	if reasonTotal != partial.Rejected {
		t.Fatalf("rejection reasons sum to %d, rejected=%d", reasonTotal, partial.Rejected)
	}
	if _, err := CalculateMonteCarloDCF(context.Background(), MonteCarloInputs{DCF: dcf, Config: config.MonteCarloValuationConfig{Simulations: MaxValuationSimulations + 1, Distributions: cfg.Distributions}}); err == nil {
		t.Fatal("expected simulation cap")
	}
	cancelled, cancel := context.WithCancel(context.Background())
	cancel()
	cfg.Simulations = 100_000
	if _, err := CalculateMonteCarloDCF(cancelled, MonteCarloInputs{DCF: dcf, Config: cfg, Seed: 1, Workers: 1}); err == nil {
		t.Fatal("expected context cancellation")
	}
}

func TestMonteCarloSummaryMarketProbabilityAndMetadata(t *testing.T) {
	dcf := testDCFInputs()
	mean, sd := .1, .005
	price := 0.0
	cfg := config.MonteCarloValuationConfig{Simulations: 257, MaxRejectionRate: .2, Distributions: map[string]config.DistributionSpec{"wacc": {Dist: config.DistNormal, Mean: &mean, SD: &sd}}}
	got, err := CalculateMonteCarloDCF(context.Background(), MonteCarloInputs{DCF: dcf, Config: cfg, Seed: 10, Workers: 3, MarketPrice: &price, RetainSamples: true})
	if err != nil {
		t.Fatal(err)
	}
	if got.Summary.Count != 257 || got.Summary.Mean <= 0 || got.Summary.StdDev <= 0 || got.Summary.P5 > got.Summary.P25 || got.Summary.P25 > got.Summary.P50 || got.Summary.P50 > got.Summary.P75 || got.Summary.P75 > got.Summary.P95 {
		t.Fatalf("invalid summary: %+v", got.Summary)
	}
	if got.Summary.ProbabilityAboveMarket == nil || *got.Summary.ProbabilityAboveMarket != 1 || len(got.Assumptions) != 1 || got.Assumptions[0] != "wacc" || len(got.Samples) != cfg.Simulations {
		t.Fatalf("market/metadata/retention contract: %+v", got)
	}
	sampleMean, _ := stats.Mean(got.Samples)
	sampleSD, _ := stats.SampleStdDev(got.Samples)
	p5, _ := stats.Quantile(got.Samples, .05)
	p25, _ := stats.Quantile(got.Samples, .25)
	p50, _ := stats.Quantile(got.Samples, .5)
	p75, _ := stats.Quantile(got.Samples, .75)
	p95, _ := stats.Quantile(got.Samples, .95)
	if math.Abs(got.Summary.Mean-sampleMean) > 1e-12 || math.Abs(got.Summary.StdDev-sampleSD) > 1e-12 || math.Abs(got.Summary.P5-p5) > 1e-12 || math.Abs(got.Summary.P25-p25) > 1e-12 || math.Abs(got.Summary.Median-p50) > 1e-12 || math.Abs(got.Summary.P50-p50) > 1e-12 || math.Abs(got.Summary.P75-p75) > 1e-12 || math.Abs(got.Summary.P95-p95) > 1e-12 {
		t.Fatalf("summary does not match independent sample statistics: %+v", got.Summary)
	}
	price = math.MaxFloat64
	aboveZero, err := CalculateMonteCarloDCF(context.Background(), MonteCarloInputs{DCF: dcf, Config: cfg, MarketPrice: &price, Seed: 10, Workers: 3})
	if err != nil || aboveZero.Summary.ProbabilityAboveMarket == nil || *aboveZero.Summary.ProbabilityAboveMarket != 0 || aboveZero.Samples != nil {
		t.Fatalf("market exceedance/summary-only contract: %+v %v", aboveZero, err)
	}
	if aboveZero.Summary.QuantileMethod != "histogram" || aboveZero.Summary.QuantileErrorBound <= 0 {
		t.Fatalf("summary-only run must report bounded histogram quantiles: %+v", aboveZero.Summary)
	}
	if math.Abs(aboveZero.Summary.Mean-got.Summary.Mean) > 1e-12 || math.Abs(aboveZero.Summary.StdDev-got.Summary.StdDev) > 1e-12 {
		t.Fatalf("streaming mean/stddev differ from exact retained path: %+v vs %+v", aboveZero.Summary, got.Summary)
	}
	for _, pair := range [][2]float64{{aboveZero.Summary.P5, got.Summary.P5}, {aboveZero.Summary.P25, got.Summary.P25}, {aboveZero.Summary.P50, got.Summary.P50}, {aboveZero.Summary.P75, got.Summary.P75}, {aboveZero.Summary.P95, got.Summary.P95}} {
		if math.Abs(pair[0]-pair[1]) > aboveZero.Summary.QuantileErrorBound+1e-12 {
			t.Fatalf("histogram quantile error exceeds reported bound: %v vs %v, bound %g", pair[0], pair[1], aboveZero.Summary.QuantileErrorBound)
		}
	}
	withoutMarket, err := CalculateMonteCarloDCF(context.Background(), MonteCarloInputs{DCF: dcf, Config: cfg, Seed: 10, Workers: 3})
	if err != nil || withoutMarket.Summary.ProbabilityAboveMarket != nil {
		t.Fatalf("market probability should be unavailable: %+v %v", withoutMarket, err)
	}
}

func TestMonteCarloDoesNotMutateBaseDCFInputs(t *testing.T) {
	dcf := testDCFInputs()
	before := cloneDCFInputs(dcf)
	waccMean, waccSD, growthMin, growthMax := .1, .005, .03, .07
	cfg := config.MonteCarloValuationConfig{Simulations: 64, MaxRejectionRate: .2, Distributions: map[string]config.DistributionSpec{
		"wacc":           {Dist: config.DistNormal, Mean: &waccMean, SD: &waccSD},
		"revenue_growth": {Dist: config.DistUniform, Min: &growthMin, Max: &growthMax},
	}}
	if _, err := CalculateMonteCarloDCF(context.Background(), MonteCarloInputs{DCF: dcf, Config: cfg, Seed: 31, Workers: 3}); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(dcf, before) {
		t.Fatal("Monte Carlo overrides mutated caller DCF inputs")
	}
}

func BenchmarkMonteCarloSummaryOnly100k(b *testing.B) {
	dcf := testDCFInputs()
	mean, sd := .1, .01
	cfg := config.MonteCarloValuationConfig{Simulations: 100_000, MaxRejectionRate: .2, Distributions: map[string]config.DistributionSpec{"wacc": {Dist: config.DistNormal, Mean: &mean, SD: &sd}}}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := CalculateMonteCarloDCF(context.Background(), MonteCarloInputs{DCF: dcf, Config: cfg, Seed: 99, Workers: 4}); err != nil {
			b.Fatal(err)
		}
	}
}

var zeroTiny = math.SmallestNonzeroFloat64
var huge = math.MaxFloat64
