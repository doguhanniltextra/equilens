// Copyright 2026 doguhanniltextra
// SPDX-License-Identifier: Apache-2.0

package httpprovider

import (
	"context"
	"errors"
	"fmt"
	"io"
	"math/rand/v2"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/equilens/equilens/internal/data"
	"github.com/equilens/equilens/internal/fin"
)

type ctxKey int

const injectedHeadersKey ctxKey = iota

// Provider is a vendor-agnostic, concurrency-safe REST implementation of
// data.DataProvider.
type Provider struct {
	endpointBuilder   EndpointFunc
	auth              AuthInjector
	decoder           ResponseDecoder
	client            *http.Client
	requestTimeout    time.Duration
	maxResponseBytes  int64
	maxRedirects      int
	allowedHosts      map[string]struct{}
	allowInsecureHTTP bool
	maxRetries        int
	retryBudget       time.Duration
	baseBackoff       time.Duration
	maxBackoff        time.Duration
	rateLimiter       *HostRateLimiter
	redactSecrets     []string
}

// New constructs a Provider from cfg. EndpointBuilder is required.
func New(cfg Config) (*Provider, error) {
	if cfg.EndpointBuilder == nil {
		return nil, fmt.Errorf("%w: EndpointBuilder is required", data.ErrInvalidData)
	}

	decoder := cfg.Decoder
	if decoder == nil {
		decoder = JSONDecoder{}
	}

	reqTimeout := cfg.RequestTimeout
	if reqTimeout <= 0 {
		reqTimeout = defaultRequestTimeout
	}

	maxBytes := cfg.MaxResponseBytes
	if maxBytes <= 0 {
		maxBytes = defaultMaxResponseBytes
	}

	maxRedirects := cfg.MaxRedirects
	if maxRedirects == 0 {
		maxRedirects = defaultMaxRedirects
	} else if maxRedirects < 0 {
		maxRedirects = 0
	}

	maxRetries := cfg.MaxRetries
	if maxRetries == 0 {
		maxRetries = defaultMaxRetries
	} else if maxRetries < 0 {
		maxRetries = 0
	}

	retryBudget := cfg.RetryBudget
	if retryBudget <= 0 {
		retryBudget = defaultRetryBudget
	}

	baseBackoff := cfg.BaseBackoff
	if baseBackoff <= 0 {
		baseBackoff = defaultBaseBackoff
	}

	maxBackoff := cfg.MaxBackoff
	if maxBackoff <= 0 {
		maxBackoff = defaultMaxBackoff
	}
	if maxBackoff < baseBackoff {
		maxBackoff = baseBackoff
	}

	allowedHosts := make(map[string]struct{}, len(cfg.AllowedHosts))
	for _, h := range cfg.AllowedHosts {
		norm := strings.ToLower(strings.TrimSpace(h))
		if norm != "" {
			allowedHosts[norm] = struct{}{}
		}
	}

	var secrets []string
	for _, s := range cfg.RedactSecrets {
		if s != "" {
			secrets = append(secrets, s)
		}
	}

	p := &Provider{
		endpointBuilder:   cfg.EndpointBuilder,
		auth:              cfg.Auth,
		decoder:           decoder,
		requestTimeout:    reqTimeout,
		maxResponseBytes:  maxBytes,
		maxRedirects:      maxRedirects,
		allowedHosts:      allowedHosts,
		allowInsecureHTTP: cfg.AllowInsecureHTTP,
		maxRetries:        maxRetries,
		retryBudget:       retryBudget,
		baseBackoff:       baseBackoff,
		maxBackoff:        maxBackoff,
		rateLimiter:       NewHostRateLimiter(cfg.RateLimitPerHost, cfg.RateLimitBurst),
		redactSecrets:     secrets,
	}

	var baseClient http.Client
	if cfg.HTTPClient != nil {
		baseClient = *cfg.HTTPClient
	}
	// Per-attempt RequestTimeout is enforced via context.WithTimeout so that
	// deadline classification and cancellation remain consistent.
	baseClient.Timeout = 0
	baseClient.CheckRedirect = p.checkRedirect
	p.client = &baseClient

	return p, nil
}

// Prices fetches, decodes, validates, sorts, and date-filters price points for ticker.
func (p *Provider) Prices(ctx context.Context, ticker string, from, to time.Time) ([]fin.PricePoint, error) {
	return p.loadSeries(ctx, KindPrices, ticker, from, to)
}

