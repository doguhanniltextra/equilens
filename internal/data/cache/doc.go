// Copyright 2026 doguhanniltextra
// SPDX-License-Identifier: Apache-2.0

// Package cache implements a two-tier (bounded in-memory LRU + content-addressed
// disk) cache and a caching wrapper around internal/data.DataProvider.
//
// Cache keys are canonicalized from provider name, dataset kind, normalized
// ticker/symbol, UTC date range, and sorted request parameters. Disk writes
// use temp-file-and-rename for atomicity, and corrupt or hash-mismatched cache
// entries are recovered by treating them as cache misses rather than failing.
package cache
