// Copyright 2026 doguhanniltextra
// SPDX-License-Identifier: Apache-2.0

package cache

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"sort"
	"strings"
	"time"
)

// Key uniquely identifies a cached dataset request across provider, kind,
// symbol, date range, and arbitrary request parameters.
type Key struct {
	Provider string
	Kind     string
	Symbol   string
	From     time.Time
	To       time.Time
	Params   map[string]string
}

type canonicalParam struct {
	K string `json:"k"`
	V string `json:"v"`
}

type canonicalKeyPayload struct {
	Provider string           `json:"provider"`
	Kind     string           `json:"kind"`
	Symbol   string           `json:"symbol"`
	From     string           `json:"from,omitempty"`
	To       string           `json:"to,omitempty"`
	Params   []canonicalParam `json:"params,omitempty"`
}

// Canonical returns a deterministic, collision-free string representation of k.
// Symbol is trimmed and uppercased, timestamps are normalized to UTC RFC3339Nano,
// and Params are sorted lexicographically by key.
func (k Key) Canonical() string {
	payload := canonicalKeyPayload{
		Provider: strings.TrimSpace(k.Provider),
		Kind:     strings.TrimSpace(k.Kind),
		Symbol:   strings.ToUpper(strings.TrimSpace(k.Symbol)),
	}
	if !k.From.IsZero() {
		payload.From = k.From.UTC().Format(time.RFC3339Nano)
	}
	if !k.To.IsZero() {
		payload.To = k.To.UTC().Format(time.RFC3339Nano)
	}
	if len(k.Params) > 0 {
		keys := make([]string, 0, len(k.Params))
		for pk := range k.Params {
			keys = append(keys, pk)
		}
		sort.Strings(keys)
		payload.Params = make([]canonicalParam, 0, len(keys))
		for _, pk := range keys {
			payload.Params = append(payload.Params, canonicalParam{
				K: pk,
				V: k.Params[pk],
			})
		}
	}
	b, _ := json.Marshal(payload)
	return string(b)
}

// Hash returns the lowercase hex-encoded SHA-256 digest of k.Canonical().
func (k Key) Hash() string {
	sum := sha256.Sum256([]byte(k.Canonical()))
	return hex.EncodeToString(sum[:])
}

// Metadata describes a cached payload's provenance, expiry, and integrity hash.
type Metadata struct {
	Key           string    `json:"key"`
	KeyHash       string    `json:"key_hash"`
	FetchedAt     time.Time `json:"fetched_at"`
	ExpiresAt     time.Time `json:"expires_at,omitempty"`
	ContentSHA256 string    `json:"content_sha256"`
	Size          int64     `json:"size"`
}

// IsExpired reports whether the entry has expired at now. Entries with a zero
// ExpiresAt do not expire.
func (m Metadata) IsExpired(now time.Time) bool {
	return !m.ExpiresAt.IsZero() && now.After(m.ExpiresAt)
}
