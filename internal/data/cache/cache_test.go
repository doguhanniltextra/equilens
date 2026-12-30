// Copyright 2026 doguhanniltextra
// SPDX-License-Identifier: Apache-2.0

package cache_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/equilens/equilens/internal/data"
	"github.com/equilens/equilens/internal/data/cache"
	"github.com/equilens/equilens/internal/fin"
)

type stubProvider struct {
	mu           sync.Mutex
	pricesCalls  atomic.Int64
	benchCalls   atomic.Int64
	fundCalls    atomic.Int64
	prices       []fin.PricePoint
	fundamentals *fin.Fundamentals
	err          error
}

func (s *stubProvider) Prices(_ context.Context, _ string, _, _ time.Time) ([]fin.PricePoint, error) {
	s.pricesCalls.Add(1)
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.err != nil {
		return nil, s.err
	}
	return append([]fin.PricePoint(nil), s.prices...), nil
}

func (s *stubProvider) Benchmark(_ context.Context, _ string, _, _ time.Time) ([]fin.PricePoint, error) {
	s.benchCalls.Add(1)
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.err != nil {
		return nil, s.err
	}
	return append([]fin.PricePoint(nil), s.prices...), nil
}

func (s *stubProvider) Fundamentals(_ context.Context, _ string) (*fin.Fundamentals, error) {
	s.fundCalls.Add(1)
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.err != nil {
		return nil, s.err
	}
	cp := *s.fundamentals
	return &cp, nil
}

func TestCanonicalKeyDeterminism(t *testing.T) {
	loc := time.FixedZone("EST", -5*3600)
	k1 := cache.Key{
		Provider: "csv",
		Kind:     "prices",
		Symbol:   " synth ",
		From:     time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC),
		To:       time.Date(2025, 1, 31, 0, 0, 0, 0, loc),
		Params:   map[string]string{"b": "2", "a": "1"},
	}
	k2 := cache.Key{
		Provider: "csv",
		Kind:     "prices",
		Symbol:   "SYNTH",
		From:     time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC),
		To:       time.Date(2025, 1, 31, 5, 0, 0, 0, time.UTC),
		Params:   map[string]string{"a": "1", "b": "2"},
	}
	if k1.Canonical() != k2.Canonical() {
		t.Fatalf("expected identical canonical keys:\n  k1=%s\n  k2=%s", k1.Canonical(), k2.Canonical())
	}
	if k1.Hash() != k2.Hash() {
		t.Fatalf("expected identical key hashes")
	}

	k3 := k1
	k3.Provider = "http"
	if k1.Hash() == k3.Hash() {
		t.Fatalf("different providers must produce different key hashes")
	}
}

func TestMemoryLRUEviction(t *testing.T) {
	store, err := cache.NewStore(cache.Config{MaxMemoryEntries: 2})
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}

	k1 := cache.Key{Provider: "p", Kind: "prices", Symbol: "A"}
	k2 := cache.Key{Provider: "p", Kind: "prices", Symbol: "B"}
	k3 := cache.Key{Provider: "p", Kind: "prices", Symbol: "C"}

	_, _ = store.Put(k1, []byte("1"), 0)
	_, _ = store.Put(k2, []byte("2"), 0)
	// Touch k1 so k2 becomes least recently used.
	if _, _, ok, _ := store.Get(k1); !ok {
		t.Fatalf("expected k1 hit")
	}
	_, _ = store.Put(k3, []byte("3"), 0)

	if store.MemoryLen() != 2 {
		t.Fatalf("expected MemoryLen=2, got %d", store.MemoryLen())
	}
	if _, _, ok, _ := store.Get(k2); ok {
		t.Fatalf("expected k2 to be evicted")
	}
	if _, _, ok, _ := store.Get(k1); !ok {
		t.Fatalf("expected k1 to remain in LRU")
	}
	if _, _, ok, _ := store.Get(k3); !ok {
		t.Fatalf("expected k3 to remain in LRU")
	}
}

