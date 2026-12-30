// Copyright 2026 doguhanniltextra
// SPDX-License-Identifier: Apache-2.0

package portfolio

import (
	"fmt"
	"sort"
	"strings"

	"github.com/equilens/equilens/internal/fin"
)

// PnLLotInput represents a single buy entry for a ticker.
type PnLLotInput struct {
	Ticker       string       `json:"ticker"`
	Currency     fin.Currency `json:"currency"`
	Quantity     float64      `json:"quantity"`
	BuyPrice     float64      `json:"buy_price"`
	Commission   float64      `json:"commission,omitempty"`
	CurrentPrice float64      `json:"current_price"`
}

// PnLPositionSummary holds the aggregated weighted-average cost and P&L for one ticker.
type PnLPositionSummary struct {
	Ticker                 string       `json:"ticker"`
	Currency               fin.Currency `json:"currency"`
	FXRate                 float64      `json:"fx_rate,omitempty"`
	Quantity               float64      `json:"quantity"`
	LotCount               int          `json:"lot_count"`
	AverageCost            float64      `json:"average_cost"`
	BreakevenPrice         float64      `json:"breakeven_price"`
	TotalCost              float64      `json:"total_cost"`
	CurrentPrice           float64      `json:"current_price"`
	MarketValue            float64      `json:"market_value"`
	PortfolioWeight        float64      `json:"portfolio_weight"`
	PnL                    float64      `json:"pnl"`
	PnLPct                 *float64     `json:"pnl_pct,omitempty"`
	UnrealizedReturn       *float64     `json:"unrealized_return,omitempty"`
	GainNeededToRecoverPct *float64     `json:"gain_needed_to_recover_pct,omitempty"`
}

// PnLResult contains per-ticker summaries and total portfolio P&L in BaseCurrency.
type PnLResult struct {
	BaseCurrency     fin.Currency         `json:"base_currency"`
	TotalCost        float64              `json:"total_cost"`
	TotalMarketValue float64              `json:"total_market_value"`
	TotalPnL         float64              `json:"total_pnl"`
	TotalPnLPct      *float64             `json:"total_pnl_pct,omitempty"`
	Concentration    *ConcentrationResult `json:"concentration,omitempty"`
	Positions        []PnLPositionSummary `json:"positions"`
}

// CalculatePnL aggregates multiple buy entries per ticker into weighted-average
// cost, market value, and net profit/loss. Mixed currencies are rejected so
// amounts in different currencies are never silently summed.
func CalculatePnL(baseCurrency fin.Currency, entries []PnLLotInput) (PnLResult, error) {
	return CalculatePnLWithFX(baseCurrency, entries, nil)
}

