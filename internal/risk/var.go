// Copyright 2026 doguhanniltextra
// SPDX-License-Identifier: Apache-2.0

package risk

import (
	"context"
	"fmt"
	"math"
	"slices"
	"sort"

	"github.com/equilens/equilens/internal/config"
	"github.com/equilens/equilens/internal/fin"
	"github.com/equilens/equilens/internal/mathx/dist"
	"github.com/equilens/equilens/internal/mathx/linalg"
	"github.com/equilens/equilens/internal/mathx/parallel"
	"github.com/equilens/equilens/internal/mathx/rng"
	"github.com/equilens/equilens/internal/mathx/stats"
)

const (
	// DefaultMCChunkSize is the default simulation batch size for Monte Carlo VaR/ES.
	DefaultMCChunkSize = 1024
	// MaxMCSimulations bounds memory and runtime for Monte Carlo VaR/ES.
	MaxMCSimulations = 2_000_000
)

// VaRESPoint holds VaR and Expected Shortfall for a single confidence level.
//
// Sign convention: VaR and ES are positive loss fractions (e.g., VaR = 0.03 means
// a 3% loss threshold exceeded with probability alpha = 1 - Confidence). When
// PortfolioValue > 0, VaRMonetary and ESMonetary equal VaR/ES times PortfolioValue.
type VaRESPoint struct {
	Confidence  float64 `json:"confidence" yaml:"confidence"`
	Alpha       float64 `json:"alpha" yaml:"alpha"`
	VaR         float64 `json:"var" yaml:"var"`
	ES          float64 `json:"es" yaml:"es"`
	HasES       bool    `json:"has_es" yaml:"has_es"`
	VaRMonetary float64 `json:"var_monetary,omitempty" yaml:"var_monetary,omitempty"`
	ESMonetary  float64 `json:"es_monetary,omitempty" yaml:"es_monetary,omitempty"`
	TailCount   int     `json:"tail_count,omitempty" yaml:"tail_count,omitempty"`
}

// VaRESResult holds sorted VaR/ES results for one method along with methodology
// metadata and explicit caveats/warnings.
type VaRESResult struct {
	Method         config.VarMethod `json:"method" yaml:"method"`
	HorizonDays    int              `json:"horizon_days" yaml:"horizon_days"`
	PortfolioValue float64          `json:"portfolio_value,omitempty" yaml:"portfolio_value,omitempty"`
	Observations   int              `json:"observations" yaml:"observations"`
	Points         []VaRESPoint     `json:"points" yaml:"points"`
	Warnings       []fin.Warning    `json:"warnings,omitempty" yaml:"warnings,omitempty"`
}

// OverlappingHorizonReturns constructs overlapping h-day cumulative returns from
// a return series. Simple returns compound as prod(1+r)-1; log returns sum as
// sum(r). Output length is len(series.Points) - horizon + 1.
func OverlappingHorizonReturns(series ReturnSeries, horizon int) ([]float64, error) {
	if err := series.Kind.Validate(); err != nil {
		return nil, err
	}
	if horizon < 1 {
		return nil, fmt.Errorf("%w: horizon must be >= 1", ErrInvalidInput)
	}
	n := len(series.Points)
	if n < horizon {
		return nil, fmt.Errorf("%w: need at least %d returns for horizon %d, got %d", ErrInsufficientData, horizon, horizon, n)
	}
	for i, p := range series.Points {
		if !isFinite(p.Value) {
			return nil, fmt.Errorf("%w: return at index %d", ErrNonFinite, i)
		}
	}

	outLen := n - horizon + 1
	out := make([]float64, outLen)
	for i := 0; i < outLen; i++ {
		switch series.Kind {
		case ReturnSimple:
			prod := 1.0
			for j := 0; j < horizon; j++ {
				prod *= 1.0 + series.Points[i+j].Value
			}
			out[i] = prod - 1.0
		case ReturnLog:
			sum := 0.0
			c := 0.0
			for j := 0; j < horizon; j++ {
				v := series.Points[i+j].Value
				t := sum + v
				if math.Abs(sum) >= math.Abs(v) {
					c += (sum - t) + v
				} else {
					c += (v - t) + sum
				}
				sum = t
			}
			out[i] = sum + c
		}
		if !isFinite(out[i]) {
			return nil, fmt.Errorf("%w: overlapping horizon return at index %d", ErrNonFinite, i)
		}
	}
	return out, nil
}

