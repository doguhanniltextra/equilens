// Copyright 2026 doguhanniltextra
// SPDX-License-Identifier: Apache-2.0

package risk

import (
	"fmt"
	"math"
	"sort"

	"github.com/equilens/equilens/internal/fin"
)

// DrawdownPoint is one observation on the underwater curve.
// Drawdown is a non-negative fraction: (Peak - Value) / Peak.
type DrawdownPoint struct {
	Date     fin.Date `json:"date" yaml:"date"`
	Value    float64  `json:"value" yaml:"value"`
	Peak     float64  `json:"peak" yaml:"peak"`
	Drawdown float64  `json:"drawdown" yaml:"drawdown"`
}

// DrawdownEpisode describes one peak-to-trough(-to-recovery) drawdown episode.
// Durations are measured in observation bars (trading days for daily data).
// If Recovered is false, RecoveryDate is empty, RecoveryBars is 0, and
// DurationBars counts bars from StartDate through the final observation.
type DrawdownEpisode struct {
	StartDate        fin.Date `json:"start_date" yaml:"start_date"`
	TroughDate       fin.Date `json:"trough_date" yaml:"trough_date"`
	RecoveryDate     fin.Date `json:"recovery_date,omitempty" yaml:"recovery_date,omitempty"`
	Recovered        bool     `json:"recovered" yaml:"recovered"`
	MaxDrawdown      float64  `json:"max_drawdown" yaml:"max_drawdown"`
	DurationBars     int      `json:"duration_bars" yaml:"duration_bars"`
	PeakToTroughBars int      `json:"peak_to_trough_bars" yaml:"peak_to_trough_bars"`
	RecoveryBars     int      `json:"recovery_bars" yaml:"recovery_bars"`
}

// DrawdownResult summarizes the underwater curve and top-N drawdown episodes.
type DrawdownResult struct {
	MaxDrawdown             float64           `json:"max_drawdown" yaml:"max_drawdown"`
	MaxDrawdownDurationBars int               `json:"max_drawdown_duration_bars" yaml:"max_drawdown_duration_bars"`
	LongestRecoveryBars     int               `json:"longest_recovery_bars" yaml:"longest_recovery_bars"`
	Underwater              []DrawdownPoint   `json:"underwater" yaml:"underwater"`
	Episodes                []DrawdownEpisode `json:"episodes" yaml:"episodes"`
	Warnings                []fin.Warning     `json:"warnings,omitempty" yaml:"warnings,omitempty"`
}

