// Copyright 2026 doguhanniltextra
// SPDX-License-Identifier: Apache-2.0

package portfolio

import (
	"fmt"
	"sort"
	"strings"
)

// Concentration threshold constants (decimal fractions).
const (
	SinglePositionWarnThreshold     = 0.30
	SinglePositionCriticalThreshold = 0.50
	Top3PositionsWarnThreshold      = 0.75
)

// ConcentrationPosition is a single holding described by ticker and weight.
type ConcentrationPosition struct {
	Ticker string  `json:"ticker"`
	Weight float64 `json:"weight"`
}

// ConcentrationResult reports simple single-name, top-3, and HHI concentration metrics.
type ConcentrationResult struct {
	PositionCount      int      `json:"position_count"`
	TopTicker          string   `json:"top_ticker"`
	MaxWeight          float64  `json:"max_weight"`
	Top3Weight         float64  `json:"top3_weight"`
	HHI                float64  `json:"hhi"`                 // Herfindahl-Hirschman Index: sum of squared normalized weights
	EffectivePositions float64  `json:"effective_positions"` // 1 / HHI
	Impact20PctDrop    float64  `json:"impact_20pct_drop"`   // Portfolio loss if top holding drops 20%
	Status             string   `json:"status"`              // "ok", "warn", or "critical"
	Warnings           []string `json:"warnings,omitempty"`
}

// AnalyzeConcentration checks whether a portfolio is overly concentrated in a
// single position or its top three positions.
func AnalyzeConcentration(positions []ConcentrationPosition) (ConcentrationResult, error) {
	if len(positions) == 0 {
		return ConcentrationResult{}, fmt.Errorf("%w: at least one position is required", ErrInvalidPortfolio)
	}
	cleaned := make([]ConcentrationPosition, 0, len(positions))
	sum := 0.0
	for i, p := range positions {
		ticker := strings.ToUpper(strings.TrimSpace(p.Ticker))
		if ticker == "" {
			return ConcentrationResult{}, fmt.Errorf("%w: position %d ticker is required", ErrInvalidPortfolio, i)
		}
		if !isFinite(p.Weight) || p.Weight < 0 {
			return ConcentrationResult{}, fmt.Errorf("%w: %s weight must be finite and >= 0", ErrInvalidPortfolio, ticker)
		}
		cleaned = append(cleaned, ConcentrationPosition{Ticker: ticker, Weight: p.Weight})
		sum += p.Weight
	}
	if sum <= 0 {
		return ConcentrationResult{}, fmt.Errorf("%w: total weight must be > 0", ErrInvalidPortfolio)
	}
	sort.Slice(cleaned, func(i, j int) bool {
		if cleaned[i].Weight != cleaned[j].Weight {
			return cleaned[i].Weight > cleaned[j].Weight
		}
		return cleaned[i].Ticker < cleaned[j].Ticker
	})

	maxW := cleaned[0].Weight / sum
	hhi := 0.0
	for _, p := range cleaned {
		w := p.Weight / sum
		hhi += w * w
	}
	effPositions := 0.0
	if hhi > 0 {
		effPositions = 1.0 / hhi
	}
	top3 := 0.0
	limit := 3
	if len(cleaned) < limit {
		limit = len(cleaned)
	}
	for i := 0; i < limit; i++ {
		top3 += cleaned[i].Weight / sum
	}

	status := "ok"
	var warnings []string
	switch {
	case maxW > SinglePositionCriticalThreshold:
		status = "critical"
		warnings = append(warnings, fmt.Sprintf("%s makes up %.1f%% of the portfolio (>50%% critical concentration). A 20%% drop in %s would reduce total value by %.1f%%.", cleaned[0].Ticker, maxW*100, cleaned[0].Ticker, maxW*20))
	case maxW > SinglePositionWarnThreshold:
		status = "warn"
		warnings = append(warnings, fmt.Sprintf("%s makes up %.1f%% of the portfolio (>30%% single-stock warning). A 20%% drop in %s would reduce total value by %.1f%%.", cleaned[0].Ticker, maxW*100, cleaned[0].Ticker, maxW*20))
	}
	if len(cleaned) > 3 && top3 > Top3PositionsWarnThreshold {
		if status == "ok" {
			status = "warn"
		}
		warnings = append(warnings, fmt.Sprintf("Top 3 positions account for %.1f%% of the portfolio (>75%%).", top3*100))
	}

	return ConcentrationResult{
		PositionCount:      len(cleaned),
		TopTicker:          cleaned[0].Ticker,
		MaxWeight:          maxW,
		Top3Weight:         top3,
		HHI:                hhi,
		EffectivePositions: effPositions,
		Impact20PctDrop:    maxW * 0.20,
		Status:             status,
		Warnings:           warnings,
	}, nil
}