// Benchmark fetches, decodes, validates, sorts, and date-filters benchmark points for symbol.
func (p *Provider) Benchmark(ctx context.Context, symbol string, from, to time.Time) ([]fin.PricePoint, error) {
	return p.loadSeries(ctx, KindBenchmark, symbol, from, to)
}

func (p *Provider) loadSeries(ctx context.Context, kind EndpointKind, symbol string, from, to time.Time) ([]fin.PricePoint, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if !from.IsZero() && !to.IsZero() && from.After(to) {
		return nil, fmt.Errorf("%w: from %s is after to %s", data.ErrInvalidDateRange, from.Format(time.RFC3339), to.Format(time.RFC3339))
	}
	normSymbol := strings.ToUpper(strings.TrimSpace(symbol))
	if normSymbol == "" {
		return nil, fmt.Errorf("%w: empty ticker/symbol", data.ErrInvalidData)
	}

	req := Request{
		Kind:   kind,
		Symbol: normSymbol,
		From:   from,
		To:     to,
	}
	body, secrets, err := p.fetchWithRetry(ctx, req)
	if err != nil {
		return nil, p.sanitize(err, secrets)
	}

	var decoded fin.PriceSeries
	switch kind {
	case KindPrices:
		decoded, err = p.decoder.DecodePrices(ctx, normSymbol, strings.NewReader(string(body)))
	case KindBenchmark:
		decoded, err = p.decoder.DecodeBenchmark(ctx, normSymbol, strings.NewReader(string(body)))
	default:
		err = fmt.Errorf("%w: unsupported series kind %q", data.ErrInvalidData, kind)
	}
	if err != nil {
		return nil, p.sanitize(err, secrets)
	}

	series, err := fin.NewPriceSeries(decoded)
	if err != nil {
		return nil, p.sanitize(classifyFinError(err), secrets)
	}
	if len(series) == 0 {
		return nil, p.sanitize(fmt.Errorf("%w: no price points found", data.ErrInvalidData), secrets)
	}

	return filterPriceRange(series, from, to), nil
}

// Fundamentals fetches, decodes, normalizes, and validates fundamentals for ticker.
func (p *Provider) Fundamentals(ctx context.Context, ticker string) (*fin.Fundamentals, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	normTicker := strings.ToUpper(strings.TrimSpace(ticker))
	if normTicker == "" {
		return nil, fmt.Errorf("%w: empty ticker", data.ErrInvalidData)
	}

	req := Request{
		Kind:   KindFundamentals,
		Symbol: normTicker,
	}
	body, secrets, err := p.fetchWithRetry(ctx, req)
	if err != nil {
		return nil, p.sanitize(err, secrets)
	}

	fund, err := p.decoder.DecodeFundamentals(ctx, normTicker, strings.NewReader(string(body)))
	if err != nil {
		return nil, p.sanitize(err, secrets)
	}
	if fund == nil {
		return nil, p.sanitize(fmt.Errorf("%w: decoder returned nil fundamentals", data.ErrInvalidData), secrets)
	}

	norm, err := fund.Normalize()
	if err != nil {
		return nil, p.sanitize(classifyFinError(err), secrets)
	}
	if !strings.EqualFold(strings.TrimSpace(norm.Ticker), normTicker) {
		return nil, p.sanitize(fmt.Errorf("%w: fundamentals ticker %q does not match requested %q", data.ErrInvalidData, norm.Ticker, ticker), secrets)
	}

	return &norm, nil
}

func (p *Provider) fetchWithRetry(ctx context.Context, req Request) ([]byte, []string, error) {
	rawURL, err := p.endpointBuilder(ctx, req)
	if err != nil {
		return nil, nil, err
	}
	targetURL, err := p.validateTargetURL(rawURL)
	if err != nil {
		return nil, nil, err
	}

	budgetDeadline := time.Now().Add(p.retryBudget)
	var collectedSecrets []string

	for attempt := 0; ; attempt++ {
		if err := ctx.Err(); err != nil {
			return nil, collectedSecrets, err
		}
		if err := p.rateLimiter.Wait(ctx, targetURL.Host); err != nil {
			return nil, collectedSecrets, err
		}

		body, secrets, retryAfter, retryable, attemptErr := p.doAttempt(ctx, targetURL)
		if len(secrets) > 0 {
			collectedSecrets = append(collectedSecrets, secrets...)
		}
		if attemptErr == nil {
			return body, collectedSecrets, nil
		}
		if !retryable || attempt >= p.maxRetries {
			return nil, collectedSecrets, attemptErr
		}

		delay := computeBackoff(attempt, p.baseBackoff, p.maxBackoff)
		if retryAfter > 0 {
			if retryAfter > p.maxBackoff {
				delay = p.maxBackoff
			} else {
				delay = retryAfter
			}
		}

		remaining := time.Until(budgetDeadline)
		if remaining <= 0 || delay > remaining {
			return nil, collectedSecrets, attemptErr
		}

		timer := time.NewTimer(delay)
		select {
		case <-ctx.Done():
			timer.Stop()
			return nil, collectedSecrets, ctx.Err()
		case <-timer.C:
		}
	}
}

