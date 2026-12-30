// Copyright 2026 doguhanniltextra
// SPDX-License-Identifier: Apache-2.0

package fin

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"sort"
	"strings"
	"time"
)

// ErrInvalidCurrency is returned when a currency code has an invalid form.
var ErrInvalidCurrency = errors.New("invalid currency code")

// ErrInvalidPeriod is returned when period boundaries are invalid.
var ErrInvalidPeriod = errors.New("invalid period")

// ErrInvalidValue is returned when a domain value violates its contract.
var ErrInvalidValue = errors.New("invalid financial value")

// Currency is a three-letter uppercase ISO 4217-style currency code. Codes
// are represented as strings so new or non-ISO provider codes can be retained;
// Validate enforces the documented three ASCII uppercase-letter form.
type Currency string

// Validate reports whether c is a three-letter uppercase ASCII code.
func (c Currency) Validate() error {
	if len(c) != 3 || c[0] < 'A' || c[0] > 'Z' || c[1] < 'A' || c[1] > 'Z' || c[2] < 'A' || c[2] > 'Z' {
		return fmt.Errorf("%w: %q", ErrInvalidCurrency, c)
	}
	return nil
}

// Money is an amount denominated in Currency. Amount uses float64, so it is
// subject to binary floating-point rounding; callers needing exact decimal
// accounting must choose an appropriate representation at their boundary.
// Money never converts currencies or promises decimal-exact arithmetic.
type Money struct {
	Amount   float64  `json:"amount" yaml:"amount"`
	Currency Currency `json:"currency" yaml:"currency"`
}

// Validate checks that the currency is well-formed and the amount is finite.
func (m Money) Validate() error {
	if err := m.Currency.Validate(); err != nil {
		return err
	}
	if !finite(m.Amount) {
		return fmt.Errorf("%w: money amount must be finite", ErrInvalidValue)
	}
	return nil
}

// RatePeriod identifies the period over which a Rate applies. Values are not
// annualized or converted by this package.
type RatePeriod string

const (
	RatePeriodDaily     RatePeriod = "daily"
	RatePeriodMonthly   RatePeriod = "monthly"
	RatePeriodQuarterly RatePeriod = "quarterly"
	RatePeriodAnnual    RatePeriod = "annual"
)

// Rate is a decimal fraction for an explicit period (for example, Value 0.12
// with Period annual means 12% per year). Negative finite values are allowed;
// NaN and infinities are not. Rate performs no annualization.
type Rate struct {
	Value  float64    `json:"value" yaml:"value"`
	Period RatePeriod `json:"period" yaml:"period"`
}

// Validate checks the period and rejects non-finite values.
func (r Rate) Validate() error {
	switch r.Period {
	case RatePeriodDaily, RatePeriodMonthly, RatePeriodQuarterly, RatePeriodAnnual:
	default:
		return fmt.Errorf("%w: unknown rate period %q", ErrInvalidValue, r.Period)
	}
	if !finite(r.Value) {
		return fmt.Errorf("%w: rate must be finite", ErrInvalidValue)
	}
	return nil
}

// Period describes a half-open time interval [Start, End): Start is included
// and End is excluded. Times are compared as instants; location offsets are
// retained on the value but do not change interval identity.
type Period struct {
	Start time.Time `json:"start" yaml:"start"`
	End   time.Time `json:"end" yaml:"end"`
	Kind  string    `json:"kind" yaml:"kind"`
}

// Date is a financial calendar date encoded as YYYY-MM-DD, without a time or
// time-zone component. Its string form sorts chronologically when valid.
type Date string

// Validate requires the exact YYYY-MM-DD representation of a real date.
func (d Date) Validate() error {
	parsed, err := time.Parse("2006-01-02", string(d))
	if err != nil || parsed.Format("2006-01-02") != string(d) {
		return fmt.Errorf("%w: date must use YYYY-MM-DD", ErrInvalidValue)
	}
	return nil
}

// Validate requires non-zero boundaries and Start strictly before End.
func (p Period) Validate() error {
	if p.Start.IsZero() || p.End.IsZero() || !p.Start.Before(p.End) {
		return fmt.Errorf("%w: start and end must be non-zero and start before end", ErrInvalidPeriod)
	}
	return nil
}

// Key returns a stable identifier derived only from the interval and kind.
// It is independent of map iteration and process-local state.
func (p Period) Key() string {
	return strings.Join([]string{p.Start.UTC().Format(time.RFC3339Nano), p.End.UTC().Format(time.RFC3339Nano), p.Kind}, "/")
}

