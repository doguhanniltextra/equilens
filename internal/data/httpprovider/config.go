// Copyright 2026 doguhanniltextra
// SPDX-License-Identifier: Apache-2.0

package httpprovider

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/equilens/equilens/internal/data"
	"github.com/equilens/equilens/internal/fin"
)

const (
	defaultRequestTimeout   = 10 * time.Second
	defaultMaxResponseBytes = 10 << 20 // 10 MiB
	defaultMaxRedirects     = 3
	defaultMaxRetries       = 3
	defaultRetryBudget      = 30 * time.Second
	defaultBaseBackoff      = 100 * time.Millisecond
	defaultMaxBackoff       = 5 * time.Second
)

// EndpointKind identifies which DataProvider dataset is being requested.
type EndpointKind string

const (
	KindPrices       EndpointKind = "prices"
	KindBenchmark    EndpointKind = "benchmark"
	KindFundamentals EndpointKind = "fundamentals"
)

// Request describes an abstract dataset fetch passed to EndpointFunc.
type Request struct {
	Kind   EndpointKind
	Symbol string
	From   time.Time
	To     time.Time
}

// EndpointFunc builds the target URL for a given Request.
// Callers must supply their own endpoint mapping; no vendor URLs are built in.
type EndpointFunc func(ctx context.Context, req Request) (string, error)

// TemplateEndpoints configures URL templates for each dataset kind.
// Supported placeholders are {symbol}, {from}, and {to}. {symbol} is escaped
// with url.PathEscape; {from} and {to} are formatted as YYYY-MM-DD in UTC
// (or empty when zero).
type TemplateEndpoints struct {
	Prices       string
	Benchmark    string
	Fundamentals string
}

// EndpointFunc returns an EndpointFunc backed by the configured URL templates.
func (t TemplateEndpoints) EndpointFunc() EndpointFunc {
	return func(_ context.Context, req Request) (string, error) {
		var tmpl string
		switch req.Kind {
		case KindPrices:
			tmpl = t.Prices
		case KindBenchmark:
			tmpl = t.Benchmark
		case KindFundamentals:
			tmpl = t.Fundamentals
		default:
			return "", fmt.Errorf("%w: unsupported endpoint kind %q", data.ErrInvalidData, req.Kind)
		}
		if strings.TrimSpace(tmpl) == "" {
			return "", fmt.Errorf("%w: no %s endpoint configured for %q", data.ErrNotFound, req.Kind, req.Symbol)
		}
		fromStr := ""
		if !req.From.IsZero() {
			fromStr = req.From.UTC().Format("2006-01-02")
		}
		toStr := ""
		if !req.To.IsZero() {
			toStr = req.To.UTC().Format("2006-01-02")
		}
		replacer := strings.NewReplacer(
			"{symbol}", url.PathEscape(req.Symbol),
			"{from}", fromStr,
			"{to}", toStr,
		)
		return replacer.Replace(tmpl), nil
	}
}

// AuthInjector attaches authentication credentials to an outgoing HTTP request.
type AuthInjector func(ctx context.Context, req *http.Request) error

// BearerTokenAuth returns an AuthInjector that sets an Authorization: Bearer
// header using token.
func BearerTokenAuth(token string) AuthInjector {
	return func(_ context.Context, req *http.Request) error {
		if strings.TrimSpace(token) == "" {
			return fmt.Errorf("%w: empty bearer token", data.ErrInvalidData)
		}
		req.Header.Set("Authorization", "Bearer "+token)
		return nil
	}
}

// HeaderAuth returns an AuthInjector that sets headerName to value.
func HeaderAuth(headerName, value string) AuthInjector {
	return func(_ context.Context, req *http.Request) error {
		if strings.TrimSpace(headerName) == "" || strings.TrimSpace(value) == "" {
			return fmt.Errorf("%w: header auth name and value are required", data.ErrInvalidData)
		}
		req.Header.Set(headerName, value)
		return nil
	}
}

// ResponseDecoder parses raw HTTP response bodies into validated domain types.
type ResponseDecoder interface {
	DecodePrices(ctx context.Context, symbol string, r io.Reader) (fin.PriceSeries, error)
	DecodeBenchmark(ctx context.Context, symbol string, r io.Reader) (fin.PriceSeries, error)
	DecodeFundamentals(ctx context.Context, ticker string, r io.Reader) (*fin.Fundamentals, error)
}

// JSONDecoder is the default ResponseDecoder expecting JSON arrays of
// fin.PricePoint for prices/benchmarks and a JSON fin.Fundamentals object for
// fundamentals.
type JSONDecoder struct{}

