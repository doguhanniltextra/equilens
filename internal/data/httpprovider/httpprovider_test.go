// Copyright 2026 doguhanniltextra
// SPDX-License-Identifier: Apache-2.0

package httpprovider_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/equilens/equilens/internal/data"
	"github.com/equilens/equilens/internal/data/httpprovider"
	"github.com/equilens/equilens/internal/fin"
)

var _ data.DataProvider = (*httpprovider.Provider)(nil)

func TestNewValidation(t *testing.T) {
	if _, err := httpprovider.New(httpprovider.Config{}); !errors.Is(err, data.ErrInvalidData) {
		t.Fatalf("expected ErrInvalidData for missing EndpointBuilder, got %v", err)
	}
}

func TestSuccessPricesBenchmarkFundamentals(t *testing.T) {
	var gotAuth []string
	var mu sync.Mutex

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		gotAuth = append(gotAuth, r.Header.Get("Authorization"))
		mu.Unlock()

		w.Header().Set("Content-Type", "application/json")
		switch {
		case strings.HasPrefix(r.URL.Path, "/prices/"):
			// Return unsorted points to verify sorting and date filtering.
			fmt.Fprint(w, `[
				{"date":"2026-01-05","open":12,"high":13,"low":11,"close":12.5,"adj_close":12.5,"volume":200},
				{"date":"2026-01-02","open":10,"high":11,"low":9,"close":10.5,"adj_close":10.5,"volume":100},
				{"date":"2026-01-10","open":14,"high":15,"low":13,"close":14.5,"adj_close":14.5,"volume":300}
			]`)
		case strings.HasPrefix(r.URL.Path, "/benchmarks/"):
			fmt.Fprint(w, `[
				{"date":"2026-01-02","open":100,"high":102,"low":99,"close":101,"adj_close":101,"volume":1000}
			]`)
		case strings.HasPrefix(r.URL.Path, "/fundamentals/"):
			fmt.Fprint(w, `{
				"ticker":"SYNTH",
				"currency":"USD",
				"shares_out":1000000,
				"diluted_shares":1050000,
				"inflation":"nominal",
				"periods":[
					{
						"fiscal_year":2025,
						"period":{"start":"2025-01-01T00:00:00Z","end":"2026-01-01T00:00:00Z","kind":"FY"},
						"period_type":"annual",
						"revenue":5000000,
						"ebitda":1200000,
						"ebit":1000000,
						"net_income":750000,
						"d_and_a":200000,
						"cap_ex":150000,
						"change_nwc":25000,
						"cash":800000,
						"debt":400000,
						"minority_interest":0,
						"preferred_equity":0,
						"book_value_equity":3000000,
						"dividends_per_share":0.5
					}
				]
			}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	p, err := httpprovider.New(httpprovider.Config{
		EndpointBuilder: httpprovider.TemplateEndpoints{
			Prices:       srv.URL + "/prices/{symbol}?from={from}&to={to}",
			Benchmark:    srv.URL + "/benchmarks/{symbol}?from={from}&to={to}",
			Fundamentals: srv.URL + "/fundamentals/{symbol}",
		}.EndpointFunc(),
		Auth: httpprovider.BearerTokenAuth("secret-token-123"),
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}

	ctx := context.Background()
	from := time.Date(2026, 1, 2, 0, 0, 0, 0, time.UTC)
	to := time.Date(2026, 1, 6, 0, 0, 0, 0, time.UTC)

	prices, err := p.Prices(ctx, "synth", from, to)
	if err != nil {
		t.Fatalf("Prices: %v", err)
	}
	if len(prices) != 2 {
		t.Fatalf("expected 2 filtered price points, got %d", len(prices))
	}
	if prices[0].Date != "2026-01-02" || prices[1].Date != "2026-01-05" {
		t.Fatalf("unexpected sorted dates: %+v", prices)
	}

	bench, err := p.Benchmark(ctx, "IDX", time.Time{}, time.Time{})
	if err != nil {
		t.Fatalf("Benchmark: %v", err)
	}
	if len(bench) != 1 || bench[0].Close != 101 {
		t.Fatalf("unexpected benchmark: %+v", bench)
	}

	fund, err := p.Fundamentals(ctx, "synth")
	if err != nil {
		t.Fatalf("Fundamentals: %v", err)
	}
	if fund.Ticker != "SYNTH" || fund.Currency != "USD" || len(fund.Periods) != 1 {
		t.Fatalf("unexpected fundamentals: %+v", fund)
	}

	mu.Lock()
	defer mu.Unlock()
	if len(gotAuth) != 3 {
		t.Fatalf("expected 3 requests, got %d", len(gotAuth))
	}
	for i, auth := range gotAuth {
		if auth != "Bearer secret-token-123" {
			t.Fatalf("request %d auth = %q, want Bearer secret-token-123", i, auth)
		}
	}

	// Verify invalid date range and empty ticker errors.
	if _, err := p.Prices(ctx, "SYNTH", to, from); !errors.Is(err, data.ErrInvalidDateRange) {
		t.Fatalf("expected ErrInvalidDateRange, got %v", err)
	}
	if _, err := p.Fundamentals(ctx, "   "); !errors.Is(err, data.ErrInvalidData) {
		t.Fatalf("expected ErrInvalidData for empty ticker, got %v", err)
	}
}

type customEnvelopeDecoder struct{}

func (customEnvelopeDecoder) DecodePrices(_ context.Context, _ string, r io.Reader) (fin.PriceSeries, error) {
	var env struct {
		Items []fin.PricePoint `json:"items"`
	}
	if err := json.NewDecoder(r).Decode(&env); err != nil {
		return nil, fmt.Errorf("%w: %v", data.ErrInvalidData, err)
	}
	return env.Items, nil
}

func (d customEnvelopeDecoder) DecodeBenchmark(ctx context.Context, symbol string, r io.Reader) (fin.PriceSeries, error) {
	return d.DecodePrices(ctx, symbol, r)
}

func (customEnvelopeDecoder) DecodeFundamentals(_ context.Context, _ string, r io.Reader) (*fin.Fundamentals, error) {
	return nil, errors.New("not implemented")
}

func TestCustomDecoderSeam(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"items":[{"date":"2026-02-01","open":20,"high":21,"low":19,"close":20.5,"adj_close":20.5,"volume":50}]}`)
	}))
	defer srv.Close()

	p, err := httpprovider.New(httpprovider.Config{
		EndpointBuilder: func(_ context.Context, req httpprovider.Request) (string, error) {
			return srv.URL + "/" + req.Symbol, nil
		},
		Decoder: customEnvelopeDecoder{},
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	pts, err := p.Prices(context.Background(), "CUST", time.Time{}, time.Time{})
	if err != nil {
		t.Fatalf("Prices: %v", err)
	}
	if len(pts) != 1 || pts[0].Close != 20.5 {
		t.Fatalf("unexpected decoded prices: %+v", pts)
	}
}

func TestRetryAndRecovery(t *testing.T) {
	var attempts atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := attempts.Add(1)
		switch n {
		case 1:
			w.WriteHeader(http.StatusServiceUnavailable)
		case 2:
			w.Header().Set("Retry-After", "0")
			w.WriteHeader(http.StatusTooManyRequests)
		default:
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprint(w, `[{"date":"2026-01-02","open":10,"high":11,"low":9,"close":10,"adj_close":10,"volume":100}]`)
		}
	}))
	defer srv.Close()

	p, err := httpprovider.New(httpprovider.Config{
		EndpointBuilder: httpprovider.TemplateEndpoints{Prices: srv.URL + "/{symbol}"}.EndpointFunc(),
		MaxRetries:      3,
		BaseBackoff:     5 * time.Millisecond,
		MaxBackoff:      20 * time.Millisecond,
		RetryBudget:     2 * time.Second,
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}

	pts, err := p.Prices(context.Background(), "SYNTH", time.Time{}, time.Time{})
	if err != nil {
		t.Fatalf("expected recovery after retries, got %v", err)
	}
	if len(pts) != 1 || attempts.Load() != 3 {
		t.Fatalf("expected 1 point and 3 attempts, got %d points and %d attempts", len(pts), attempts.Load())
	}
}