func (p *Provider) doAttempt(ctx context.Context, targetURL *url.URL) (body []byte, secrets []string, retryAfter time.Duration, retryable bool, err error) {
	attemptCtx, cancel := context.WithTimeout(ctx, p.requestTimeout)
	defer cancel()

	httpReq, err := http.NewRequestWithContext(attemptCtx, http.MethodGet, targetURL.String(), nil)
	if err != nil {
		return nil, nil, 0, false, fmt.Errorf("%w: %v", data.ErrInvalidData, err)
	}
	httpReq.Header.Set("Accept", "application/json")

	if p.auth != nil {
		if err := p.auth(attemptCtx, httpReq); err != nil {
			return nil, nil, 0, false, fmt.Errorf("auth injection failed: %w", err)
		}
		var injectedNames []string
		for name, vals := range httpReq.Header {
			if strings.EqualFold(name, "Accept") {
				continue
			}
			injectedNames = append(injectedNames, name)
			for _, v := range vals {
				if v != "" {
					secrets = append(secrets, v)
				}
			}
		}
		if len(injectedNames) > 0 {
			httpReq = httpReq.WithContext(context.WithValue(attemptCtx, injectedHeadersKey, injectedNames))
		}
	}

	resp, err := p.client.Do(httpReq)
	if err != nil {
		if ctx.Err() != nil {
			return nil, secrets, 0, false, ctx.Err()
		}
		if errors.Is(attemptCtx.Err(), context.DeadlineExceeded) {
			return nil, secrets, 0, true, fmt.Errorf("request timed out after %s: %w", p.requestTimeout, err)
		}
		return nil, secrets, 0, isTransientNetError(err), err
	}
	defer resp.Body.Close()

	limited := io.LimitReader(resp.Body, p.maxResponseBytes+1)
	body, readErr := io.ReadAll(limited)
	if readErr != nil {
		if ctx.Err() != nil {
			return nil, secrets, 0, false, ctx.Err()
		}
		if errors.Is(attemptCtx.Err(), context.DeadlineExceeded) {
			return nil, secrets, 0, true, fmt.Errorf("response read timed out: %w", readErr)
		}
		return nil, secrets, 0, true, fmt.Errorf("reading response body: %w", readErr)
	}
	if int64(len(body)) > p.maxResponseBytes {
		return nil, secrets, 0, false, fmt.Errorf("%w: response body exceeds limit of %d bytes", data.ErrInvalidData, p.maxResponseBytes)
	}

	switch {
	case resp.StatusCode >= 200 && resp.StatusCode < 300:
		return body, secrets, 0, false, nil
	case resp.StatusCode == http.StatusTooManyRequests:
		ra := parseRetryAfter(resp.Header.Get("Retry-After"))
		return nil, secrets, ra, true, fmt.Errorf("http %d: too many requests", resp.StatusCode)
	case resp.StatusCode == http.StatusRequestTimeout || (resp.StatusCode >= 500 && resp.StatusCode <= 599):
		return nil, secrets, 0, true, fmt.Errorf("http %d: %s", resp.StatusCode, http.StatusText(resp.StatusCode))
	case resp.StatusCode == http.StatusNotFound:
		return nil, secrets, 0, false, fmt.Errorf("%w: http 404", data.ErrNotFound)
	default:
		return nil, secrets, 0, false, fmt.Errorf("%w: http %d: %s", data.ErrInvalidData, resp.StatusCode, http.StatusText(resp.StatusCode))
	}
}

func (p *Provider) validateTargetURL(rawURL string) (*url.URL, error) {
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil {
		return nil, fmt.Errorf("%w: invalid endpoint URL: %v", data.ErrInvalidData, err)
	}
	if u.Host == "" || u.Hostname() == "" {
		return nil, fmt.Errorf("%w: endpoint URL missing host", data.ErrInvalidData)
	}
	if err := p.validateScheme(u); err != nil {
		return nil, err
	}
	if len(p.allowedHosts) > 0 {
		if _, ok := p.allowedHosts[strings.ToLower(u.Hostname())]; !ok {
			return nil, fmt.Errorf("%w: host %q is not in AllowedHosts", data.ErrInvalidData, u.Hostname())
		}
	}
	return u, nil
}

