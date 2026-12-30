// Copyright 2026 doguhanniltextra
// SPDX-License-Identifier: Apache-2.0

package store

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

func TestMemoryAndFileStoreLifecycle(t *testing.T) {
	ctx := context.Background()
	cases := []struct {
		name string
		new  func(t *testing.T, opts Options) Store
	}{
		{
			name: "memory",
			new: func(_ *testing.T, opts Options) Store {
				return NewMemoryStore(opts)
			},
		},
		{
			name: "file",
			new: func(t *testing.T, opts Options) Store {
				st, err := NewFileStore(t.TempDir(), opts)
				if err != nil {
					t.Fatalf("NewFileStore: %v", err)
				}
				return st
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			st := tc.new(t, Options{MaxRuns: 2, MaxDatasets: 2, Retention: 250 * time.Millisecond})
			defer st.Close()

			if err := st.Health(ctx); err != nil {
				t.Fatalf("Health: %v", err)
			}

			now := time.Now().UTC()
			r1 := RunRecord{ID: "run_1", Status: StatusPending, CreatedAt: now, UpdatedAt: now, OrgID: "orgA", OwnerID: "alice"}
			r2 := RunRecord{ID: "run_2", Status: StatusSucceeded, CreatedAt: now, UpdatedAt: now, OrgID: "orgA", OwnerID: "bob"}
			if err := st.PutRun(ctx, r1); err != nil {
				t.Fatalf("PutRun r1: %v", err)
			}
			if err := st.PutRun(ctx, r2); err != nil {
				t.Fatalf("PutRun r2: %v", err)
			}
			if err := st.PutRun(ctx, RunRecord{ID: "run_3", Status: StatusPending, CreatedAt: now, UpdatedAt: now}); !errors.Is(err, ErrFull) {
				t.Fatalf("expected ErrFull, got %v", err)
			}

			// Recover in-flight marks pending run as failed while leaving succeeded intact.
			recovered, err := st.RecoverInFlight(ctx, now.Add(time.Second))
			if err != nil || recovered != 1 {
				t.Fatalf("RecoverInFlight got (%d, %v), want (1, nil)", recovered, err)
			}
			gotR1, err := st.GetRun(ctx, "run_1")
			if err != nil || gotR1.Status != StatusFailed || gotR1.Error == "" {
				t.Fatalf("unexpected recovered run: %+v err=%v", gotR1, err)
			}
			gotR2, err := st.GetRun(ctx, "run_2")
			if err != nil || gotR2.Status != StatusSucceeded {
				t.Fatalf("unexpected succeeded run: %+v err=%v", gotR2, err)
			}

			// Retention prunes expired terminal runs.
			time.Sleep(300 * time.Millisecond)
			if _, err := st.GetRun(ctx, "run_2"); !errors.Is(err, ErrNotFound) {
				t.Fatalf("expected expired run to be pruned, got %v", err)
			}

			// Dataset CRUD + tenant/owner scoping.
			dsA := DatasetRecord{ID: "d1", Name: "a.csv", Kind: "prices", OrgID: "orgA", OwnerID: "alice", CreatedAt: now}
			dsB := DatasetRecord{ID: "d2", Name: "b.csv", Kind: "prices", OrgID: "orgB", OwnerID: "alice", CreatedAt: now}
			if err := st.PutDataset(ctx, dsA); err != nil {
				t.Fatalf("PutDataset dsA: %v", err)
			}
			if err := st.PutDataset(ctx, dsB); err != nil {
				t.Fatalf("PutDataset dsB: %v", err)
			}
			listA, err := st.ListDatasets(ctx, "orgA", "alice")
			if err != nil || len(listA) != 1 || listA[0].ID != "d1" {
				t.Fatalf("ListDatasets orgA/alice got (%+v, %v)", listA, err)
			}
			if err := st.DeleteDataset(ctx, "d1"); err != nil {
				t.Fatalf("DeleteDataset d1: %v", err)
			}
			if _, err := st.GetDataset(ctx, "d1"); !errors.Is(err, ErrNotFound) {
				t.Fatalf("expected ErrNotFound after delete, got %v", err)
			}

			// Closed store returns ErrUnavailable.
			if err := st.Close(); err != nil {
				t.Fatalf("Close: %v", err)
			}
			if err := st.Health(ctx); !errors.Is(err, ErrUnavailable) {
				t.Fatalf("expected ErrUnavailable after close, got %v", err)
			}
		})
	}
}

func TestFileStoreRestartConcurrencyAndSchemaCheck(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()

	st1, err := NewFileStore(dir, Options{MaxRuns: 100, MaxDatasets: 100, Retention: time.Hour})
	if err != nil {
		t.Fatalf("NewFileStore st1: %v", err)
	}
	st2, err := NewFileStore(dir, Options{MaxRuns: 100, MaxDatasets: 100, Retention: time.Hour})
	if err != nil {
		t.Fatalf("NewFileStore st2: %v", err)
	}

	var wg sync.WaitGroup
	for i := 0; i < 10; i++ {
		wg.Add(2)
		go func(n int) {
			defer wg.Done()
			now := time.Now().UTC()
			_ = st1.PutRun(ctx, RunRecord{ID: "r1_" + string(rune('a'+n)), Status: StatusSucceeded, CreatedAt: now, UpdatedAt: now, OrgID: "o1", OwnerID: "u1"})
		}(i)
		go func(n int) {
			defer wg.Done()
			now := time.Now().UTC()
			_ = st2.PutRun(ctx, RunRecord{ID: "r2_" + string(rune('a'+n)), Status: StatusSucceeded, CreatedAt: now, UpdatedAt: now, OrgID: "o1", OwnerID: "u1"})
		}(i)
	}
	wg.Wait()

	// Cross-instance visibility.
	if _, err := st2.GetRun(ctx, "r1_a"); err != nil {
		t.Fatalf("st2 failed to read run written by st1: %v", err)
	}
	if _, err := st1.GetRun(ctx, "r2_a"); err != nil {
		t.Fatalf("st1 failed to read run written by st2: %v", err)
	}
	_ = st1.Close()
	_ = st2.Close()

	// Unsupported schema version is rejected.
	badDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(badDir, stateFileName), []byte(`{"schema_version":999,"runs":{},"datasets":{}}`), 0o600); err != nil {
		t.Fatalf("write bad schema: %v", err)
	}
	if _, err := NewFileStore(badDir, Options{}); !errors.Is(err, ErrInvalidSchema) {
		t.Fatalf("expected ErrInvalidSchema, got %v", err)
	}
}
