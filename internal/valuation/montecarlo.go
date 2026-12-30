// Copyright 2026 doguhanniltextra
// SPDX-License-Identifier: Apache-2.0

package valuation

import (
	"fmt"
	"math"

	"github.com/equilens/equilens/internal/config"
	"github.com/equilens/equilens/internal/mathx/dist"
	"github.com/equilens/equilens/internal/mathx/stats"
)

const (
	monteCarloChunkSize     = 4096
	monteCarloHistogramBins = 8192
	MaxValuationSimulations = 1_000_000
)

// MonteCarloInputs combines a base DCF model with typed distribution and
// correlation assumptions. Seed and fixed chunk size determine random streams;
// Workers only control scheduling. MarketPrice is optional and must use the
// same currency as the DCF.
type MonteCarloInputs struct {
	DCF           DCFInputs
	Config        config.MonteCarloValuationConfig
	Seed          uint64
	Workers       int
	MarketPrice   *float64
	RetainSamples bool
}

// MonteCarloSummary contains distribution statistics of valid per-share draws.
type MonteCarloSummary struct {
	Count                  int      `json:"count"`
	Mean                   float64  `json:"mean"`
	Median                 float64  `json:"median"`
	StdDev                 float64  `json:"stddev"`
	P5                     float64  `json:"p5"`
	P25                    float64  `json:"p25"`
	P50                    float64  `json:"p50"`
	P75                    float64  `json:"p75"`
	P95                    float64  `json:"p95"`
	ProbabilityAboveMarket *float64 `json:"probability_above_market,omitempty"`
	QuantileMethod         string   `json:"quantile_method"`
	QuantileErrorBound     float64  `json:"quantile_error_bound"`
}

// MonteCarloResult reports valid and rejected draws, stable assumptions order,
// optional retained samples and aggregate statistics.
type MonteCarloResult struct {
	Summary          MonteCarloSummary `json:"summary"`
	Simulations      int               `json:"simulations"`
	Rejected         int               `json:"rejected"`
	RejectionRate    float64           `json:"rejection_rate"`
	RejectionReasons []RejectionCount  `json:"rejection_reasons,omitempty"`
	Assumptions      []string          `json:"assumptions"`
	Seed             uint64            `json:"seed"`
	Workers          int               `json:"workers"`
	Samples          []float64         `json:"samples,omitempty"`
}

// RejectionCount gives the number of draws rejected for one stable reason code.
type RejectionCount struct {
	Reason string `json:"reason"`
	Count  int    `json:"count"`
}
type monteCarloChunk struct {
	Values      []float64
	Stats       stats.Welford
	Reasons     map[string]int
	AboveMarket int
}

func validateAssumptionName(name string, in DCFInputs) error {
	switch name {
	case "wacc", "discount_rate":
		if in.CashFlow == CashFlowFCFE {
			return invalidDCF("FCFE Monte Carlo uses cost_of_equity as the discount_rate assumption")
		}
	case "cost_of_equity":
		if in.CashFlow != CashFlowFCFE {
			return invalidDCF("cost_of_equity assumption is only valid for FCFE")
		}
	case "terminal_growth", "exit_multiple", "revenue_growth", "ebit_margin", "capex_to_sales", "nwc_to_sales":
	default:
		return invalidDCF(fmt.Sprintf("unsupported Monte Carlo DCF assumption %q", name))
	}
	return nil
}
func validateDistribution(s config.DistributionSpec) error {
	if err := s.Dist.Validate(); err != nil {
		return err
	}
	finitePtr := func(p *float64) bool { return p != nil && finite(*p) }
	switch s.Dist {
	case config.DistNormal:
		if !finitePtr(s.Mean) || !finitePtr(s.SD) || *s.SD <= 0 {
			return invalidDCF("normal requires finite mean and positive sd")
		}
		if (s.Min == nil) != (s.Max == nil) {
			return invalidDCF("truncated normal requires both min and max")
		}
		if s.Min != nil && (!finite(*s.Min) || !finite(*s.Max) || *s.Min >= *s.Max) {
			return invalidDCF("truncated normal requires finite min < max")
		}
	case config.DistTriangular:
		if !finitePtr(s.Min) || !finitePtr(s.Mode) || !finitePtr(s.Max) || *s.Min >= *s.Mode || *s.Mode > *s.Max {
			return invalidDCF("triangular requires finite min < mode <= max")
		}
	case config.DistUniform:
		if !finitePtr(s.Min) || !finitePtr(s.Max) || *s.Min >= *s.Max {
			return invalidDCF("uniform requires finite min < max")
		}
	case config.DistLognormal:
		if !finitePtr(s.Mean) || !finitePtr(s.SD) || *s.Mean <= 0 || *s.SD <= 0 {
			return invalidDCF("lognormal requires positive arithmetic mean and sd")
		}
		if _, _, err := lognormalParams(*s.Mean, *s.SD); err != nil {
			return err
		}
	case config.DistBeta:
		if !finitePtr(s.Alpha) || !finitePtr(s.Beta) || *s.Alpha <= 0 || *s.Beta <= 0 {
			return invalidDCF("beta requires positive alpha and beta")
		}
		if !finite(*s.Alpha+*s.Beta) || !finite(lgamma(*s.Alpha)) || !finite(lgamma(*s.Beta)) || !finite(lgamma(*s.Alpha+*s.Beta)) {
			return invalidDCF("beta shape parameters are too large for stable evaluation")
		}
		if (s.Min == nil) != (s.Max == nil) {
			return invalidDCF("beta support requires both min and max")
		}
		if s.Min != nil && (!finite(*s.Min) || !finite(*s.Max) || *s.Min >= *s.Max) {
			return invalidDCF("beta support requires finite min < max")
		}
	}
	return nil
}
func sampleConfigured(s config.DistributionSpec, u float64) (float64, error) {
	switch s.Dist {
	case config.DistNormal:
		n, _ := dist.NewNormal(*s.Mean, *s.SD)
		if s.Min == nil {
			return n.InvCDF(u)
		}
		lo, _ := n.CDF(*s.Min)
		hi, _ := n.CDF(*s.Max)
		return n.InvCDF(lo + u*(hi-lo))
	case config.DistUniform:
		return *s.Min + u*(*s.Max-*s.Min), nil
	case config.DistTriangular:
		a, c, b := *s.Min, *s.Mode, *s.Max
		split := (c - a) / (b - a)
		if u < split {
			return a + math.Sqrt(u*(b-a)*(c-a)), nil
		}
		return b - math.Sqrt((1-u)*(b-a)*(b-c)), nil
	case config.DistLognormal:
		mu, sigma, err := lognormalParams(*s.Mean, *s.SD)
		if err != nil {
			return 0, err
		}
		n, _ := dist.NewNormal(mu, sigma)
		z, err := n.InvCDF(u)
		return math.Exp(z), err
	case config.DistBeta:
		a, b := 0.0, 1.0
		if s.Min != nil {
			a, b = *s.Min, *s.Max
		}
		v, err := betaQuantile(u, *s.Alpha, *s.Beta)
		return a + v*(b-a), err
	default:
		return 0, fmt.Errorf("unsupported distribution %q", s.Dist)
	}
}

