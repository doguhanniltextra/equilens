// Copyright 2026 doguhanniltextra
// SPDX-License-Identifier: Apache-2.0

package cache

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"time"

	"github.com/equilens/equilens/internal/data"
	"github.com/equilens/equilens/internal/fin"
)

// ProviderConfig configures a caching DataProvider wrapper.
type ProviderConfig struct {
	// ProviderName identifies the wrapped provider in canonical cache keys.
	ProviderName string

	// Params holds optional provider-level request parameters included in
	// canonical cache keys (for example, adjustment mode or endpoint variant).
	Params map[string]string

	// TTL overrides Store's DefaultTTL for entries written by this wrapper
	// when positive.
	TTL time.Duration
}

// Provider wraps an underlying data.DataProvider with a two-tier Store.
// Successful responses are cached as JSON payloads; errors from the
// underlying provider are never cached.
type Provider struct {
	inner  data.DataProvider
	store  *Store
	name   string
	params map[string]string
	ttl    time.Duration
}

// Compile-time check that *Provider implements data.DataProvider.
var _ data.DataProvider = (*Provider)(nil)

// NewProvider wraps inner with store using cfg.
func NewProvider(inner data.DataProvider, store *Store, cfg ProviderConfig) (*Provider, error) {
	if inner == nil {
		return nil, fmt.Errorf("%w: underlying DataProvider is required", data.ErrInvalidData)
	}
	if store == nil {
		return nil, fmt.Errorf("%w: cache Store is required", data.ErrInvalidData)
	}
	name := cfg.ProviderName
	if name == "" {
		name = "default"
	}
	var params map[string]string
	if len(cfg.Params) > 0 {
		params = maps.Clone(cfg.Params)
	}
	return &Provider{
		inner:  inner,
		store:  store,
		name:   name,
		params: params,
		ttl:    cfg.TTL,
	}, nil
}

// Prices returns price observations for ticker in [from, to], serving from
// cache when fresh and intact, or fetching from the underlying provider.
func (p *Provider) Prices(ctx context.Context, ticker string, from, to time.Time) ([]fin.PricePoint, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	key := Key{
		Provider: p.name,
		Kind:     "prices",
		Symbol:   ticker,
		From:     from,
		To:       to,
		Params:   p.params,
	}
	if raw, _, ok, _ := p.store.Get(key); ok {
		var pts []fin.PricePoint
		if err := json.Unmarshal(raw, &pts); err == nil {
			return pts, nil
		}
		// Corrupt JSON payload: fall through to underlying provider.
	}

	pts, err := p.inner.Prices(ctx, ticker, from, to)
	if err != nil {
		return nil, err
	}
	if raw, err := json.Marshal(pts); err == nil {
		_, _ = p.store.Put(key, raw, p.ttl)
	}
	return pts, nil
}

// Benchmark returns benchmark price observations for symbol in [from, to],
// serving from cache when fresh and intact.
func (p *Provider) Benchmark(ctx context.Context, symbol string, from, to time.Time) ([]fin.PricePoint, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	key := Key{
		Provider: p.name,
		Kind:     "benchmark",
		Symbol:   symbol,
		From:     from,
		To:       to,
		Params:   p.params,
	}
	if raw, _, ok, _ := p.store.Get(key); ok {
		var pts []fin.PricePoint
		if err := json.Unmarshal(raw, &pts); err == nil {
			return pts, nil
		}
	}

	pts, err := p.inner.Benchmark(ctx, symbol, from, to)
	if err != nil {
		return nil, err
	}
	if raw, err := json.Marshal(pts); err == nil {
		_, _ = p.store.Put(key, raw, p.ttl)
	}
	return pts, nil
}

// Fundamentals returns company fundamentals for ticker, serving from cache
// when fresh and intact.
func (p *Provider) Fundamentals(ctx context.Context, ticker string) (*fin.Fundamentals, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	key := Key{
		Provider: p.name,
		Kind:     "fundamentals",
		Symbol:   ticker,
		Params:   p.params,
	}
	if raw, _, ok, _ := p.store.Get(key); ok {
		var f fin.Fundamentals
		if err := json.Unmarshal(raw, &f); err == nil {
			return &f, nil
		}
	}

	f, err := p.inner.Fundamentals(ctx, ticker)
	if err != nil {
		return nil, err
	}
	if f != nil {
		if raw, err := json.Marshal(f); err == nil {
			_, _ = p.store.Put(key, raw, p.ttl)
		}
	}
	return f, nil
}
