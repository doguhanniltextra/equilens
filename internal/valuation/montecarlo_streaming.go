// Copyright 2026 doguhanniltextra
// SPDX-License-Identifier: Apache-2.0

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

// CalculateMonteCarloDCF evaluates deterministic draw chunks. Summary-only
// runs retain streaming moments and use a fixed-size histogram pass for
// approximate quantiles. The exact draw path is retained only on request.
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
	factor, err := correlationFactor(names, in.Config.Correlations)
	if err != nil {
		return MonteCarloResult{}, err
	}
	normal, _ := dist.NewNormal(0, 1)
	chunks, chunkErrs, err := parallel.MapChunks(ctx, n, monteCarloChunkSize, in.Workers, in.Seed, false, func(ctx context.Context, chunk parallel.Chunk, stream *rng.Stream) (monteCarloChunk, error) {
		return runMonteCarloChunk(ctx, in, names, factor, normal, chunk, stream, in.RetainSamples, true, nil)
	})
	if err != nil {
		return MonteCarloResult{}, err
	}
	if len(chunkErrs) != 0 {
		return MonteCarloResult{}, parallel.BatchError{Items: chunkErrs}
	}

	var aggregate stats.Welford
	var samples []float64
	if in.RetainSamples {
		samples = make([]float64, 0, n)
	}
	reasons := make(map[string]int)
	rejected, aboveMarket := 0, 0
	for _, chunk := range chunks {
		if err := aggregate.Merge(chunk.Stats); err != nil {
			return MonteCarloResult{}, err
		}
		if in.RetainSamples {
			samples = append(samples, chunk.Values...)
		}
		aboveMarket += chunk.AboveMarket
		for reason, count := range chunk.Reasons {
			reasons[reason] += count
			rejected += count
		}
	}
	rejectionRate := float64(rejected) / float64(n)
	if rejectionRate > maxReject {
		return MonteCarloResult{}, invalidDCF(fmt.Sprintf("rejected %d/%d draws (%.4f), exceeding allowed %.4f", rejected, n, rejectionRate, maxReject))
	}
	validCount := aggregate.Count()
	if validCount == 0 {
		return MonteCarloResult{}, invalidDCF("all Monte Carlo draws were rejected")
	}
	mean, err := aggregate.Mean()
	if err != nil {
		return MonteCarloResult{}, err
	}
	stddev := 0.0
	if validCount > 1 {
		stddev, err = aggregate.SampleStdDev()
		if err != nil {
			return MonteCarloResult{}, err
		}
	}

	quantiles := [5]float64{}
	quantileMethod, quantileErrorBound := "histogram", 0.0
	if in.RetainSamples {
		quantileMethod = "exact"
		for i, p := range []float64{.05, .25, .5, .75, .95} {
			quantiles[i], _ = stats.Quantile(samples, p)
		}
	} else {
		minValue, _ := aggregate.Min()
		maxValue, _ := aggregate.Max()
		quantiles, quantileErrorBound, err = monteCarloHistogramQuantiles(ctx, in, names, factor, normal, validCount, minValue, maxValue)
		if err != nil {
			return MonteCarloResult{}, err
		}
	}
	summary := MonteCarloSummary{
		Count: validCount, Mean: mean, Median: quantiles[2], StdDev: stddev,
		P5: quantiles[0], P25: quantiles[1], P50: quantiles[2], P75: quantiles[3], P95: quantiles[4],
		QuantileMethod: quantileMethod, QuantileErrorBound: quantileErrorBound,
	}
	if in.MarketPrice != nil {
		probability := float64(aboveMarket) / float64(validCount)
		summary.ProbabilityAboveMarket = &probability
	}
	reasonList := make([]RejectionCount, 0, len(reasons))
	for _, reason := range []string{"wacc_not_above_growth", "invalid_assumption", "invalid_dcf_draw", "distribution_error"} {
		if reasons[reason] > 0 {
			reasonList = append(reasonList, RejectionCount{Reason: reason, Count: reasons[reason]})
		}
	}
	result := MonteCarloResult{Summary: summary, Simulations: n, Rejected: rejected, RejectionRate: rejectionRate, RejectionReasons: reasonList, Assumptions: names, Seed: in.Seed, Workers: in.Workers}
	if in.RetainSamples {
		result.Samples = samples
	}
	return result, nil
}