func TestRetryTimeoutRecovery(t *testing.T) {
	var attempts atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if attempts.Add(1) == 1 {
			time.Sleep(80 * time.Millisecond)
			return
		}
		fmt.Fprint(w, `[{"date":"2026-01-02","open":10,"high":11,"low":9,"close":10,"adj_close":10,"volume":100}]`)
	}))
	defer srv.Close()

	p, err := httpprovider.New(httpprovider.Config{
		EndpointBuilder: httpprovider.TemplateEndpoints{Prices: srv.URL + "/{symbol}"}.EndpointFunc(),
		RequestTimeout:  25 * time.Millisecond,
		MaxRetries:      2,
		BaseBackoff:     5 * time.Millisecond,
		MaxBackoff:      10 * time.Millisecond,
		RetryBudget:     time.Second,
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}

	pts, err := p.Prices(context.Background(), "SLOW", time.Time{}, time.Time{})
	if err != nil {
		t.Fatalf("expected recovery after timeout, got %v", err)
	}
	if len(pts) != 1 || attempts.Load() != 2 {
		t.Fatalf("expected 2 attempts, got %d", attempts.Load())
	}
}

func TestPermanent4xxNoRetry(t *testing.T) {
	tests := []struct {
		name       string
		status     int
		wantTarget error
	}{
		{name: "400 bad request", status: http.StatusBadRequest, wantTarget: data.ErrInvalidData},
		{name: "401 unauthorized", status: http.StatusUnauthorized, wantTarget: data.ErrInvalidData},
		{name: "403 forbidden", status: http.StatusForbidden, wantTarget: data.ErrInvalidData},
		{name: "404 not found", status: http.StatusNotFound, wantTarget: data.ErrNotFound},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var attempts atomic.Int32
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				attempts.Add(1)
				w.WriteHeader(tc.status)
			}))
			defer srv.Close()

			p, err := httpprovider.New(httpprovider.Config{
				EndpointBuilder: httpprovider.TemplateEndpoints{Prices: srv.URL + "/{symbol}"}.EndpointFunc(),
				MaxRetries:      3,
				BaseBackoff:     5 * time.Millisecond,
			})
			if err != nil {
				t.Fatalf("New: %v", err)
			}

			_, err = p.Prices(context.Background(), "SYNTH", time.Time{}, time.Time{})
			if !errors.Is(err, tc.wantTarget) {
				t.Fatalf("expected %v, got %v", tc.wantTarget, err)
			}
			if attempts.Load() != 1 {
				t.Fatalf("expected exactly 1 attempt (no retries for %d), got %d", tc.status, attempts.Load())
			}
		})
	}
}