// CalculatePnLWithFX aggregates multiple buy entries per ticker into
// weighted-average cost, market value, and net profit/loss in baseCurrency.
// When fxRates is provided (1 unit foreign = fxRate units baseCurrency, matching
// ValueFromShares), foreign-currency positions are converted into baseCurrency;
// when fxRates is nil, mixed currencies are rejected with ErrMissingFX.
func CalculatePnLWithFX(baseCurrency fin.Currency, entries []PnLLotInput, fxRates map[fin.Currency]float64) (PnLResult, error) {
	if err := baseCurrency.Validate(); err != nil {
		return PnLResult{}, fmt.Errorf("%w: base currency: %v", ErrInvalidPortfolio, err)
	}
	if len(entries) == 0 {
		return PnLResult{}, fmt.Errorf("%w: at least one position is required", ErrInvalidPortfolio)
	}

	type acc struct {
		qty      float64
		cost     float64
		price    float64
		fx       float64
		lotCount int
		currency fin.Currency
	}
	grouped := make(map[string]*acc)
	for i, e := range entries {
		ticker := strings.ToUpper(strings.TrimSpace(e.Ticker))
		if ticker == "" {
			return PnLResult{}, fmt.Errorf("%w: entry %d ticker is required", ErrInvalidPortfolio, i)
		}
		if err := e.Currency.Validate(); err != nil {
			return PnLResult{}, fmt.Errorf("%w: %s: %v", ErrInvalidPortfolio, ticker, err)
		}
		fx := 1.0
		if e.Currency != baseCurrency {
			if fxRates == nil {
				return PnLResult{}, fmt.Errorf("%w: %s currency %s does not match base currency %s", ErrMissingFX, ticker, e.Currency, baseCurrency)
			}
			rate, ok := fxRates[e.Currency]
			if !ok {
				return PnLResult{}, fmt.Errorf("%w: %s %s -> %s", ErrMissingFX, ticker, e.Currency, baseCurrency)
			}
			if !isFinite(rate) || rate <= 0 {
				return PnLResult{}, fmt.Errorf("%w: invalid FX rate %s -> %s (%g)", ErrMissingFX, e.Currency, baseCurrency, rate)
			}
			fx = rate
		}
		if !isFinite(e.Quantity) || e.Quantity <= 0 {
			return PnLResult{}, fmt.Errorf("%w: %s quantity must be finite and > 0", ErrInvalidPortfolio, ticker)
		}
		if !isFinite(e.BuyPrice) || e.BuyPrice < 0 {
			return PnLResult{}, fmt.Errorf("%w: %s buy price must be finite and >= 0", ErrInvalidPrice, ticker)
		}
		if !isFinite(e.Commission) || e.Commission < 0 {
			return PnLResult{}, fmt.Errorf("%w: %s commission must be finite and >= 0", ErrInvalidPortfolio, ticker)
		}
		if !isFinite(e.CurrentPrice) || e.CurrentPrice <= 0 {
			return PnLResult{}, fmt.Errorf("%w: %s current price must be finite and > 0", ErrInvalidPrice, ticker)
		}
		lotCost := (e.Quantity*e.BuyPrice + e.Commission) * fx
		if !isFinite(lotCost) {
			return PnLResult{}, fmt.Errorf("%w: %s cost is not finite", ErrInvalidPortfolio, ticker)
		}
		a, ok := grouped[ticker]
		if !ok {
			a = &acc{currency: e.Currency, price: e.CurrentPrice * fx, fx: fx}
			grouped[ticker] = a
		}
		a.qty += e.Quantity
		a.cost += lotCost
		a.lotCount++
		a.price = e.CurrentPrice * fx
		a.fx = fx
	}

	tickers := make([]string, 0, len(grouped))
	for t := range grouped {
		tickers = append(tickers, t)
	}
	sort.Strings(tickers)

	positions := make([]PnLPositionSummary, 0, len(tickers))
	totalCost, totalValue := 0.0, 0.0
	for _, t := range tickers {
		a := grouped[t]
		avgCost := a.cost / a.qty
		mv := a.qty * a.price
		pnl := mv - a.cost
		if !isFinite(avgCost) || !isFinite(mv) || !isFinite(pnl) {
			return PnLResult{}, fmt.Errorf("%w: %s produced a non-finite result", ErrInvalidPortfolio, t)
		}
		var pct *float64
		var unrealRet *float64
		var recoverPct *float64
		if a.cost > 0 {
			v := pnl / a.cost
			if isFinite(v) {
				pct = &v
				u := v
				unrealRet = &u
			}
			if pnl < 0 {
				loss := -pnl / a.cost
				if loss > 0 && loss < 1 {
					rec := loss / (1.0 - loss)
					if isFinite(rec) {
						recoverPct = &rec
					}
				}
			}
		}
		positions = append(positions, PnLPositionSummary{
			Ticker:                 t,
			Currency:               a.currency,
			FXRate:                 a.fx,
			Quantity:               a.qty,
			LotCount:               a.lotCount,
			AverageCost:            avgCost,
			BreakevenPrice:         avgCost,
			TotalCost:              a.cost,
			CurrentPrice:           a.price,
			MarketValue:            mv,
			PnL:                    pnl,
			PnLPct:                 pct,
			UnrealizedReturn:       unrealRet,
			GainNeededToRecoverPct: recoverPct,
		})
		totalCost += a.cost
		totalValue += mv
	}

	if totalValue > 0 {
		for i := range positions {
			positions[i].PortfolioWeight = positions[i].MarketValue / totalValue
		}
	}

	totalPnL := totalValue - totalCost
	var totalPct *float64
	if totalCost > 0 {
		v := totalPnL / totalCost
		if isFinite(v) {
			totalPct = &v
		}
	}
	var conc *ConcentrationResult
	if totalValue > 0 && len(positions) > 0 {
		cp := make([]ConcentrationPosition, len(positions))
		for i, p := range positions {
			cp[i] = ConcentrationPosition{Ticker: p.Ticker, Weight: p.PortfolioWeight}
		}
		if c, err := AnalyzeConcentration(cp); err == nil {
			conc = &c
		}
	}
	return PnLResult{
		BaseCurrency:     baseCurrency,
		TotalCost:        totalCost,
		TotalMarketValue: totalValue,
		TotalPnL:         totalPnL,
		TotalPnLPct:      totalPct,
		Concentration:    conc,
		Positions:        positions,
	}, nil
}