// PricePoint is one daily OHLCV observation. Date is a calendar date, not an
// exchange timestamp. Open, High, Low,
// Close, and AdjClose are in the same instrument currency; AdjClose is adjusted
// for splits and dividends while Close remains raw. Volume is a share count.
// Prices and volume use float64 and therefore have normal binary rounding.
type PricePoint struct {
	Date     Date    `json:"date" yaml:"date"`
	Open     float64 `json:"open" yaml:"open"`
	High     float64 `json:"high" yaml:"high"`
	Low      float64 `json:"low" yaml:"low"`
	Close    float64 `json:"close" yaml:"close"`
	AdjClose float64 `json:"adj_close" yaml:"adj_close"`
	Volume   float64 `json:"volume" yaml:"volume"`
}

// Validate checks the calendar-date convention and requires finite,
// non-negative OHLCV fields. It does not impose market-specific price rules.
func (p PricePoint) Validate() error {
	if err := p.Date.Validate(); err != nil {
		return err
	}
	values := []struct {
		name  string
		value float64
	}{{"open", p.Open}, {"high", p.High}, {"low", p.Low}, {"close", p.Close}, {"adjusted close", p.AdjClose}, {"volume", p.Volume}}
	for _, field := range values {
		if !finite(field.value) || field.value < 0 {
			return fmt.Errorf("%w: %s must be finite and non-negative", ErrInvalidValue, field.name)
		}
	}
	return nil
}

// PriceSeries is an ordered list of daily price observations. NewPriceSeries
// returns a caller-owned copy sorted by date ascending and rejects duplicate
// dates. As a slice, it is mutable after construction and uses normal JSON/YAML
// sequence encoding.
type PriceSeries []PricePoint

// NewPriceSeries validates, copies, and sorts points. Duplicate calendar dates
// are rejected instead of being silently merged.
func NewPriceSeries(points []PricePoint) (PriceSeries, error) {
	out := append([]PricePoint(nil), points...)
	for _, point := range out {
		if err := point.Validate(); err != nil {
			return PriceSeries{}, err
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Date < out[j].Date })
	for i := 1; i < len(out); i++ {
		if out[i-1].Date == out[i].Date {
			return PriceSeries{}, fmt.Errorf("%w: duplicate price date %s", ErrInvalidValue, out[i].Date)
		}
	}
	return PriceSeries(out), nil
}

// PeriodType identifies the reporting interval represented by FinancialPeriod.
type PeriodType string

const (
	// PeriodAnnual is a full fiscal-year reporting interval.
	PeriodAnnual PeriodType = "annual"
	// PeriodQuarter is a quarterly reporting interval.
	PeriodQuarter PeriodType = "quarterly"
	// PeriodInterim is another explicitly dated interim reporting interval.
	PeriodInterim PeriodType = "interim"
)

// FinancialPeriod contains one reporting period's financial statement values.
// Monetary fields are in Fundamentals.Currency; DividendsPerShare is that
// currency per share. FiscalYear labels the issuer's fiscal year and does not
// imply a calendar-year boundary. Period supplies the actual date interval.
type FinancialPeriod struct {
	FiscalYear        int        `json:"fiscal_year" yaml:"fiscal_year"`
	Period            Period     `json:"period" yaml:"period"`
	PeriodType        PeriodType `json:"period_type" yaml:"period_type"`
	Revenue           float64    `json:"revenue" yaml:"revenue"`
	EBITDA            float64    `json:"ebitda" yaml:"ebitda"`
	EBIT              float64    `json:"ebit" yaml:"ebit"`
	NetIncome         float64    `json:"net_income" yaml:"net_income"`
	DandA             float64    `json:"d_and_a" yaml:"d_and_a"`
	CapEx             float64    `json:"cap_ex" yaml:"cap_ex"`
	ChangeNWC         float64    `json:"change_nwc" yaml:"change_nwc"`
	Cash              float64    `json:"cash" yaml:"cash"`
	Debt              float64    `json:"debt" yaml:"debt"`
	MinorityInterest  float64    `json:"minority_interest" yaml:"minority_interest"`
	PreferredEquity   float64    `json:"preferred_equity" yaml:"preferred_equity"`
	BookValueEquity   float64    `json:"book_value_equity" yaml:"book_value_equity"`
	DividendsPerShare float64    `json:"dividends_per_share" yaml:"dividends_per_share"`
}