// DecodePrices decodes and validates a JSON price series.
func (JSONDecoder) DecodePrices(ctx context.Context, _ string, r io.Reader) (fin.PriceSeries, error) {
	return decodePriceSeriesJSON(ctx, r)
}

// DecodeBenchmark decodes and validates a JSON benchmark series.
func (JSONDecoder) DecodeBenchmark(ctx context.Context, _ string, r io.Reader) (fin.PriceSeries, error) {
	return decodePriceSeriesJSON(ctx, r)
}

// DecodeFundamentals decodes, normalizes, and validates JSON fundamentals.
func (JSONDecoder) DecodeFundamentals(ctx context.Context, _ string, r io.Reader) (*fin.Fundamentals, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	var raw fin.Fundamentals
	if err := decodeStrictJSON(r, &raw); err != nil {
		return nil, fmt.Errorf("%w: invalid JSON fundamentals: %v", data.ErrInvalidData, err)
	}
	norm, err := raw.Normalize()
	if err != nil {
		return nil, classifyFinError(err)
	}
	return &norm, nil
}

func decodePriceSeriesJSON(ctx context.Context, r io.Reader) (fin.PriceSeries, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	var points []fin.PricePoint
	if err := decodeStrictJSON(r, &points); err != nil {
		return nil, fmt.Errorf("%w: invalid JSON prices: %v", data.ErrInvalidData, err)
	}
	if len(points) == 0 {
		return nil, fmt.Errorf("%w: no price points found", data.ErrInvalidData)
	}
	series, err := fin.NewPriceSeries(points)
	if err != nil {
		return nil, classifyFinError(err)
	}
	return series, nil
}

func decodeStrictJSON(r io.Reader, dst any) error {
	dec := json.NewDecoder(r)
	if err := dec.Decode(dst); err != nil {
		return err
	}
	var trailing any
	if err := dec.Decode(&trailing); !errors.Is(err, io.EOF) {
		if err == nil {
			return errors.New("unexpected trailing JSON data")
		}
		return err
	}
	return nil
}

func classifyFinError(err error) error {
	if strings.Contains(err.Error(), "duplicate") {
		return fmt.Errorf("%w: %w", data.ErrDuplicateRecord, err)
	}
	return fmt.Errorf("%w: %w", data.ErrInvalidData, err)
}

// Config configures a Provider.
type Config struct {
	// EndpointBuilder constructs the request URL for each dataset call. Required.
	EndpointBuilder EndpointFunc

	// Auth injects authentication headers into each outgoing request. Optional.
	Auth AuthInjector

	// Decoder parses HTTP response bodies into domain types. Defaults to JSONDecoder.
	Decoder ResponseDecoder

	// HTTPClient is an optional base HTTP client whose Transport is reused.
	// Provider installs its own CheckRedirect policy on a shallow copy.
	HTTPClient *http.Client

	// RequestTimeout bounds each individual HTTP attempt. Defaults to 10s.
	RequestTimeout time.Duration

	// MaxResponseBytes caps the response body size read per attempt. Defaults to 10 MiB.
	MaxResponseBytes int64

	// MaxRedirects caps HTTP redirects followed per attempt. Defaults to 3.
	// Set to a negative value to disallow all redirects.
	MaxRedirects int

	// AllowedHosts restricts initial requests and redirects to the listed
	// hostnames (case-insensitive, without port). When empty, initial requests
	// may target any host allowed by scheme policy, and redirects must stay on
	// the initial host.
	AllowedHosts []string

	// AllowInsecureHTTP permits plain http:// URLs for non-loopback hosts.
	// Loopback hosts (localhost, 127.0.0.1, ::1) are always permitted for
	// local testing.
	AllowInsecureHTTP bool

	// MaxRetries caps retry attempts after the initial try. Defaults to 3.
	// Set to a negative value to disable retries.
	MaxRetries int

	// RetryBudget caps total elapsed time across all attempts and backoffs
	// for a single DataProvider call. Defaults to 30s.
	RetryBudget time.Duration

	// BaseBackoff is the initial exponential backoff delay. Defaults to 100ms.
	BaseBackoff time.Duration

	// MaxBackoff caps any single backoff sleep. Defaults to 5s.
	MaxBackoff time.Duration

	// RateLimitPerHost sets the per-host requests-per-second token-bucket rate.
	// Values <= 0 disable rate limiting.
	RateLimitPerHost float64

	// RateLimitBurst sets the per-host token-bucket burst size. Defaults to 1.
	RateLimitBurst int

	// RedactSecrets lists additional secret substrings to strip from errors.
	RedactSecrets []string
}
