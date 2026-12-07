package valuation

import (
	"encoding/json"
	"fmt"
	"math"
	"strings"

	"github.com/equilens/equilens/internal/fin"
)

// FootballFieldRange is one model's method-specific low/base/high interval.
// Missing or failed methods use Status unavailable/error and nil values; zero
// is never used as a placeholder. RangeMeaning documents what low and high
// represent (for example sensitivity, scenario or confidence percentile).
type FootballFieldRange struct {
	Method           string             `json:"method"`
	Status           string             `json:"status"`
	Low              *float64           `json:"low,omitempty"`
	Base             *float64           `json:"base,omitempty"`
	High             *float64           `json:"high,omitempty"`
	RangeMeaning     string             `json:"range_meaning,omitempty"`
	Currency         fin.Currency       `json:"currency"`
	InflationBasis   fin.InflationBasis `json:"inflation_basis,omitempty"`
	ValuationDate    fin.Date           `json:"valuation_date,omitempty"`
	Provenance       string             `json:"provenance,omitempty"`
	Assumptions      map[string]any     `json:"assumptions,omitempty"`
	Warnings         []fin.Warning      `json:"warnings,omitempty"`
	MarketComparison *MarketComparison  `json:"market_comparison,omitempty"`
}

// MarketQuote is a per-share price with its observation date and currency.
type MarketQuote struct {
	Price    float64      `json:"price"`
	Currency fin.Currency `json:"currency"`
	Date     fin.Date     `json:"date"`
}

// MarketComparison is populated only when price currency and date match the
// valuation method's currency and date exactly.
type MarketComparison struct {
	MarketPrice float64 `json:"market_price"`
	BaseValue   float64 `json:"base_value"`
	Upside      float64 `json:"upside"`
	Status      string  `json:"status"`
}

// FootballField is a renderer-neutral ordered set of model value ranges.
type FootballField struct {
	Methods []FootballFieldRange `json:"methods"`
	Market  *MarketQuote         `json:"market,omitempty"`
}

// BuildFootballField validates and assembles model intervals without
// recalculating, averaging, or converting them. Incompatible market quotes are
// marked per method and never compared silently.
func BuildFootballField(methods []FootballFieldRange, market *MarketQuote) (FootballField, error) {
	if len(methods) == 0 {
		return FootballField{}, invalidDCF("football field requires at least one method")
	}
	if market != nil {
		if !finite(market.Price) || market.Price < 0 {
			return FootballField{}, invalidDCF("market price must be finite and non-negative")
		}
		if err := market.Currency.Validate(); err != nil {
			return FootballField{}, err
		}
		if err := market.Date.Validate(); err != nil {
			return FootballField{}, err
		}
	}
	out := FootballField{Methods: make([]FootballFieldRange, len(methods))}
	if market != nil {
		q := *market
		out.Market = &q
	}
	names := make(map[string]bool, len(methods))
	for i, method := range methods {
		methodName := strings.TrimSpace(method.Method)
		if methodName == "" || names[methodName] {
			return FootballField{}, invalidDCF("football-field method names must be non-empty and unique")
		}
		names[methodName] = true
		method.Method = methodName
		if method.Status != "available" && method.Status != "unavailable" && method.Status != "error" {
			return FootballField{}, invalidDCF(fmt.Sprintf("method %s has invalid status", method.Method))
		}
		if err := method.Currency.Validate(); err != nil {
			return FootballField{}, err
		}
		if method.InflationBasis != "" {
			if err := method.InflationBasis.Validate(); err != nil {
				return FootballField{}, err
			}
		}
		if method.ValuationDate != "" {
			if err := method.ValuationDate.Validate(); err != nil {
				return FootballField{}, err
			}
		}
		present := method.Low != nil || method.Base != nil || method.High != nil
		if method.Status == "available" && !present {
			return FootballField{}, invalidDCF("available method must provide low/base/high values")
		}
		if method.Status != "available" && present {
			return FootballField{}, invalidDCF("unavailable/error method must not use numeric placeholders")
		}
		if present {
			for _, v := range []*float64{method.Low, method.Base, method.High} {
				if v == nil || !finite(*v) {
					return FootballField{}, invalidDCF("available range must provide finite low, base, and high values")
				}
			}
			if *method.Low > *method.Base || *method.Base > *method.High {
				return FootballField{}, invalidDCF("football-field range must satisfy low <= base <= high")
			}
			if strings.TrimSpace(method.RangeMeaning) == "" {
				return FootballField{}, invalidDCF("available range must document its meaning")
			}
		}
		method.Warnings = append([]fin.Warning(nil), method.Warnings...)
		for wi, w := range method.Warnings {
			if err := w.Validate(); err != nil {
				return FootballField{}, fmt.Errorf("method %s warning %d: %w", methodName, wi, err)
			}
		}
		if method.Assumptions != nil {
			if _, err := json.Marshal(method.Assumptions); err != nil {
				return FootballField{}, fmt.Errorf("method %s assumptions are not JSON serializable: %w", methodName, err)
			}
			assumptions := make(map[string]any, len(method.Assumptions))
			for key, value := range method.Assumptions {
				assumptions[key] = value
			}
			method.Assumptions = assumptions
		}
		if market != nil && method.Status == "available" {
			comparison := &MarketComparison{MarketPrice: market.Price, BaseValue: *method.Base, Status: "incompatible"}
			switch {
			case market.Currency != method.Currency:
				comparison.Status = "currency_mismatch"
			case market.Date != method.ValuationDate:
				comparison.Status = "date_mismatch"
			case market.Price == 0:
				comparison.Status = "zero_market_price"
			default:
				comparison.Upside = *method.Base/market.Price - 1
				if math.IsNaN(comparison.Upside) || math.IsInf(comparison.Upside, 0) {
					return FootballField{}, invalidDCF("market comparison is not finite")
				}
				comparison.Status = "comparable"
			}
			method.MarketComparison = comparison
		}
		out.Methods[i] = method
	}
	return out, nil
}