// Validate checks the period identity and finite statement values. Financial
// values may be negative where accounting concepts permit it.
func (p FinancialPeriod) Validate() error {
	if p.FiscalYear <= 0 {
		return fmt.Errorf("%w: fiscal year must be positive", ErrInvalidValue)
	}
	if err := p.Period.Validate(); err != nil {
		return err
	}
	switch p.PeriodType {
	case PeriodAnnual, PeriodQuarter, PeriodInterim:
	default:
		return fmt.Errorf("%w: unknown financial period type %q", ErrInvalidValue, p.PeriodType)
	}
	values := []float64{p.Revenue, p.EBITDA, p.EBIT, p.NetIncome, p.DandA, p.CapEx, p.ChangeNWC, p.Cash, p.Debt, p.MinorityInterest, p.PreferredEquity, p.BookValueEquity, p.DividendsPerShare}
	for _, value := range values {
		if !finite(value) {
			return fmt.Errorf("%w: financial period values must be finite", ErrInvalidValue)
		}
	}
	return nil
}

// InflationBasis describes the price basis used for reported statements.
// The empty value is unspecified and invalid at a validated input boundary.
type InflationBasis string

const (
	// InflationNominal indicates figures have not been inflation-adjusted.
	InflationNominal InflationBasis = "nominal"
	// InflationAdjusted indicates adjustment without naming a standard.
	InflationAdjusted InflationBasis = "inflation_adjusted"
	// InflationAdjustedIAS29 indicates adjustment under IAS 29 / TMS 29.
	InflationAdjustedIAS29 InflationBasis = "ias29_adjusted"
)

// Validate accepts only the declared bases; the empty value is unspecified.
func (b InflationBasis) Validate() error {
	switch b {
	case InflationNominal, InflationAdjusted, InflationAdjustedIAS29:
		return nil
	default:
		return fmt.Errorf("%w: unknown inflation basis %q", ErrInvalidValue, b)
	}
}

// UnmarshalJSON rejects unknown inflation bases rather than silently mapping
// them to another basis.
func (b *InflationBasis) UnmarshalJSON(data []byte) error {
	var value string
	if err := json.Unmarshal(data, &value); err != nil {
		return err
	}
	parsed := InflationBasis(value)
	if err := parsed.Validate(); err != nil {
		return err
	}
	*b = parsed
	return nil
}

// Fundamentals groups a company's reported periods. All monetary statement
// amounts use Currency. SharesOut and DilutedShares are total share counts,
// not thousands or millions. Periods may contain multiple entries for one
// fiscal year; Normalize sorts by start, end, period type, then fiscal year
// and rejects duplicate intervals of the same type.
type Fundamentals struct {
	Ticker        string            `json:"ticker" yaml:"ticker"`
	Currency      Currency          `json:"currency" yaml:"currency"`
	Periods       []FinancialPeriod `json:"periods" yaml:"periods"`
	SharesOut     float64           `json:"shares_out" yaml:"shares_out"`
	DilutedShares float64           `json:"diluted_shares" yaml:"diluted_shares"`
	Inflation     InflationBasis    `json:"inflation" yaml:"inflation"`
}

// Validate checks fundamental identity, units, shares, inflation basis, and
// deterministic period ordering. Use Normalize to obtain a sorted copy.
func (f Fundamentals) Validate() error {
	if strings.TrimSpace(f.Ticker) == "" {
		return fmt.Errorf("%w: ticker is required", ErrInvalidValue)
	}
	if err := f.Currency.Validate(); err != nil {
		return err
	}
	if err := f.Inflation.Validate(); err != nil {
		return err
	}
	if !finite(f.SharesOut) || !finite(f.DilutedShares) || f.SharesOut < 0 || f.DilutedShares < 0 {
		return fmt.Errorf("%w: share counts must be finite and non-negative", ErrInvalidValue)
	}
	for i, period := range f.Periods {
		if err := period.Validate(); err != nil {
			return fmt.Errorf("period %d: %w", i, err)
		}
		if i > 0 {
			previous := f.Periods[i-1]
			if sameFinancialPeriodIdentity(previous, period) {
				return fmt.Errorf("%w: duplicate financial period %s", ErrInvalidValue, period.Period.Key())
			}
			if financialPeriodLess(period, previous) {
				return fmt.Errorf("%w: periods must be normalized", ErrInvalidValue)
			}
		}
	}
	return nil
}