// ComputeDrawdownFromValues calculates the underwater curve, maximum drawdown,
// duration metrics, and deterministic top-N drawdown episodes from a positive
// equity/value curve. Passing topN <= 0 returns all episodes.
//
// Episode sorting and tie-breaking are deterministic:
// MaxDrawdown descending, DurationBars descending, StartDate ascending, TroughDate ascending.
func ComputeDrawdownFromValues(dates []fin.Date, values []float64, topN int) (DrawdownResult, error) {
	if len(dates) == 0 || len(dates) != len(values) {
		return DrawdownResult{}, fmt.Errorf("%w: dates and values must be non-empty and equal length", ErrInvalidInput)
	}
	for i := range dates {
		if err := dates[i].Validate(); err != nil {
			return DrawdownResult{}, err
		}
		if i > 0 && dates[i] <= dates[i-1] {
			return DrawdownResult{}, fmt.Errorf("%w: dates must be strictly ascending (index %d: %s <= %s)", ErrInvalidInput, i, dates[i], dates[i-1])
		}
		if !isFinite(values[i]) || values[i] <= 0 {
			return DrawdownResult{}, fmt.Errorf("%w: equity value at %s must be finite and positive", ErrInvalidPrice, dates[i])
		}
	}

	underwater := make([]DrawdownPoint, len(values))
	var episodes []DrawdownEpisode

	peak := values[0]
	peakIdx := 0
	maxDD := 0.0
	maxDuration := 0
	longestRecovery := 0

	inDD := false
	epStartIdx := 0
	epTroughIdx := 0
	epMaxDD := 0.0

	for i, v := range values {
		if v >= peak {
			if inDD {
				dur := i - epStartIdx
				rec := i - epTroughIdx
				ep := DrawdownEpisode{
					StartDate:        dates[epStartIdx],
					TroughDate:       dates[epTroughIdx],
					RecoveryDate:     dates[i],
					Recovered:        true,
					MaxDrawdown:      epMaxDD,
					DurationBars:     dur,
					PeakToTroughBars: epTroughIdx - epStartIdx,
					RecoveryBars:     rec,
				}
				episodes = append(episodes, ep)
				if dur > maxDuration {
					maxDuration = dur
				}
				if rec > longestRecovery {
					longestRecovery = rec
				}
				inDD = false
				epMaxDD = 0
			}
			peak = v
			peakIdx = i
		}

		dd := (peak - v) / peak
		if dd < 0 {
			dd = 0
		}
		underwater[i] = DrawdownPoint{
			Date:     dates[i],
			Value:    v,
			Peak:     peak,
			Drawdown: dd,
		}
		if dd > 0 {
			if !inDD {
				inDD = true
				epStartIdx = peakIdx
				epTroughIdx = i
				epMaxDD = dd
			} else if dd > epMaxDD {
				epMaxDD = dd
				epTroughIdx = i
			}
			if dd > maxDD {
				maxDD = dd
			}
		}
	}

	if inDD {
		lastIdx := len(values) - 1
		dur := lastIdx - epStartIdx
		episodes = append(episodes, DrawdownEpisode{
			StartDate:        dates[epStartIdx],
			TroughDate:       dates[epTroughIdx],
			Recovered:        false,
			MaxDrawdown:      epMaxDD,
			DurationBars:     dur,
			PeakToTroughBars: epTroughIdx - epStartIdx,
			RecoveryBars:     0,
		})
		if dur > maxDuration {
			maxDuration = dur
		}
	}

	sort.Slice(episodes, func(i, j int) bool {
		a, b := episodes[i], episodes[j]
		if a.MaxDrawdown != b.MaxDrawdown {
			return a.MaxDrawdown > b.MaxDrawdown
		}
		if a.DurationBars != b.DurationBars {
			return a.DurationBars > b.DurationBars
		}
		if a.StartDate != b.StartDate {
			return a.StartDate < b.StartDate
		}
		return a.TroughDate < b.TroughDate
	})

	if topN > 0 && len(episodes) > topN {
		episodes = episodes[:topN]
	}

	return DrawdownResult{
		MaxDrawdown:             maxDD,
		MaxDrawdownDurationBars: maxDuration,
		LongestRecoveryBars:     longestRecovery,
		Underwater:              underwater,
		Episodes:                episodes,
	}, nil
}

// ComputeDrawdownFromReturns compounds a ReturnSeries into an equity curve
// starting from initialValue (> 0) and computes drawdown statistics.
func ComputeDrawdownFromReturns(series ReturnSeries, initialValue float64, topN int) (DrawdownResult, error) {
	if err := series.Kind.Validate(); err != nil {
		return DrawdownResult{}, err
	}
	if !isFinite(initialValue) || initialValue <= 0 {
		return DrawdownResult{}, fmt.Errorf("%w: initialValue must be finite and positive", ErrInvalidInput)
	}
	if len(series.Points) == 0 {
		return DrawdownResult{}, fmt.Errorf("%w: return series is empty", ErrInsufficientData)
	}

	dates := make([]fin.Date, len(series.Points))
	values := make([]float64, len(series.Points))
	equity := initialValue
	for i, p := range series.Points {
		if !isFinite(p.Value) {
			return DrawdownResult{}, fmt.Errorf("%w: return at %s", ErrNonFinite, p.Date)
		}
		switch series.Kind {
		case ReturnSimple:
			equity *= 1.0 + p.Value
		case ReturnLog:
			equity *= math.Exp(p.Value)
		}
		if !isFinite(equity) || equity <= 0 {
			return DrawdownResult{}, fmt.Errorf("%w: compounded equity at %s is non-positive or non-finite", ErrInvalidPrice, p.Date)
		}
		dates[i] = p.Date
		values[i] = equity
	}

	res, err := ComputeDrawdownFromValues(dates, values, topN)
	if err != nil {
		return DrawdownResult{}, err
	}
	res.Warnings = append([]fin.Warning(nil), series.Warnings...)
	return res, nil
}