func TestDiskContentAddressedAndTTLExpiry(t *testing.T) {
	dir := t.TempDir()
	now := time.Date(2025, 6, 1, 12, 0, 0, 0, time.UTC)
	clock := func() time.Time { return now }

	s1, err := cache.NewStore(cache.Config{
		MaxMemoryEntries: 1,
		DiskDir:          dir,
		DefaultTTL:       10 * time.Minute,
		Now:              clock,
	})
	if err != nil {
		t.Fatalf("NewStore s1: %v", err)
	}

	k1 := cache.Key{Provider: "p", Kind: "prices", Symbol: "AAA"}
	k2 := cache.Key{Provider: "p", Kind: "prices", Symbol: "BBB"}
	payload := []byte(`[{"date":"2025-01-02","close":100}]`)

	meta1, err := s1.Put(k1, payload, 0)
	if err != nil {
		t.Fatalf("Put k1: %v", err)
	}
	meta2, err := s1.Put(k2, payload, 0)
	if err != nil {
		t.Fatalf("Put k2: %v", err)
	}
	if meta1.ContentSHA256 != meta2.ContentSHA256 {
		t.Fatalf("identical payloads must share ContentSHA256")
	}

	// Verify only 1 blob file exists on disk (content-addressed deduplication).
	blobs, err := os.ReadDir(filepath.Join(dir, "blobs"))
	if err != nil {
		t.Fatalf("ReadDir blobs: %v", err)
	}
	if len(blobs) != 1 {
		t.Fatalf("expected 1 deduplicated blob, got %d", len(blobs))
	}

	// Fresh store reading from same disk dir hits disk cache.
	s2, err := cache.NewStore(cache.Config{
		MaxMemoryEntries: 10,
		DiskDir:          dir,
		Now:              clock,
	})
	if err != nil {
		t.Fatalf("NewStore s2: %v", err)
	}
	got, gotMeta, ok, err := s2.Get(k1)
	if err != nil || !ok || string(got) != string(payload) {
		t.Fatalf("expected disk cache hit, got ok=%v err=%v payload=%q", ok, err, string(got))
	}
	if gotMeta.ContentSHA256 != meta1.ContentSHA256 {
		t.Fatalf("metadata hash mismatch")
	}

	// Advance clock past TTL -> both memory and disk entries expire.
	now = now.Add(11 * time.Minute)
	if _, _, ok, err := s2.Get(k1); err != nil || ok {
		t.Fatalf("expected miss after TTL expiry, got ok=%v err=%v", ok, err)
	}
}

func TestCorruptCacheEntryRecovery(t *testing.T) {
	dir := t.TempDir()
	store, err := cache.NewStore(cache.Config{
		MaxMemoryEntries: 0, // force disk reads
		DiskDir:          dir,
	})
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}

	k := cache.Key{Provider: "p", Kind: "prices", Symbol: "CORRUPT"}
	meta, err := store.Put(k, []byte(`{"ok":true}`), 0)
	if err != nil {
		t.Fatalf("Put: %v", err)
	}

	// 1. Tamper with the blob content so SHA-256 no longer matches.
	blobPath := filepath.Join(dir, "blobs", meta.ContentSHA256+".blob")
	if err := os.WriteFile(blobPath, []byte(`{"tampered":true}`), 0o644); err != nil {
		t.Fatalf("WriteFile tamper: %v", err)
	}

	// Must treat corrupt entry as cache miss rather than failing.
	if _, _, ok, err := store.Get(k); err != nil || ok {
		t.Fatalf("expected corrupt blob to be treated as miss, got ok=%v err=%v", ok, err)
	}

	// 2. Write corrupt JSON into metadata file.
	metaPath := filepath.Join(dir, "meta", k.Hash()+".meta.json")
	if err := os.WriteFile(metaPath, []byte(`{not-json`), 0o644); err != nil {
		t.Fatalf("WriteFile corrupt meta: %v", err)
	}
	if _, _, ok, err := store.Get(k); err != nil || ok {
		t.Fatalf("expected corrupt metadata to be treated as miss, got ok=%v err=%v", ok, err)
	}
}