// Normalize returns a deep-enough copy with periods sorted deterministically.
// It rejects two periods with the same start, end, and type, but allows a
// fiscal year to have multiple non-identical reporting intervals.
func (f Fundamentals) Normalize() (Fundamentals, error) {
	out := f
	out.Periods = append([]FinancialPeriod(nil), f.Periods...)
	for i, period := range out.Periods {
		if err := period.Validate(); err != nil {
			return Fundamentals{}, fmt.Errorf("period %d: %w", i, err)
		}
	}
	sort.Slice(out.Periods, func(i, j int) bool { return financialPeriodLess(out.Periods[i], out.Periods[j]) })
	if err := out.Validate(); err != nil {
		return Fundamentals{}, err
	}
	return out, nil
}

func financialPeriodLess(a, b FinancialPeriod) bool {
	if !a.Period.Start.Equal(b.Period.Start) {
		return a.Period.Start.Before(b.Period.Start)
	}
	if !a.Period.End.Equal(b.Period.End) {
		return a.Period.End.Before(b.Period.End)
	}
	if a.PeriodType != b.PeriodType {
		return a.PeriodType < b.PeriodType
	}
	return a.FiscalYear < b.FiscalYear
}

func sameFinancialPeriodIdentity(a, b FinancialPeriod) bool {
	return a.Period.Start.Equal(b.Period.Start) && a.Period.End.Equal(b.Period.End) && a.PeriodType == b.PeriodType
}

// Position describes a holding in a single-base-currency portfolio. AssetID
// identifies the instrument, Quantity is a signed share count (positive long,
// negative short), and Weight is an optional caller-supplied portfolio weight.
// This type does not calculate market value or normalize weights.
type Position struct {
	AssetID  string   `json:"asset_id" yaml:"asset_id"`
	Quantity float64  `json:"quantity" yaml:"quantity"`
	Weight   *float64 `json:"weight,omitempty" yaml:"weight,omitempty"`
	Currency Currency `json:"currency" yaml:"currency"`
}

// Validate requires an asset identity, finite signed quantity, valid currency,
// and—when present—a finite weight. Weight normalization is out of scope.
func (p Position) Validate() error {
	if strings.TrimSpace(p.AssetID) == "" {
		return fmt.Errorf("%w: asset id is required", ErrInvalidValue)
	}
	if !finite(p.Quantity) {
		return fmt.Errorf("%w: quantity must be finite", ErrInvalidValue)
	}
	if err := p.Currency.Validate(); err != nil {
		return err
	}
	if p.Weight != nil && !finite(*p.Weight) {
		return fmt.Errorf("%w: weight must be finite", ErrInvalidValue)
	}
	return nil
}

// TraceStep is one ordered, auditable calculation record. Formula and Unit
// explain the operation and dimension; Value is the numeric intermediate.
// A trace is kept in caller-provided slice order and is not sorted here.
type TraceStep struct {
	Name        string  `json:"name" yaml:"name"`
	Description string  `json:"description" yaml:"description"`
	Formula     string  `json:"formula,omitempty" yaml:"formula,omitempty"`
	Value       float64 `json:"value" yaml:"value"`
	Unit        string  `json:"unit,omitempty" yaml:"unit,omitempty"`
}

// Severity identifies the severity of a validation issue. The supported
// values match MAIN.md §7.3. The zero value is invalid.
type Severity string

const (
	SeverityInfo  Severity = "info"
	SeverityWarn  Severity = "warn"
	SeverityError Severity = "error"
)

// Validate rejects the zero value and unknown severities.
func (s Severity) Validate() error {
	switch s {
	case SeverityInfo, SeverityWarn, SeverityError:
		return nil
	}
	return fmt.Errorf("%w: unknown severity %q", ErrInvalidValue, s)
}

// UnmarshalJSON rejects unknown severity strings.
func (s *Severity) UnmarshalJSON(data []byte) error {
	var value string
	if err := json.Unmarshal(data, &value); err != nil {
		return err
	}
	parsed := Severity(value)
	if err := parsed.Validate(); err != nil {
		return err
	}
	*s = parsed
	return nil
}

// Warning is a structured validation or model warning. Consumers preserve
// append order; this type does not log, format API errors, or sort warnings.
type Warning struct {
	Code     string   `json:"code" yaml:"code"`
	Message  string   `json:"message" yaml:"message"`
	Severity Severity `json:"severity" yaml:"severity"`
}

// Validate requires a code, human-readable message, and supported severity.
func (w Warning) Validate() error {
	if strings.TrimSpace(w.Code) == "" || strings.TrimSpace(w.Message) == "" {
		return fmt.Errorf("%w: warning code and message are required", ErrInvalidValue)
	}
	return w.Severity.Validate()
}

func finite(value float64) bool { return !math.IsNaN(value) && !math.IsInf(value, 0) }