func (p *Provider) validateScheme(u *url.URL) error {
	switch strings.ToLower(u.Scheme) {
	case "https":
		return nil
	case "http":
		if p.allowInsecureHTTP || isLoopbackHost(u.Hostname()) {
			return nil
		}
		return fmt.Errorf("%w: insecure http scheme disallowed for non-loopback host %q", data.ErrInvalidData, u.Hostname())
	default:
		return fmt.Errorf("%w: unsupported URL scheme %q", data.ErrInvalidData, u.Scheme)
	}
}

func (p *Provider) checkRedirect(req *http.Request, via []*http.Request) error {
	if len(via) > p.maxRedirects {
		return fmt.Errorf("%w: stopped after %d redirects", data.ErrInvalidData, p.maxRedirects)
	}
	if err := p.validateScheme(req.URL); err != nil {
		return err
	}

	origin := via[0].URL
	originHost := strings.ToLower(origin.Hostname())
	targetHost := strings.ToLower(req.URL.Hostname())

	if len(p.allowedHosts) > 0 {
		if _, ok := p.allowedHosts[targetHost]; !ok {
			return fmt.Errorf("%w: redirect host %q is not in AllowedHosts", data.ErrInvalidData, req.URL.Hostname())
		}
	} else if targetHost != originHost {
		return fmt.Errorf("%w: cross-host redirect from %q to %q disallowed", data.ErrInvalidData, origin.Hostname(), req.URL.Hostname())
	}

	if !strings.EqualFold(origin.Host, req.URL.Host) || !strings.EqualFold(origin.Scheme, req.URL.Scheme) {
		req.Header.Del("Authorization")
		req.Header.Del("Proxy-Authorization")
		req.Header.Del("Cookie")
		if names, ok := req.Context().Value(injectedHeadersKey).([]string); ok {
			for _, name := range names {
				req.Header.Del(name)
			}
		}
	}
	return nil
}

func (p *Provider) sanitize(err error, requestSecrets []string) error {
	if err == nil {
		return nil
	}
	all := make([]string, 0, len(p.redactSecrets)+len(requestSecrets))
	all = append(all, p.redactSecrets...)
	all = append(all, requestSecrets...)
	return SanitizeError(err, all...)
}

func isLoopbackHost(host string) bool {
	if strings.EqualFold(host, "localhost") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

func isTransientNetError(err error) bool {
	if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
		return true
	}
	var netErr net.Error
	if errors.As(err, &netErr) {
		return netErr.Timeout()
	}
	return false
}

func parseRetryAfter(val string) time.Duration {
	val = strings.TrimSpace(val)
	if val == "" {
		return 0
	}
	if secs, err := strconv.Atoi(val); err == nil {
		if secs <= 0 {
			return 0
		}
		return time.Duration(secs) * time.Second
	}
	if t, err := http.ParseTime(val); err == nil {
		d := time.Until(t)
		if d > 0 {
			return d
		}
	}
	return 0
}

func computeBackoff(attempt int, base, maxDelay time.Duration) time.Duration {
	if attempt < 0 {
		attempt = 0
	}
	delay := base
	for i := 0; i < attempt; i++ {
		if delay >= maxDelay {
			delay = maxDelay
			break
		}
		if delay > maxDelay/2 {
			delay = maxDelay
			break
		}
		delay *= 2
	}
	if delay <= 1 {
		return delay
	}
	half := delay / 2
	return half + time.Duration(rand.Int64N(int64(delay-half)+1))
}

func filterPriceRange(series fin.PriceSeries, from, to time.Time) []fin.PricePoint {
	if from.IsZero() && to.IsZero() {
		return append([]fin.PricePoint(nil), series...)
	}
	var fromDate, toDate fin.Date
	if !from.IsZero() {
		fromDate = fin.Date(from.UTC().Format("2006-01-02"))
	}
	if !to.IsZero() {
		toDate = fin.Date(to.UTC().Format("2006-01-02"))
	}
	out := make([]fin.PricePoint, 0, len(series))
	for _, pt := range series {
		if fromDate != "" && pt.Date < fromDate {
			continue
		}
		if toDate != "" && pt.Date > toDate {
			continue
		}
		out = append(out, pt)
	}
	return out
}