// HistoricalVaRES computes empirical VaR and ES from historical returns at each
// requested confidence level (returned sorted ascending). For horizon > 1,
// overlapping cumulative windows are used and an informational warning is emitted.
//
// Quantile method: Hyndman & Fan Type 7 linear interpolation via stats.Quantile.
// ES tail policy: inclusive (all observations with r <= -VaR).
func HistoricalVaRES(series ReturnSeries, confidences []float64, horizon int, portfolioValue float64) (VaRESResult, error) {
	sortedConf, err := validateVaRInputs(confidences, horizon, portfolioValue)
	if err != nil {
		return VaRESResult{}, err
	}
	hReturns, err := OverlappingHorizonReturns(series, horizon)
	if err != nil {
		return VaRESResult{}, err
	}
	if len(hReturns) < 2 {
		return VaRESResult{}, fmt.Errorf("%w: historical VaR/ES requires at least 2 horizon observations, got %d", ErrInsufficientData, len(hReturns))
	}

	warnings := append([]fin.Warning(nil), series.Warnings...)
	if horizon > 1 {
		warnings = append(warnings, fin.Warning{
			Code:     "HISTORICAL_OVERLAPPING_WINDOWS",
			Message:  fmt.Sprintf("multi-day historical VaR/ES uses overlapping %d-day windows; observations are autocorrelated", horizon),
			Severity: fin.SeverityInfo,
		})
	}

	points, err := empiricalVaRES(hReturns, sortedConf, portfolioValue)
	if err != nil {
		return VaRESResult{}, err
	}
	return VaRESResult{
		Method:         config.VarHistorical,
		HorizonDays:    horizon,
		PortfolioValue: portfolioValue,
		Observations:   len(hReturns),
		Points:         points,
		Warnings:       warnings,
	}, nil
}

// ParametricNormalVaRES computes closed-form normal VaR and ES using sample mean
// and standard deviation of returns, scaled to horizon using mu*h and sigma*sqrt(h).
func ParametricNormalVaRES(returns []float64, confidences []float64, horizon int, portfolioValue float64) (VaRESResult, error) {
	if _, err := validateVaRInputs(confidences, horizon, portfolioValue); err != nil {
		return VaRESResult{}, err
	}
	if len(returns) < 2 {
		return VaRESResult{}, fmt.Errorf("%w: parametric VaR/ES requires at least 2 returns", ErrInsufficientData)
	}
	mu, err := stats.Mean(returns)
	if err != nil {
		return VaRESResult{}, err
	}
	sd, err := stats.SampleStdDev(returns)
	if err != nil {
		return VaRESResult{}, err
	}
	return ParametricNormalVaRESFromParams(mu, sd, confidences, horizon, portfolioValue, len(returns))
}

// ParametricNormalVaRESFromParams computes closed-form normal VaR and ES from
// explicit daily mean and standard deviation:
//
//	VaR_alpha = -(mu*h + z_alpha * sigma*sqrt(h))
//	ES_alpha  = -mu*h + sigma*sqrt(h) * phi(z_alpha) / alpha
//
// where z_alpha = Phi^{-1}(alpha) and alpha = 1 - confidence.
func ParametricNormalVaRESFromParams(dailyMean, dailyStdDev float64, confidences []float64, horizon int, portfolioValue float64, observations int) (VaRESResult, error) {
	sortedConf, err := validateVaRInputs(confidences, horizon, portfolioValue)
	if err != nil {
		return VaRESResult{}, err
	}
	if !isFinite(dailyMean) || !isFinite(dailyStdDev) {
		return VaRESResult{}, fmt.Errorf("%w: mean and stdDev must be finite", ErrNonFinite)
	}
	if dailyStdDev < 0 {
		return VaRESResult{}, fmt.Errorf("%w: stdDev must be non-negative", ErrInvalidInput)
	}

	stdNorm, err := dist.NewNormal(0, 1)
	if err != nil {
		return VaRESResult{}, err
	}

	var warnings []fin.Warning
	if horizon > 1 {
		warnings = append(warnings, sqrtTimeCaveatWarning(horizon))
	}

	muH := dailyMean * float64(horizon)
	sigH := dailyStdDev * math.Sqrt(float64(horizon))

	points := make([]VaRESPoint, len(sortedConf))
	for i, conf := range sortedConf {
		alpha := 1.0 - conf
		zAlpha, err := stdNorm.InvCDF(alpha)
		if err != nil {
			return VaRESResult{}, err
		}
		pdfZ, err := stdNorm.PDF(zAlpha)
		if err != nil {
			return VaRESResult{}, err
		}
		varLoss := -(muH + zAlpha*sigH)
		esLoss := -muH + sigH*(pdfZ/alpha)
		points[i] = VaRESPoint{
			Confidence:  conf,
			Alpha:       alpha,
			VaR:         varLoss,
			ES:          esLoss,
			HasES:       true,
			VaRMonetary: varLoss * portfolioValue,
			ESMonetary:  esLoss * portfolioValue,
		}
	}

	return VaRESResult{
		Method:         config.VarParametric,
		HorizonDays:    horizon,
		PortfolioValue: portfolioValue,
		Observations:   observations,
		Points:         points,
		Warnings:       warnings,
	}, nil
}