func TestRetryBudgetAndMaxRetriesExhausted(t *testing.T) {
	var attempts atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		attempts.Add(1)
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer srv.Close()

	p, err := httpprovider.New(httpprovider.Config{
		EndpointBuilder: httpprovider.TemplateEndpoints{Prices: srv.URL + "/{symbol}"}.EndpointFunc(),
		MaxRetries:      2,
		BaseBackoff:     5 * time.Millisecond,
		MaxBackoff:      10 * time.Millisecond,
		RetryBudget:     time.Second,
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	if _, err := p.Prices(context.Background(), "FAIL", time.Time{}, time.Time{}); err == nil {
		t.Fatal("expected error after exhausting retries")
	}
	if attempts.Load() != 3 {
		t.Fatalf("expected 1 initial + 2 retries = 3 attempts, got %d", attempts.Load())
	}
}

func TestRateLimitingConcurrency(t *testing.T) {
	var requests atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		fmt.Fprint(w, `[{"date":"2026-01-02","open":10,"high":11,"low":9,"close":10,"adj_close":10,"volume":100}]`)
	}))
	defer srv.Close()

	// 20 req/sec with burst 1: 4 concurrent requests require at least ~150ms total.
	p, err := httpprovider.New(httpprovider.Config{
		EndpointBuilder:  httpprovider.TemplateEndpoints{Prices: srv.URL + "/{symbol}"}.EndpointFunc(),
		RateLimitPerHost: 20,
		RateLimitBurst:   1,
		MaxRetries:       -1,
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}

	const n = 4
	start := time.Now()
	var wg sync.WaitGroup
	errs := make(chan error, n)
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := p.Prices(context.Background(), "RL", time.Time{}, time.Time{})
			errs <- err
		}()
	}
	wg.Wait()
	close(errs)
	elapsed := time.Since(start)

	for err := range errs {
		if err != nil {
			t.Fatalf("concurrent request failed: %v", err)
		}
	}
	if requests.Load() != n {
		t.Fatalf("expected %d requests, got %d", n, requests.Load())
	}
	if elapsed < 100*time.Millisecond {
		t.Fatalf("expected rate-limited duration >= 100ms, got %s", elapsed)
	}
}