func TestCachingProvider(t *testing.T) {
	dir := t.TempDir()
	store, err := cache.NewStore(cache.Config{
		MaxMemoryEntries: 16,
		DiskDir:          dir,
	})
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}

	stub := &stubProvider{
		prices: []fin.PricePoint{
			{Date: "2025-01-02", Open: 100, High: 102, Low: 99, Close: 101, AdjClose: 101, Volume: 1000},
		},
		fundamentals: &fin.Fundamentals{
			Ticker:    "SYNTH",
			Currency:  "USD",
			SharesOut: 1000,
			Inflation: fin.InflationNominal,
		},
	}

	cp, err := cache.NewProvider(stub, store, cache.ProviderConfig{
		ProviderName: "stub",
		Params:       map[string]string{"adj": "true"},
		TTL:          time.Hour,
	})
	if err != nil {
		t.Fatalf("NewProvider: %v", err)
	}

	ctx := context.Background()
	from := time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC)
	to := time.Date(2025, 1, 31, 0, 0, 0, 0, time.UTC)

	// Prices: miss then hit.
	p1, err := cp.Prices(ctx, "SYNTH", from, to)
	if err != nil || len(p1) != 1 {
		t.Fatalf("Prices miss: err=%v len=%d", err, len(p1))
	}
	p2, err := cp.Prices(ctx, "SYNTH", from, to)
	if err != nil || len(p2) != 1 {
		t.Fatalf("Prices hit: err=%v len=%d", err, len(p2))
	}
	if stub.pricesCalls.Load() != 1 {
		t.Fatalf("expected 1 underlying Prices call, got %d", stub.pricesCalls.Load())
	}

	// Benchmark: miss then hit.
	if _, err := cp.Benchmark(ctx, "BENCH", from, to); err != nil {
		t.Fatalf("Benchmark miss: %v", err)
	}
	if _, err := cp.Benchmark(ctx, "BENCH", from, to); err != nil {
		t.Fatalf("Benchmark hit: %v", err)
	}
	if stub.benchCalls.Load() != 1 {
		t.Fatalf("expected 1 underlying Benchmark call, got %d", stub.benchCalls.Load())
	}

	// Fundamentals: miss then hit.
	if _, err := cp.Fundamentals(ctx, "SYNTH"); err != nil {
		t.Fatalf("Fundamentals miss: %v", err)
	}
	if _, err := cp.Fundamentals(ctx, "SYNTH"); err != nil {
		t.Fatalf("Fundamentals hit: %v", err)
	}
	if stub.fundCalls.Load() != 1 {
		t.Fatalf("expected 1 underlying Fundamentals call, got %d", stub.fundCalls.Load())
	}

	// Errors from underlying provider must not be cached.
	stub.mu.Lock()
	stub.err = data.ErrNotFound
	stub.mu.Unlock()
	if _, err := cp.Prices(ctx, "MISSING", from, to); !errors.Is(err, data.ErrNotFound) {
		t.Fatalf("expected ErrNotFound, got %v", err)
	}
	if _, err := cp.Prices(ctx, "MISSING", from, to); !errors.Is(err, data.ErrNotFound) {
		t.Fatalf("expected ErrNotFound on second call (not cached), got %v", err)
	}
	if stub.pricesCalls.Load() != 3 {
		t.Fatalf("expected 3 total Prices calls, got %d", stub.pricesCalls.Load())
	}
}

func TestCacheConcurrentAccess(t *testing.T) {
	dir := t.TempDir()
	store, err := cache.NewStore(cache.Config{
		MaxMemoryEntries: 8,
		DiskDir:          dir,
	})
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}

	stub := &stubProvider{
		prices: []fin.PricePoint{
			{Date: "2025-01-02", Open: 100, High: 102, Low: 99, Close: 101, AdjClose: 101, Volume: 1000},
		},
	}
	cp, err := cache.NewProvider(stub, store, cache.ProviderConfig{ProviderName: "concurrent"})
	if err != nil {
		t.Fatalf("NewProvider: %v", err)
	}

	ctx := context.Background()
	from := time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC)
	to := time.Date(2025, 1, 31, 0, 0, 0, 0, time.UTC)

	var wg sync.WaitGroup
	for g := 0; g < 16; g++ {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			sym := "SYM" + string(rune('A'+(id%4)))
			for i := 0; i < 10; i++ {
				pts, err := cp.Prices(ctx, sym, from, to)
				if err != nil || len(pts) != 1 {
					t.Errorf("concurrent Prices failed: err=%v len=%d", err, len(pts))
					return
				}
			}
		}(g)
	}
	wg.Wait()
}