// CornishFisherVaRES computes fourth-order Cornish-Fisher VaR adjusted for
// sample skewness and excess kurtosis. Closed-form ES is not defined for the
// Cornish-Fisher expansion, so HasES is false. Validity warnings are emitted
// for extreme moments or non-monotone quantiles across confidence levels.
func CornishFisherVaRES(returns []float64, confidences []float64, horizon int, portfolioValue float64) (VaRESResult, error) {
	sortedConf, err := validateVaRInputs(confidences, horizon, portfolioValue)
	if err != nil {
		return VaRESResult{}, err
	}
	if len(returns) < 4 {
		return VaRESResult{}, fmt.Errorf("%w: Cornish-Fisher VaR requires at least 4 returns", ErrInsufficientData)
	}
	mu, err := stats.Mean(returns)
	if err != nil {
		return VaRESResult{}, err
	}
	sd, err := stats.SampleStdDev(returns)
	if err != nil {
		return VaRESResult{}, err
	}
	if sd == 0 {
		return VaRESResult{}, fmt.Errorf("%w: Cornish-Fisher VaR requires non-zero variance", ErrZeroVariance)
	}
	skew, err := stats.Skewness(returns)
	if err != nil {
		return VaRESResult{}, err
	}
	kurt, err := stats.ExcessKurtosis(returns)
	if err != nil {
		return VaRESResult{}, err
	}

	stdNorm, err := dist.NewNormal(0, 1)
	if err != nil {
		return VaRESResult{}, err
	}

	var warnings []fin.Warning
	if horizon > 1 {
		warnings = append(warnings, sqrtTimeCaveatWarning(horizon))
	}
	if math.Abs(skew) > 3.0 || math.Abs(kurt) > 10.0 {
		warnings = append(warnings, fin.Warning{
			Code:     "CORNISH_FISHER_EXTREME_MOMENTS",
			Message:  fmt.Sprintf("extreme skewness (%g) or excess kurtosis (%g) may invalidate Cornish-Fisher expansion", skew, kurt),
			Severity: fin.SeverityWarn,
		})
	}

	muH := mu * float64(horizon)
	sigH := sd * math.Sqrt(float64(horizon))

	points := make([]VaRESPoint, len(sortedConf))
	nonMonotone := false
	for i, conf := range sortedConf {
		alpha := 1.0 - conf
		z, err := stdNorm.InvCDF(alpha)
		if err != nil {
			return VaRESResult{}, err
		}
		z2 := z * z
		z3 := z2 * z
		zCF := z + ((z2-1.0)/6.0)*skew + ((z3-3.0*z)/24.0)*kurt - ((2.0*z3-5.0*z)/36.0)*(skew*skew)
		varLoss := -(muH + zCF*sigH)
		if i > 0 && varLoss < points[i-1].VaR {
			nonMonotone = true
		}
		points[i] = VaRESPoint{
			Confidence:  conf,
			Alpha:       alpha,
			VaR:         varLoss,
			HasES:       false,
			VaRMonetary: varLoss * portfolioValue,
		}
	}

	if nonMonotone {
		warnings = append(warnings, fin.Warning{
			Code:     "CORNISH_FISHER_NON_MONOTONE",
			Message:  "Cornish-Fisher VaR decreased at a higher confidence level; expansion is unreliable for these moments",
			Severity: fin.SeverityWarn,
		})
	}
	warnings = append(warnings, fin.Warning{
		Code:     "CORNISH_FISHER_ES_UNAVAILABLE",
		Message:  "closed-form Expected Shortfall is not defined for Cornish-Fisher expansion; use historical or Monte Carlo ES",
		Severity: fin.SeverityInfo,
	})

	return VaRESResult{
		Method:         config.VarCornishFisher,
		HorizonDays:    horizon,
		PortfolioValue: portfolioValue,
		Observations:   len(returns),
		Points:         points,
		Warnings:       warnings,
	}, nil
}

