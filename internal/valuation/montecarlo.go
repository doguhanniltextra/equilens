package valuation

import (
	"context"
	"fmt"
	"math"
	"sort"

	"github.com/equilens/equilens/internal/config"
	"github.com/equilens/equilens/internal/mathx/dist"
	"github.com/equilens/equilens/internal/mathx/linalg"
	"github.com/equilens/equilens/internal/mathx/parallel"
	"github.com/equilens/equilens/internal/mathx/rng"
	"github.com/equilens/equilens/internal/mathx/stats"
)

const (
	monteCarloChunkSize     = 256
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
	Values  []float64
	Reasons map[string]int
}

// CalculateMonteCarloDCF samples configured assumptions through a Gaussian
// copula, evaluates DCF draws in deterministic fixed chunks, and calculates
// exact quantiles from the bounded valid-value sample. Invalid draws are counted;
// exceeding MaxRejectionRate returns an error without a misleading summary.
func CalculateMonteCarloDCF(ctx context.Context, in MonteCarloInputs) (MonteCarloResult, error) {
	if err := validateDCFInputs(in.DCF); err != nil {
		return MonteCarloResult{}, err
	}
	n := in.Config.Simulations
	if n < 1 || n > MaxValuationSimulations {
		return MonteCarloResult{}, invalidDCF(fmt.Sprintf("simulations must be in [1,%d]", MaxValuationSimulations))
	}
	if len(in.Config.Distributions) == 0 {
		return MonteCarloResult{}, invalidDCF("at least one Monte Carlo distribution is required")
	}
	if in.MarketPrice != nil && (!finite(*in.MarketPrice) || *in.MarketPrice < 0) {
		return MonteCarloResult{}, invalidDCF("market price must be finite and non-negative")
	}
	maxReject := in.Config.MaxRejectionRate
	if maxReject == 0 {
		maxReject = .05
	}
	if !finite(maxReject) || maxReject < 0 || maxReject >= 1 {
		return MonteCarloResult{}, invalidDCF("maximum rejection rate must be in [0,1)")
	}
	names := make([]string, 0, len(in.Config.Distributions))
	for name := range in.Config.Distributions {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		if err := validateAssumptionName(name, in.DCF); err != nil {
			return MonteCarloResult{}, err
		}
		if err := validateDistribution(in.Config.Distributions[name]); err != nil {
			return MonteCarloResult{}, fmt.Errorf("distribution %s: %w", name, err)
		}
	}
	lower, err := correlationCholesky(names, in.Config.Correlations)
	if err != nil {
		return MonteCarloResult{}, err
	}
	normal, _ := dist.NewNormal(0, 1)
	chunks, chunkErrs, err := parallel.MapChunks(ctx, n, monteCarloChunkSize, in.Workers, in.Seed, false, func(ctx context.Context, chunk parallel.Chunk, stream *rng.Stream) (monteCarloChunk, error) {
		out := monteCarloChunk{Values: make([]float64, 0, chunk.End-chunk.Start), Reasons: make(map[string]int)}
		for sim := chunk.Start; sim < chunk.End; sim++ {
			if sim&31 == 0 {
				select {
				case <-ctx.Done():
					return monteCarloChunk{}, ctx.Err()
				default:
				}
			}
			z := make([]float64, len(names))
			for i := range z {
				z[i] = stream.NormFloat64()
			}
			correlated := make([]float64, len(names))
			for i := range names {
				for j := 0; j <= i; j++ {
					a, _ := lower.At(i, j)
					correlated[i] += a * z[j]
				}
			}
			draw := cloneDCFInputs(in.DCF)
			invalid := false
			for i, name := range names {
				u, _ := normal.CDF(correlated[i])
				u = clampUnit(u)
				value, e := sampleConfigured(in.Config.Distributions[name], u)
				if e != nil {
					out.Reasons["distribution_error"]++
					invalid = true
					break
				}
				if e = setAssumption(&draw, name, value); e != nil {
					out.Reasons["invalid_assumption"]++
					invalid = true
					break
				}
			}
			if invalid {
				continue
			}
			if usesGordon(draw.Config.Terminal.Method) {
				rate := draw.DiscountRate
				if draw.CashFlow == CashFlowFCFE {
					rate = draw.CostOfEquity
				}
				if rate <= draw.Config.Terminal.Growth {
					out.Reasons["wacc_not_above_growth"]++
					continue
				}
			}
			value, e := CalculateDCF(draw)
			if e != nil {
				out.Reasons["invalid_dcf_draw"]++
				continue
			}
			out.Values = append(out.Values, value.Valuation.PerShare)
		}
		return out, nil
	})
	if err != nil {
		return MonteCarloResult{}, err
	}
	if len(chunkErrs) > 0 {
		return MonteCarloResult{}, parallel.BatchError{Items: chunkErrs}
	}
	values := make([]float64, 0, n)
	reasons := make(map[string]int)
	rejected := 0
	for _, chunk := range chunks {
		values = append(values, chunk.Values...)
		for reason, count := range chunk.Reasons {
			reasons[reason] += count
			rejected += count
		}
	}
	rate := float64(rejected) / float64(n)
	if rate > maxReject {
		return MonteCarloResult{}, invalidDCF(fmt.Sprintf("rejected %d/%d draws (%.4f), exceeding allowed %.4f", rejected, n, rate, maxReject))
	}
	if len(values) == 0 {
		return MonteCarloResult{}, invalidDCF("all Monte Carlo draws were rejected")
	}
	mean, err := stats.Mean(values)
	if err != nil {
		return MonteCarloResult{}, err
	}
	sd := 0.0
	if len(values) > 1 {
		sd, err = stats.SampleStdDev(values)
		if err != nil {
			return MonteCarloResult{}, err
		}
	}
	quant := func(p float64) float64 { v, _ := stats.Quantile(values, p); return v }
	summary := MonteCarloSummary{Count: len(values), Mean: mean, Median: quant(.5), StdDev: sd, P5: quant(.05), P25: quant(.25), P50: quant(.5), P75: quant(.75), P95: quant(.95)}
	if in.MarketPrice != nil {
		above := 0
		for _, v := range values {
			if v > *in.MarketPrice {
				above++
			}
		}
		p := float64(above) / float64(len(values))
		summary.ProbabilityAboveMarket = &p
	}
	reasonList := make([]RejectionCount, 0, len(reasons))
	for _, reason := range []string{"wacc_not_above_growth", "invalid_assumption", "invalid_dcf_draw", "distribution_error"} {
		if reasons[reason] > 0 {
			reasonList = append(reasonList, RejectionCount{Reason: reason, Count: reasons[reason]})
		}
	}
	result := MonteCarloResult{Summary: summary, Simulations: n, Rejected: rejected, RejectionRate: rate, RejectionReasons: reasonList, Assumptions: names, Seed: in.Seed, Workers: in.Workers}
	if in.RetainSamples {
		result.Samples = append([]float64(nil), values...)
	}
	return result, nil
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
	case config.DistBeta:
		if !finitePtr(s.Alpha) || !finitePtr(s.Beta) || *s.Alpha <= 0 || *s.Beta <= 0 {
			return invalidDCF("beta requires positive alpha and beta")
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
func correlationCholesky(names []string, pairs []config.CorrelationPair) (linalg.Matrix, error) {
	n := len(names)
	data := make([]float64, n*n)
	for i := 0; i < n; i++ {
		data[i*n+i] = 1
	}
	index := make(map[string]int, n)
	for i, name := range names {
		index[name] = i
	}
	seen := make(map[[2]int]bool)
	for _, p := range pairs {
		i, okA := index[p.A]
		j, okB := index[p.B]
		if !okA || !okB || i == j || !finite(p.Rho) || p.Rho < -1 || p.Rho > 1 {
			return linalg.Matrix{}, invalidDCF("correlation pair must reference two distinct configured assumptions with rho in [-1,1]")
		}
		key := [2]int{i, j}
		reverse := [2]int{j, i}
		if seen[key] || seen[reverse] {
			return linalg.Matrix{}, invalidDCF("duplicate correlation pair")
		}
		seen[key] = true
		data[i*n+j] = p.Rho
		data[j*n+i] = p.Rho
	}
	matrix, err := linalg.NewMatrix(n, n, data)
	if err != nil {
		return linalg.Matrix{}, err
	}
	return linalg.Cholesky(matrix)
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
		variance := math.Log1p((*s.SD / *s.Mean) * (*s.SD / *s.Mean))
		sigma := math.Sqrt(variance)
		mu := math.Log(*s.Mean) - variance/2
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