// lognormalParams converts arithmetic mean and standard deviation into the
// underlying normal parameters without overflowing the coefficient of variation.
func lognormalParams(mean, sd float64) (mu, sigma float64, err error) {
	logCV := math.Log(sd) - math.Log(mean)
	logVariance := 2 * logCV
	variance := logVariance
	if logVariance < 700 {
		variance = math.Log1p(math.Exp(logVariance))
	}
	sigma = math.Sqrt(variance)
	mu = math.Log(mean) - variance/2
	if !finite(mu) || !finite(sigma) || sigma <= 0 {
		return 0, 0, invalidDCF("lognormal parameters are outside the stable numeric range")
	}
	return mu, sigma, nil
}
func betaQuantile(p, a, b float64) (float64, error) {
	lo, hi := 0.0, 1.0
	for i := 0; i < 100; i++ {
		mid := (lo + hi) / 2
		if regularizedBeta(mid, a, b) < p {
			lo = mid
		} else {
			hi = mid
		}
	}
	v := (lo + hi) / 2
	if !finite(v) {
		return 0, invalidDCF("beta quantile is not finite")
	}
	return v, nil
}
func regularizedBeta(x, a, b float64) float64 {
	if x <= 0 {
		return 0
	}
	if x >= 1 {
		return 1
	}
	bt := math.Exp(lgamma(a+b) - lgamma(a) - lgamma(b) + a*math.Log(x) + b*math.Log1p(-x))
	if x < (a+1)/(a+b+2) {
		return bt * betaFraction(a, b, x) / a
	}
	return 1 - bt*betaFraction(b, a, 1-x)/b
}
func betaFraction(a, b, x float64) float64 {
	qab := a + b
	qap := a + 1
	qam := a - 1
	c := 1.0
	d := 1 - qab*x/qap
	if math.Abs(d) < 1e-300 {
		d = 1e-300
	}
	d = 1 / d
	h := d
	for m := 1; m <= 200; m++ {
		mf := float64(m)
		m2 := 2 * mf
		aa := mf * (b - mf) * x / ((qam + m2) * (a + m2))
		d = 1 + aa*d
		if math.Abs(d) < 1e-300 {
			d = 1e-300
		}
		c = 1 + aa/c
		if math.Abs(c) < 1e-300 {
			c = 1e-300
		}
		d = 1 / d
		h *= d * c
		aa = -(a + mf) * (qab + mf) * x / ((a + m2) * (qap + m2))
		d = 1 + aa*d
		if math.Abs(d) < 1e-300 {
			d = 1e-300
		}
		c = 1 + aa/c
		if math.Abs(c) < 1e-300 {
			c = 1e-300
		}
		d = 1 / d
		delta := d * c
		h *= delta
		if math.Abs(delta-1) < 3e-14 {
			break
		}
	}
	return h
}
func lgamma(x float64) float64 { v, _ := math.Lgamma(x); return v }
func clampUnit(u float64) float64 {
	const edge = 1e-15
	if u < edge {
		return edge
	}
	if u > 1-edge {
		return 1 - edge
	}
	return u
}
func usesGordon(method config.TerminalMethod) bool {
	return method == config.TerminalGordon || method == config.TerminalBoth
}