func correlationFactor(names []string, pairs []config.CorrelationPair) (linalg.Matrix, error) {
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
	for _, pair := range pairs {
		i, okI := index[pair.A]
		j, okJ := index[pair.B]
		if !okI || !okJ || i == j || !finite(pair.Rho) || pair.Rho < -1 || pair.Rho > 1 {
			return linalg.Matrix{}, invalidDCF("correlation pair must reference two distinct configured assumptions with rho in [-1,1]")
		}
		key, reverse := [2]int{i, j}, [2]int{j, i}
		if seen[key] || seen[reverse] {
			return linalg.Matrix{}, invalidDCF("duplicate correlation pair")
		}
		seen[key] = true
		data[i*n+j], data[j*n+i] = pair.Rho, pair.Rho
	}
	matrix, err := linalg.NewMatrix(n, n, data)
	if err != nil {
		return linalg.Matrix{}, err
	}
	factor, err := linalg.PSDSquareRoot(matrix)
	if err != nil {
		return linalg.Matrix{}, invalidDCF(fmt.Sprintf("correlation matrix must be positive semidefinite: %v", err))
	}
	return factor, nil
}

func runMonteCarloChunk(ctx context.Context, in MonteCarloInputs, names []string, factor linalg.Matrix, normal dist.Normal, chunk parallel.Chunk, stream *rng.Stream, retainSamples, collectStats bool, visit func(float64)) (monteCarloChunk, error) {
	out := monteCarloChunk{Reasons: make(map[string]int)}
	if retainSamples {
		out.Values = make([]float64, 0, chunk.End-chunk.Start)
	}
	z, correlated := make([]float64, len(names)), make([]float64, len(names))
	for sim := chunk.Start; sim < chunk.End; sim++ {
		if sim&31 == 0 {
			select {
			case <-ctx.Done():
				return monteCarloChunk{}, ctx.Err()
			default:
			}
		}
		value, reason := monteCarloDraw(in, names, factor, normal, stream, z, correlated)
		if reason != "" {
			out.Reasons[reason]++
			continue
		}
		if collectStats {
			if err := out.Stats.Add(value); err != nil {
				return monteCarloChunk{}, err
			}
			if in.MarketPrice != nil && value > *in.MarketPrice {
				out.AboveMarket++
			}
		}
		if retainSamples {
			out.Values = append(out.Values, value)
		}
		if visit != nil {
			visit(value)
		}
	}
	return out, nil
}

func monteCarloDraw(in MonteCarloInputs, names []string, factor linalg.Matrix, normal dist.Normal, stream *rng.Stream, z, correlated []float64) (float64, string) {
	for i := range z {
		z[i] = stream.NormFloat64()
		correlated[i] = 0
	}
	for i := range names {
		for j := range z {
			a, _ := factor.At(i, j)
			correlated[i] += a * z[j]
		}
	}
	draw := in.DCF
	for i, name := range names {
		u, _ := normal.CDF(correlated[i])
		value, err := sampleConfigured(in.Config.Distributions[name], clampUnit(u))
		if err != nil {
			return 0, "distribution_error"
		}
		if err := setAssumption(&draw, name, value); err != nil {
			return 0, "invalid_assumption"
		}
	}
	if usesGordon(draw.Config.Terminal.Method) {
		rate := draw.DiscountRate
		if draw.CashFlow == CashFlowFCFE {
			rate = draw.CostOfEquity
		}
		if rate <= draw.Config.Terminal.Growth {
			return 0, "wacc_not_above_growth"
		}
	}
	result, err := calculateDCF(draw, false)
	if err != nil {
		return 0, "invalid_dcf_draw"
	}
	return result.Valuation.PerShare, ""
}

