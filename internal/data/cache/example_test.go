// Copyright 2026 doguhanniltextra
// SPDX-License-Identifier: Apache-2.0

package cache_test

import (
	"fmt"
	"time"

	"github.com/equilens/equilens/internal/data/cache"
)

func ExampleStore() {
	store, err := cache.NewStore(cache.Config{
		MaxMemoryEntries: 16,
		DefaultTTL:       time.Hour,
	})
	if err != nil {
		panic(err)
	}

	key := cache.Key{
		Provider: "csv",
		Kind:     "prices",
		Symbol:   "SYNTH",
		From:     time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC),
		To:       time.Date(2025, 1, 31, 0, 0, 0, 0, time.UTC),
	}

	_, err = store.Put(key, []byte(`[{"date":"2025-01-02","close":100}]`), 0)
	if err != nil {
		panic(err)
	}

	payload, meta, ok, err := store.Get(key)
	fmt.Printf("hit=%v err=%v len=%d hash_len=%d\n", ok, err, len(payload), len(meta.ContentSHA256))
	// Output:
	// hit=true err=<nil> len=35 hash_len=64
}