func TestMalformedOversizedAndInvalidResponses(t *testing.T) {
	t.Run("malformed JSON", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			fmt.Fprint(w, `[{"date":`)
		}))
		defer srv.Close()

		p, _ := httpprovider.New(httpprovider.Config{
			EndpointBuilder: httpprovider.TemplateEndpoints{Prices: srv.URL + "/{symbol}"}.EndpointFunc(),
			MaxRetries:      -1,
		})
		if _, err := p.Prices(context.Background(), "BAD", time.Time{}, time.Time{}); !errors.Is(err, data.ErrInvalidData) {
			t.Fatalf("expected ErrInvalidData, got %v", err)
		}
	})

	t.Run("duplicate date", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			fmt.Fprint(w, `[
				{"date":"2026-01-02","open":10,"high":11,"low":9,"close":10,"adj_close":10,"volume":100},
				{"date":"2026-01-02","open":10,"high":11,"low":9,"close":10,"adj_close":10,"volume":100}
			]`)
		}))
		defer srv.Close()

		p, _ := httpprovider.New(httpprovider.Config{
			EndpointBuilder: httpprovider.TemplateEndpoints{Prices: srv.URL + "/{symbol}"}.EndpointFunc(),
			MaxRetries:      -1,
		})
		if _, err := p.Prices(context.Background(), "DUP", time.Time{}, time.Time{}); !errors.Is(err, data.ErrDuplicateRecord) {
			t.Fatalf("expected ErrDuplicateRecord, got %v", err)
		}
	})

	t.Run("oversized response no retry", func(t *testing.T) {
		var attempts atomic.Int32
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			attempts.Add(1)
			fmt.Fprint(w, strings.Repeat("a", 512))
		}))
		defer srv.Close()

		p, _ := httpprovider.New(httpprovider.Config{
			EndpointBuilder:  httpprovider.TemplateEndpoints{Prices: srv.URL + "/{symbol}"}.EndpointFunc(),
			MaxResponseBytes: 128,
			MaxRetries:       3,
		})
		if _, err := p.Prices(context.Background(), "BIG", time.Time{}, time.Time{}); !errors.Is(err, data.ErrInvalidData) {
			t.Fatalf("expected ErrInvalidData for oversized response, got %v", err)
		}
		if attempts.Load() != 1 {
			t.Fatalf("expected 1 attempt for oversized response, got %d", attempts.Load())
		}
	})

	t.Run("fundamentals ticker mismatch", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			fmt.Fprint(w, `{"ticker":"OTHER","currency":"USD","shares_out":100,"diluted_shares":100,"inflation":"nominal","periods":[]}`)
		}))
		defer srv.Close()

		p, _ := httpprovider.New(httpprovider.Config{
			EndpointBuilder: httpprovider.TemplateEndpoints{Fundamentals: srv.URL + "/{symbol}"}.EndpointFunc(),
			MaxRetries:      -1,
		})
		if _, err := p.Fundamentals(context.Background(), "SYNTH"); !errors.Is(err, data.ErrInvalidData) {
			t.Fatalf("expected ErrInvalidData for ticker mismatch, got %v", err)
		}
	})
}

