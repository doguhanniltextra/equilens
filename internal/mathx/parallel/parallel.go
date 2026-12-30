// Copyright 2026 doguhanniltextra
// SPDX-License-Identifier: Apache-2.0

// Package parallel provides bounded context-aware batch execution. It keeps
// result and error slots indexed by input position and never returns results
// in worker completion order.
package parallel

import (
	"context"
	"fmt"
	"runtime"
	"sort"
	"sync"

	"github.com/equilens/equilens/internal/mathx/rng"
)

const (
	// MaxWorkers prevents accidental unbounded goroutine creation.
	MaxWorkers = 256
	// MaxChunks bounds chunk descriptor allocations.
	MaxChunks = 1_000_000
)

// ItemError identifies a failed item by its stable input index.
type ItemError struct {
	Index int
	Err   error
}

func (e ItemError) Error() string { return fmt.Sprintf("item %d: %v", e.Index, e.Err) }
func (e ItemError) Unwrap() error { return e.Err }

// BatchError is a stable, index-sorted collection of item failures.
type BatchError struct{ Items []ItemError }

func (e BatchError) Error() string {
	if len(e.Items) == 0 {
		return "batch failed"
	}
	return fmt.Sprintf("batch failed: %s", e.Items[0].Error())
}
func (e BatchError) Unwrap() []error {
	out := make([]error, len(e.Items))
	for i, item := range e.Items {
		out[i] = item.Err
	}
	return out
}

// Map processes items with at most workers concurrent callbacks. A zero worker
// count selects GOMAXPROCS; negative or excessive counts fail. When failFast is
// false, callback errors are returned in itemErrors while the overall error is
// nil, allowing callers to retain successful indexed results. When failFast is
// true, the first error stops scheduling, cancels active callbacks, joins every
// worker, and returns all errors from already-started items in stable order.
func Map[I any, O any](ctx context.Context, items []I, workers int, failFast bool, fn func(context.Context, int, I) (O, error)) ([]O, []ItemError, error) {
	if ctx == nil {
		return nil, nil, fmt.Errorf("context must not be nil")
	}
	if fn == nil {
		return nil, nil, fmt.Errorf("callback must not be nil")
	}
	if workers < 0 || workers > MaxWorkers {
		return nil, nil, fmt.Errorf("workers must be in [0,%d]", MaxWorkers)
	}
	if ctx.Err() != nil {
		return nil, nil, ctx.Err()
	}
	if workers == 0 {
		workers = runtime.GOMAXPROCS(0)
		if workers < 1 {
			workers = 1
		}
		if workers > MaxWorkers {
			workers = MaxWorkers
		}
	}
	results := make([]O, len(items))
	errs := make([]error, len(items))
	if len(items) == 0 {
		return results, []ItemError{}, nil
	}
	if workers > len(items) {
		workers = len(items)
	}
	workCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	jobs := make(chan int, workers)
	var wg sync.WaitGroup
	wg.Add(workers)
	for w := 0; w < workers; w++ {
		go func() {
			defer wg.Done()
			for index := range jobs {
				if workCtx.Err() != nil {
					continue
				}
				value, err := fn(workCtx, index, items[index])
				if err != nil {
					errs[index] = err
					if failFast {
						cancel()
					}
					continue
				}
				results[index] = value
			}
		}()
	}
	producerDone := make(chan struct{})
	go func() {
		defer close(producerDone)
		defer close(jobs)
		for index := range items {
			select {
			case <-workCtx.Done():
				return
			case jobs <- index:
			}
		}
	}()
	wg.Wait()
	<-producerDone
	itemErrors := make([]ItemError, 0)
	for i, err := range errs {
		if err != nil {
			itemErrors = append(itemErrors, ItemError{Index: i, Err: err})
		}
	}
	if ctx.Err() != nil {
		return results, itemErrors, ctx.Err()
	}
	if failFast && len(itemErrors) > 0 {
		return results, itemErrors, BatchError{Items: itemErrors}
	}
	return results, itemErrors, nil
}

// Chunk describes a deterministic half-open range [Start, End). Seed is
// derived from the master seed and stable chunk index, independent of worker
// assignment and completion order.
type Chunk struct {
	Index int
	Start int
	End   int
	Seed  [2]uint64
}

// MapChunks partitions totalItems into fixed-size ranges and runs one callback
// per chunk with a chunk-local RNG stream. Changing worker count never changes
// chunk boundaries or per-chunk random streams.
func MapChunks[O any](ctx context.Context, totalItems, chunkSize, workers int, masterSeed uint64, failFast bool, fn func(context.Context, Chunk, *rng.Stream) (O, error)) ([]O, []ItemError, error) {
	if totalItems < 0 {
		return nil, nil, fmt.Errorf("totalItems must be non-negative")
	}
	if chunkSize <= 0 {
		return nil, nil, fmt.Errorf("chunkSize must be > 0")
	}
	if fn == nil {
		return nil, nil, fmt.Errorf("callback must not be nil")
	}
	count := 0
	if totalItems > 0 {
		count = 1 + (totalItems-1)/chunkSize
	}
	if count > MaxChunks {
		return nil, nil, fmt.Errorf("chunk count exceeds %d", MaxChunks)
	}
	chunks := make([]Chunk, count)
	for i := 0; i < count; i++ {
		start := i * chunkSize
		end := start + chunkSize
		if end > totalItems {
			end = totalItems
		}
		a, b := rng.DeriveChunkSeed(masterSeed, uint64(i))
		chunks[i] = Chunk{Index: i, Start: start, End: end, Seed: [2]uint64{a, b}}
	}
	return Map(ctx, chunks, workers, failFast, func(ctx context.Context, index int, chunk Chunk) (O, error) {
		return fn(ctx, chunk, rng.NewChunkStream(masterSeed, uint64(index)))
	})
}

// SortItemErrors returns a sorted copy for callers merging failures from more
// than one batch. The input slice is not modified.
func SortItemErrors(items []ItemError) []ItemError {
	out := append([]ItemError(nil), items...)
	sort.Slice(out, func(i, j int) bool { return out[i].Index < out[j].Index })
	return out
}