// MonteCarloVaRESConfig configures correlated multi-asset Monte Carlo VaR/ES.
type MonteCarloVaRESConfig struct {
	Means          []float64             // daily expected return per asset
	Weights        []float64             // portfolio weight per asset (length == len(Means))
	Covariance     linalg.Matrix         // daily covariance matrix (N x N)
	Simulations    int                   // total number of paths (1..MaxMCSimulations)
	HorizonDays    int                   // h >= 1
	Confidences    []float64             // confidence levels strictly in (0, 1)
	PortfolioValue float64               // >= 0
	Innovations    config.InnovationDist // normal or student_t
	DoF            float64               // Student-t degrees of freedom (> 2 when student_t)
	Seed           uint64                // master deterministic seed
	Workers        int                   // 0 selects GOMAXPROCS; bounded by parallel.MaxWorkers
	ChunkSize      int                   // 0 selects DefaultMCChunkSize
}

// MonteCarloVaRES simulates correlated multi-asset horizon returns using GBM
// dynamics driven by a PSD-checked square-root factor of Covariance and
// deterministic chunked RNG streams (parallel.MapChunks). Results are identical
// regardless of worker count and respect ctx cancellation.
func MonteCarloVaRES(ctx context.Context, cfg MonteCarloVaRESConfig) (VaRESResult, error) {
	if ctx == nil {
		return VaRESResult{}, fmt.Errorf("%w: context must not be nil", ErrInvalidInput)
	}
	sortedConf, err := validateVaRInputs(cfg.Confidences, cfg.HorizonDays, cfg.PortfolioValue)
	if err != nil {
		return VaRESResult{}, err
	}
	if cfg.Simulations < 2 || cfg.Simulations > MaxMCSimulations {
		return VaRESResult{}, fmt.Errorf("%w: simulations must be in [2, %d]", ErrInvalidInput, MaxMCSimulations)
	}
	n := len(cfg.Means)
	if n == 0 || len(cfg.Weights) != n {
		return VaRESResult{}, fmt.Errorf("%w: means and weights must be non-empty and equal length", ErrInvalidInput)
	}
	if cfg.Covariance.Rows() != n || cfg.Covariance.Cols() != n {
		return VaRESResult{}, fmt.Errorf("%w: covariance (%dx%d) does not match %d assets", ErrInvalidInput, cfg.Covariance.Rows(), cfg.Covariance.Cols(), n)
	}
	for i := 0; i < n; i++ {
		if !isFinite(cfg.Means[i]) || !isFinite(cfg.Weights[i]) {
			return VaRESResult{}, fmt.Errorf("%w: non-finite mean or weight at index %d", ErrNonFinite, i)
		}
	}

	innov := cfg.Innovations
	if innov == "" {
		innov = config.InnovationNormal
	}
	if err := innov.Validate(); err != nil {
		return VaRESResult{}, fmt.Errorf("%w: %v", ErrInvalidInput, err)
	}
	var studentT dist.StudentT
	if innov == config.InnovationStudentT {
		if !isFinite(cfg.DoF) || cfg.DoF <= 2 {
			return VaRESResult{}, fmt.Errorf("%w: unit-variance Student-t requires DoF > 2", ErrInvalidInput)
		}
		studentT, err = dist.NewStudentT(cfg.DoF)
		if err != nil {
			return VaRESResult{}, err
		}
	}

	psd, err := linalg.RepairPSDWithFloor(cfg.Covariance, 0)
	if err != nil {
		return VaRESResult{}, err
	}
	var warnings []fin.Warning
	if psd.Repaired {
		warnings = append(warnings, fin.Warning{
			Code:     "COVARIANCE_PSD_REPAIRED",
			Message:  fmt.Sprintf("repaired covariance matrix before MC simulation via %s (minEig %g -> %g, frobeniusDelta=%g)", psd.Method, psd.MinEigenvalueBefore, psd.MinEigenvalueAfter, psd.FrobeniusDelta),
			Severity: fin.SeverityWarn,
		})
	}
	factor, err := linalg.PSDSquareRoot(psd.Matrix)
	if err != nil {
		return VaRESResult{}, err
	}
	factorData := factor.Data()

	drifts := make([]float64, n)
	h := float64(cfg.HorizonDays)
	sqrtH := math.Sqrt(h)
	for i := 0; i < n; i++ {
		v, _ := psd.Matrix.At(i, i)
		drifts[i] = (cfg.Means[i] - 0.5*v) * h
	}

	chunkSize := cfg.ChunkSize
	if chunkSize == 0 {
		chunkSize = DefaultMCChunkSize
	}
	if chunkSize < 1 {
		return VaRESResult{}, fmt.Errorf("%w: chunkSize must be > 0", ErrInvalidInput)
	}

	chunkResults, _, err := parallel.MapChunks(
		ctx,
		cfg.Simulations,
		chunkSize,
		cfg.Workers,
		cfg.Seed,
		true,
		func(ctx context.Context, chunk parallel.Chunk, stream *rng.Stream) ([]float64, error) {
			count := chunk.End - chunk.Start
			out := make([]float64, count)
			z := make([]float64, n)
			for s := 0; s < count; s++ {
				if s&63 == 0 {
					if err := ctx.Err(); err != nil {
						return nil, err
					}
				}
				for j := 0; j < n; j++ {
					if innov == config.InnovationStudentT {
						val, err := studentT.SampleStandardized(stream)
						if err != nil {
							return nil, err
						}
						z[j] = val
					} else {
						z[j] = stream.NormFloat64()
					}
				}
				portRet := 0.0
				for i := 0; i < n; i++ {
					shock := 0.0
					rowOff := i * n
					for j := 0; j < n; j++ {
						shock += factorData[rowOff+j] * z[j]
					}
					assetRet := math.Expm1(drifts[i] + sqrtH*shock)
					if !isFinite(assetRet) {
						return nil, fmt.Errorf("%w: GBM simulated return overflow for asset %d", ErrNonFinite, i)
					}
					portRet += cfg.Weights[i] * assetRet
				}
				out[s] = portRet
			}
			return out, nil
		},
	)
	if err != nil {
		return VaRESResult{}, err
	}

	all := make([]float64, 0, cfg.Simulations)
	for _, chunkVals := range chunkResults {
		all = append(all, chunkVals...)
	}

	points, err := empiricalVaRES(all, sortedConf, cfg.PortfolioValue)
	if err != nil {
		return VaRESResult{}, err
	}
	return VaRESResult{
		Method:         config.VarMonteCarlo,
		HorizonDays:    cfg.HorizonDays,
		PortfolioValue: cfg.PortfolioValue,
		Observations:   len(all),
		Points:         points,
		Warnings:       warnings,
	}, nil
}

