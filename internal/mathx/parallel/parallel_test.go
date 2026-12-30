// Copyright 2026 doguhanniltextra
// SPDX-License-Identifier: Apache-2.0

package parallel

import (
	"context"
	"errors"
	"reflect"
	"sync/atomic"
	"testing"
	"time"

	"github.com/equilens/equilens/internal/mathx/rng"
)

func TestMapPreservesInputOrder(t *testing.T) {
	items := []int{0, 1, 2, 3, 4}
	got, errs, err := Map(context.Background(), items, 3, false, func(_ context.Context, _ int, v int) (int, error) {
		time.Sleep(time.Duration(4-v) * time.Millisecond)
		return v * v, nil
	})
	if err != nil || len(errs) != 0 {
		t.Fatalf("Map errors=(%v,%v)", errs, err)
	}
	if !reflect.DeepEqual(got, []int{0, 1, 4, 9, 16}) {
		t.Fatalf("results=%v", got)
	}
}

func TestMapCollectsIndexedErrorsAndFailFast(t *testing.T) {
	items := []int{0, 1, 2, 3}
	sentinel := errors.New("bad item")
	got, errs, err := Map(context.Background(), items, 2, false, func(_ context.Context, i, v int) (int, error) {
		if i == 1 || i == 3 {
			return 0, sentinel
		}
		return v, nil
	})
	if err != nil || len(errs) != 2 || errs[0].Index != 1 || errs[1].Index != 3 || got[2] != 2 {
		t.Fatalf("results=%v errs=%v err=%v", got, errs, err)
	}
	_, errs, err = Map(context.Background(), items, 1, true, func(_ context.Context, i, v int) (int, error) {
		if i == 1 {
			return 0, sentinel
		}
		return v, nil
	})
	var batch BatchError
	if !errors.As(err, &batch) || len(errs) != 1 || errs[0].Index != 1 {
		t.Fatalf("fail-fast errs=%v err=%v", errs, err)
	}
}

func TestMapCancellationAndWorkerBounds(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, _, err := Map(ctx, []int{1}, 1, false, func(context.Context, int, int) (int, error) { return 1, nil }); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancel err=%v", err)
	}
	if _, _, err := Map(context.Background(), []int{1}, MaxWorkers+1, false, func(context.Context, int, int) (int, error) { return 1, nil }); err == nil {
		t.Fatal("expected worker bound error")
	}
}

func TestMapChunksDeterministicAcrossWorkerCounts(t *testing.T) {
	run := func(workers int) []uint64 {
		values, errs, err := MapChunks(context.Background(), 1000, 37, workers, 991, false, func(ctx context.Context, c Chunk, src *rng.Stream) (uint64, error) {
			var sum uint64
			for i := c.Start; i < c.End; i++ {
				select {
				case <-ctx.Done():
					return 0, ctx.Err()
				default:
				}
				sum += src.Uint64()
			}
			return sum, nil
		})
		if err != nil || len(errs) != 0 {
			t.Fatalf("MapChunks err=%v item errors=%v", err, errs)
		}
		return values
	}
	if !reflect.DeepEqual(run(1), run(7)) {
		t.Fatal("chunk results depend on worker count")
	}
}

func TestMapDoesNotScheduleEverythingAfterFailFast(t *testing.T) {
	var started atomic.Int64
	items := make([]int, 100)
	for i := range items {
		items[i] = i
	}
	_, _, _ = Map(context.Background(), items, 2, true, func(ctx context.Context, i, v int) (int, error) {
		started.Add(1)
		if i == 0 {
			return 0, errors.New("stop")
		}
		<-ctx.Done()
		return 0, ctx.Err()
	})
	if started.Load() > 2 {
		t.Fatalf("fail-fast started too many callbacks: %d", started.Load())
	}
}
