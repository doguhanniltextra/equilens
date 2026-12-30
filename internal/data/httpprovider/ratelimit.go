// Copyright 2026 doguhanniltextra
// SPDX-License-Identifier: Apache-2.0

package httpprovider

import (
	"context"
	"strings"
	"sync"
	"time"
)

// HostRateLimiter enforces a concurrency-safe per-host token-bucket rate limit.
// A zero or non-positive rate disables rate limiting.
type HostRateLimiter struct {
	rate  float64
	burst float64

	mu      sync.Mutex
	buckets map[string]*hostBucket
}

type hostBucket struct {
	tokens     float64
	lastRefill time.Time
}

// NewHostRateLimiter constructs a per-host token-bucket limiter allowing rate
// requests per second with the given burst capacity. If burst < 1, it defaults
// to 1. If rate <= 0, Wait is a no-op (subject to ctx.Err()).
func NewHostRateLimiter(rate float64, burst int) *HostRateLimiter {
	if burst < 1 {
		burst = 1
	}
	return &HostRateLimiter{
		rate:    rate,
		burst:   float64(burst),
		buckets: make(map[string]*hostBucket),
	}
}

// Wait blocks until a token is available for host or ctx is canceled.
func (l *HostRateLimiter) Wait(ctx context.Context, host string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if l == nil || l.rate <= 0 {
		return nil
	}

	key := strings.ToLower(strings.TrimSpace(host))
	waitDur := l.reserve(key, time.Now())
	if waitDur <= 0 {
		return nil
	}

	timer := time.NewTimer(waitDur)
	defer timer.Stop()

	select {
	case <-ctx.Done():
		l.refund(key)
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

func (l *HostRateLimiter) reserve(host string, now time.Time) time.Duration {
	l.mu.Lock()
	defer l.mu.Unlock()

	b, ok := l.buckets[host]
	if !ok {
		b = &hostBucket{
			tokens:     l.burst,
			lastRefill: now,
		}
		l.buckets[host] = b
	} else {
		elapsed := now.Sub(b.lastRefill).Seconds()
		if elapsed > 0 {
			b.tokens += elapsed * l.rate
			if b.tokens > l.burst {
				b.tokens = l.burst
			}
			b.lastRefill = now
		}
	}

	if b.tokens >= 1 {
		b.tokens -= 1
		return 0
	}

	// Reserve a token in advance so concurrent callers stagger cleanly.
	needed := 1 - b.tokens
	b.tokens -= 1
	return time.Duration(needed / l.rate * float64(time.Second))
}

func (l *HostRateLimiter) refund(host string) {
	l.mu.Lock()
	defer l.mu.Unlock()

	b, ok := l.buckets[host]
	if !ok {
		return
	}
	b.tokens += 1
	if b.tokens > l.burst {
		b.tokens = l.burst
	}
}