func validateVaRInputs(confidences []float64, horizon int, portfolioValue float64) ([]float64, error) {
	if len(confidences) == 0 {
		return nil, fmt.Errorf("%w: at least one confidence level is required", ErrInvalidInput)
	}
	if horizon < 1 {
		return nil, fmt.Errorf("%w: horizon must be >= 1", ErrInvalidInput)
	}
	if !isFinite(portfolioValue) || portfolioValue < 0 {
		return nil, fmt.Errorf("%w: portfolioValue must be finite and non-negative", ErrInvalidInput)
	}
	sorted := append([]float64(nil), confidences...)
	for _, c := range sorted {
		if !isFinite(c) || c <= 0 || c >= 1 {
			return nil, fmt.Errorf("%w: confidence level %g must be in (0, 1)", ErrInvalidInput, c)
		}
	}
	sort.Float64s(sorted)
	return sorted, nil
}

func empiricalVaRES(returns []float64, sortedConf []float64, portfolioValue float64) ([]VaRESPoint, error) {
	sorted := append([]float64(nil), returns...)
	slices.Sort(sorted)

	points := make([]VaRESPoint, len(sortedConf))
	for i, conf := range sortedConf {
		alpha := 1.0 - conf
		q, err := stats.Quantile(sorted, alpha)
		if err != nil {
			return nil, err
		}
		varLoss := -q

		// Inclusive tail policy: average all returns r <= q.
		tail := make([]float64, 0)
		for _, r := range sorted {
			if r <= q {
				tail = append(tail, r)
			} else {
				break
			}
		}
		if len(tail) == 0 {
			tail = sorted[:1]
		}
		meanTail, err := stats.Mean(tail)
		if err != nil {
			return nil, err
		}
		esLoss := -meanTail
		if esLoss < varLoss {
			esLoss = varLoss
		}

		points[i] = VaRESPoint{
			Confidence:  conf,
			Alpha:       alpha,
			VaR:         varLoss,
			ES:          esLoss,
			HasES:       true,
			VaRMonetary: varLoss * portfolioValue,
			ESMonetary:  esLoss * portfolioValue,
			TailCount:   len(tail),
		}
	}
	return points, nil
}

func sqrtTimeCaveatWarning(horizon int) fin.Warning {
	return fin.Warning{
		Code:     "SQRT_TIME_SCALING_CAVEAT",
		Message:  fmt.Sprintf("horizon=%d uses sqrt(h) scaling, which assumes i.i.d. returns and ignores autocorrelation and fat tails", horizon),
		Severity: fin.SeverityInfo,
	}
}