func TestSafeRedirectAndHostPolicy(t *testing.T) {
	t.Run("cross-host redirect blocked by default", func(t *testing.T) {
		other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			fmt.Fprint(w, `[{"date":"2026-01-02","open":10,"high":11,"low":9,"close":10,"adj_close":10,"volume":100}]`)
		}))
		defer other.Close()

		// Use localhost vs 127.0.0.1 to trigger a distinct hostname on loopback.
		otherURL := strings.Replace(other.URL, "127.0.0.1", "localhost", 1)
		origin := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			http.Redirect(w, r, otherURL+"/target", http.StatusFound)
		}))
		defer origin.Close()

		p, _ := httpprovider.New(httpprovider.Config{
			EndpointBuilder: httpprovider.TemplateEndpoints{Prices: origin.URL + "/{symbol}"}.EndpointFunc(),
			MaxRetries:      -1,
		})
		if _, err := p.Prices(context.Background(), "RED", time.Time{}, time.Time{}); !errors.Is(err, data.ErrInvalidData) {
			t.Fatalf("expected ErrInvalidData for cross-host redirect, got %v", err)
		}
	})

	t.Run("cross-host redirect allowed via AllowedHosts strips auth", func(t *testing.T) {
		var targetAuth string
		other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			targetAuth = r.Header.Get("Authorization")
			fmt.Fprint(w, `[{"date":"2026-01-02","open":10,"high":11,"low":9,"close":10,"adj_close":10,"volume":100}]`)
		}))
		defer other.Close()

		otherURL := strings.Replace(other.URL, "127.0.0.1", "localhost", 1)
		origin := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			http.Redirect(w, r, otherURL+"/target", http.StatusFound)
		}))
		defer origin.Close()

		p, _ := httpprovider.New(httpprovider.Config{
			EndpointBuilder: httpprovider.TemplateEndpoints{Prices: origin.URL + "/{symbol}"}.EndpointFunc(),
			Auth:            httpprovider.BearerTokenAuth("top-secret-bearer"),
			AllowedHosts:    []string{"127.0.0.1", "localhost"},
			MaxRetries:      -1,
		})
		pts, err := p.Prices(context.Background(), "RED", time.Time{}, time.Time{})
		if err != nil {
			t.Fatalf("expected redirect to succeed with AllowedHosts, got %v", err)
		}
		if len(pts) != 1 {
			t.Fatalf("expected 1 point, got %d", len(pts))
		}
		if targetAuth != "" {
			t.Fatalf("expected Authorization header to be stripped on cross-host redirect, got %q", targetAuth)
		}
	})

	t.Run("insecure http rejected for non-loopback", func(t *testing.T) {
		p, _ := httpprovider.New(httpprovider.Config{
			EndpointBuilder: func(_ context.Context, _ httpprovider.Request) (string, error) {
				return "http://example.com/prices/SYNTH", nil
			},
			MaxRetries: -1,
		})
		if _, err := p.Prices(context.Background(), "SYNTH", time.Time{}, time.Time{}); !errors.Is(err, data.ErrInvalidData) {
			t.Fatalf("expected ErrInvalidData for insecure http, got %v", err)
		}
	})
}

func TestSecretRedaction(t *testing.T) {
	const (
		querySecret  = "super-secret-apikey-999"
		headerSecret = "header-secret-xyz-777"
	)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNotFound)
	}))
	defer srv.Close()

	// Also test network/URL error redaction by closing server before request.
	closedSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	closedURL := closedSrv.URL
	closedSrv.Close()

	p, err := httpprovider.New(httpprovider.Config{
		EndpointBuilder: func(_ context.Context, req httpprovider.Request) (string, error) {
			return fmt.Sprintf("%s/prices/%s?apikey=%s&token=tok123", closedURL, req.Symbol, querySecret), nil
		},
		Auth:          httpprovider.HeaderAuth("X-Api-Key", headerSecret),
		RedactSecrets: []string{querySecret},
		MaxRetries:    -1,
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}

	_, err = p.Prices(context.Background(), "SEC", time.Time{}, time.Time{})
	if err == nil {
		t.Fatal("expected error from closed server")
	}
	msg := err.Error()
	if strings.Contains(msg, querySecret) || strings.Contains(msg, "tok123") || strings.Contains(msg, headerSecret) {
		t.Fatalf("secret leaked in error message: %q", msg)
	}
	if !strings.Contains(msg, "[REDACTED]") {
		t.Fatalf("expected [REDACTED] placeholder in error message: %q", msg)
	}

	// Verify direct SanitizeError preserves sentinel unwrapping and strips Bearer tokens.
	rawErr := fmt.Errorf("%w: Authorization: Bearer my-jwt-token failed for ?api_key=abc123", data.ErrInvalidData)
	sanitized := httpprovider.SanitizeError(rawErr)
	if !errors.Is(sanitized, data.ErrInvalidData) {
		t.Fatalf("expected SanitizeError to preserve ErrInvalidData")
	}
	if strings.Contains(sanitized.Error(), "my-jwt-token") || strings.Contains(sanitized.Error(), "abc123") {
		t.Fatalf("secret leaked in sanitized error: %q", sanitized.Error())
	}
}

func TestContextCancellation(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(150 * time.Millisecond)
		fmt.Fprint(w, `[{"date":"2026-01-02","open":10,"high":11,"low":9,"close":10,"adj_close":10,"volume":100}]`)
	}))
	defer srv.Close()

	p, err := httpprovider.New(httpprovider.Config{
		EndpointBuilder: httpprovider.TemplateEndpoints{Prices: srv.URL + "/{symbol}"}.EndpointFunc(),
		RequestTimeout:  time.Second,
		MaxRetries:      2,
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Millisecond)
	defer cancel()

	_, err = p.Prices(ctx, "CANCEL", time.Time{}, time.Time{})
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("expected context.DeadlineExceeded, got %v", err)
	}
}