func monteCarloHistogramQuantiles(ctx context.Context, in MonteCarloInputs, names []string, factor linalg.Matrix, normal dist.Normal, validCount int, minValue, maxValue float64) ([5]float64, float64, error) {
	var quantiles [5]float64
	if minValue == maxValue {
		for i := range quantiles {
			quantiles[i] = minValue
		}
		return quantiles, 0, nil
	}
	scale := math.Max(math.Abs(minValue), math.Abs(maxValue))
	minScaled, maxScaled := minValue/scale, maxValue/scale
	spanScaled := maxScaled - minScaled
	if spanScaled <= 0 || !finite(spanScaled) {
		return quantiles, 0, invalidDCF("Monte Carlo value range cannot be represented by bounded histogram")
	}
	widthScaled := spanScaled / float64(monteCarloHistogramBins)
	errorBound := widthScaled * scale / 2
	ulp := math.Max(floatSpacing(minValue), floatSpacing(maxValue))
	errorBound += ulp
	if widthScaled == 0 {
		// Keep the bound conservative when subnormal spacing underflows at the
		// chosen bin resolution.
		errorBound = maxValue/2 - minValue/2 + ulp
	}
	counts := make([]int, monteCarloHistogramBins)
	for index, start := 0, 0; start < in.Config.Simulations; index, start = index+1, start+monteCarloChunkSize {
		end := start + monteCarloChunkSize
		if end > in.Config.Simulations {
			end = in.Config.Simulations
		}
		chunk := parallel.Chunk{Index: index, Start: start, End: end}
		stream := rng.NewChunkStream(in.Seed, uint64(index))
		_, err := runMonteCarloChunk(ctx, in, names, factor, normal, chunk, stream, false, false, func(value float64) {
			bin := int((value/scale - minScaled) / spanScaled * float64(monteCarloHistogramBins))
			if bin < 0 {
				bin = 0
			}
			if bin >= monteCarloHistogramBins {
				bin = monteCarloHistogramBins - 1
			}
			counts[bin]++
		})
		if err != nil {
			return quantiles, 0, err
		}
	}
	if countHistogram(counts) != validCount {
		return quantiles, 0, invalidDCF("Monte Carlo histogram replay did not match the valid draw count")
	}
	for i, p := range []float64{.05, .25, .5, .75, .95} {
		quantiles[i] = histogramQuantile(counts, p, validCount, minScaled, widthScaled, scale)
	}
	if !finite(errorBound) {
		return quantiles, 0, invalidDCF("Monte Carlo histogram error bound is not finite")
	}
	return quantiles, errorBound, nil
}

func countHistogram(counts []int) int {
	total := 0
	for _, count := range counts {
		total += count
	}
	return total
}

func histogramQuantile(counts []int, p float64, total int, minScaled, widthScaled, scale float64) float64 {
	rank := p * float64(total-1)
	valueAt := func(target int) float64 {
		cumulative := 0
		for bin, count := range counts {
			cumulative += count
			if cumulative > target {
				return (minScaled + (float64(bin)+.5)*widthScaled) * scale
			}
		}
		return (minScaled + (float64(monteCarloHistogramBins)-.5)*widthScaled) * scale
	}
	loRank, hiRank := int(math.Floor(rank)), int(math.Ceil(rank))
	lo, hi := valueAt(loRank), valueAt(hiRank)
	return lo + (hi-lo)*(rank-float64(loRank))
}

func floatSpacing(value float64) float64 {
	next := math.Nextafter(value, math.Inf(1))
	if math.IsInf(next, 1) {
		next = math.Nextafter(value, math.Inf(-1))
	}
	return math.Abs(next - value)
}
