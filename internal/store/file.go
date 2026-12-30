// Copyright 2026 doguhanniltextra
// SPDX-License-Identifier: Apache-2.0

package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

const (
	stateFileName = "state.json"
	lockFileName  = ".store.lock"
	lockTimeout   = 5 * time.Second
	lockRetryWait = 5 * time.Millisecond
)

type fileState struct {
	SchemaVersion int                      `json:"schema_version"`
	Runs          map[string]RunRecord     `json:"runs"`
	Datasets      map[string]DatasetRecord `json:"datasets"`
}

// FileStore is a durable, atomic JSON-file Store synchronized with a
// cross-process lockfile. Multiple Server instances pointed at the same
// directory share runs and datasets safely and survive process restarts.
type FileStore struct {
	mu       sync.Mutex
	dir      string
	filePath string
	lockPath string
	opts     Options
	closed   bool
}

// NewFileStore opens or initializes a versioned FileStore in dir.
func NewFileStore(dir string, opts Options) (*FileStore, error) {
	cleanDir := strings.TrimSpace(dir)
	if cleanDir == "" {
		return nil, fmt.Errorf("%w: storage directory is required", ErrUnavailable)
	}
	if err := os.MkdirAll(cleanDir, 0o700); err != nil {
		return nil, fmt.Errorf("%w: create storage dir: %v", ErrUnavailable, err)
	}
	fs := &FileStore{
		dir:      cleanDir,
		filePath: filepath.Join(cleanDir, stateFileName),
		lockPath: filepath.Join(cleanDir, lockFileName),
		opts:     normalizeOptions(opts),
	}
	err := fs.withLock(context.Background(), true, func(st *fileState) (bool, error) {
		return st.Runs == nil || st.Datasets == nil, nil
	})
	if err != nil {
		return nil, err
	}
	return fs, nil
}

func (f *FileStore) Health(ctx context.Context) error {
	f.mu.Lock()
	closed := f.closed
	f.mu.Unlock()
	if closed {
		return ErrUnavailable
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	info, err := os.Stat(f.dir)
	if err != nil || !info.IsDir() {
		return fmt.Errorf("%w: storage dir unavailable", ErrUnavailable)
	}
	return f.withLock(ctx, false, func(_ *fileState) (bool, error) {
		return false, nil
	})
}

func (f *FileStore) RecoverInFlight(ctx context.Context, now time.Time) (int, error) {
	recovered := 0
	err := f.withLock(ctx, false, func(st *fileState) (bool, error) {
		changed := false
		for id, rec := range st.Runs {
			if !isTerminal(rec.Status) {
				rec.Status = StatusFailed
				rec.Error = "interrupted by server restart"
				rec.UpdatedAt = now.UTC()
				st.Runs[id] = rec
				recovered++
				changed = true
			}
		}
		return changed, nil
	})
	return recovered, err
}

func (f *FileStore) pruneLocked(st *fileState, now time.Time) bool {
	changed := false
	for id, rec := range st.Runs {
		if now.Sub(rec.UpdatedAt) > f.opts.Retention && isTerminal(rec.Status) {
			delete(st.Runs, id)
			changed = true
		}
	}
	return changed
}

func (f *FileStore) PutRun(ctx context.Context, rec RunRecord) error {
	cloned, err := cloneRun(rec)
	if err != nil {
		return err
	}
	return f.withLock(ctx, false, func(st *fileState) (bool, error) {
		changed := f.pruneLocked(st, time.Now().UTC())
		if _, exists := st.Runs[cloned.ID]; !exists && len(st.Runs) >= f.opts.MaxRuns {
			return changed, ErrFull
		}
		st.Runs[cloned.ID] = cloned
		return true, nil
	})
}

func (f *FileStore) GetRun(ctx context.Context, id string) (RunRecord, error) {
	var out RunRecord
	err := f.withLock(ctx, false, func(st *fileState) (bool, error) {
		changed := f.pruneLocked(st, time.Now().UTC())
		rec, ok := st.Runs[id]
		if !ok {
			return changed, ErrNotFound
		}
		cloned, err := cloneRun(rec)
		if err != nil {
			return changed, err
		}
		out = cloned
		return changed, nil
	})
	return out, err
}

func (f *FileStore) ListRuns(ctx context.Context, orgID, ownerID string) ([]RunRecord, error) {
	var out []RunRecord
	err := f.withLock(ctx, false, func(st *fileState) (bool, error) {
		changed := f.pruneLocked(st, time.Now().UTC())
		items := make([]RunRecord, 0)
		for _, rec := range st.Runs {
			if rec.OrgID != orgID {
				continue
			}
			if ownerID != "" && rec.OwnerID != ownerID {
				continue
			}
			cloned, err := cloneRun(rec)
			if err != nil {
				return changed, err
			}
			items = append(items, cloned)
		}
		sort.Slice(items, func(i, j int) bool {
			if !items[i].CreatedAt.Equal(items[j].CreatedAt) {
				return items[i].CreatedAt.After(items[j].CreatedAt)
			}
			return items[i].ID < items[j].ID
		})
		out = items
		return changed, nil
	})
	return out, err
}

func (f *FileStore) UpdateRun(ctx context.Context, rec RunRecord) error {
	cloned, err := cloneRun(rec)
	if err != nil {
		return err
	}
	return f.withLock(ctx, false, func(st *fileState) (bool, error) {
		if _, ok := st.Runs[cloned.ID]; !ok {
			return false, ErrNotFound
		}
		st.Runs[cloned.ID] = cloned
		return true, nil
	})
}

func (f *FileStore) DeleteRun(ctx context.Context, id string) error {
	return f.withLock(ctx, false, func(st *fileState) (bool, error) {
		if _, ok := st.Runs[id]; !ok {
			return false, ErrNotFound
		}
		delete(st.Runs, id)
		return true, nil
	})
}

func (f *FileStore) PutDataset(ctx context.Context, rec DatasetRecord) error {
	cloned, err := cloneDataset(rec)
	if err != nil {
		return err
	}
	return f.withLock(ctx, false, func(st *fileState) (bool, error) {
		if _, exists := st.Datasets[cloned.ID]; !exists && len(st.Datasets) >= f.opts.MaxDatasets {
			return false, ErrFull
		}
		st.Datasets[cloned.ID] = cloned
		return true, nil
	})
}

func (f *FileStore) GetDataset(ctx context.Context, id string) (DatasetRecord, error) {
	var out DatasetRecord
	err := f.withLock(ctx, false, func(st *fileState) (bool, error) {
		rec, ok := st.Datasets[id]
		if !ok {
			return false, ErrNotFound
		}
		cloned, err := cloneDataset(rec)
		if err != nil {
			return false, err
		}
		out = cloned
		return false, nil
	})
	return out, err
}

func (f *FileStore) ListDatasets(ctx context.Context, orgID, ownerID string) ([]DatasetRecord, error) {
	var out []DatasetRecord
	err := f.withLock(ctx, false, func(st *fileState) (bool, error) {
		items := make([]DatasetRecord, 0)
		for _, rec := range st.Datasets {
			if rec.OrgID != orgID || rec.OwnerID != ownerID {
				continue
			}
			cloned, err := cloneDataset(rec)
			if err != nil {
				return false, err
			}
			items = append(items, cloned)
		}
		sort.Slice(items, func(i, j int) bool {
			if !items[i].CreatedAt.Equal(items[j].CreatedAt) {
				return items[i].CreatedAt.Before(items[j].CreatedAt)
			}
			return items[i].ID < items[j].ID
		})
		out = items
		return false, nil
	})
	return out, err
}

func (f *FileStore) DeleteDataset(ctx context.Context, id string) error {
	return f.withLock(ctx, false, func(st *fileState) (bool, error) {
		if _, ok := st.Datasets[id]; !ok {
			return false, ErrNotFound
		}
		delete(st.Datasets, id)
		return true, nil
	})
}

func (f *FileStore) Close() error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.closed = true
	return nil
}

func (f *FileStore) withLock(ctx context.Context, initIfMissing bool, fn func(*fileState) (bool, error)) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.closed {
		return ErrUnavailable
	}
	release, err := f.acquireFileLock(ctx)
	if err != nil {
		return err
	}
	defer release()

	st, exists, err := f.readState(initIfMissing)
	if err != nil {
		return err
	}
	changed, fnErr := fn(st)
	if changed || (initIfMissing && !exists) {
		if writeErr := f.writeState(st); writeErr != nil {
			if fnErr != nil {
				return fnErr
			}
			return writeErr
		}
	}
	return fnErr
}

func (f *FileStore) acquireFileLock(ctx context.Context) (func(), error) {
	deadline := time.Now().Add(lockTimeout)
	for {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		lf, err := os.OpenFile(f.lockPath, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
		if err == nil {
			_ = lf.Close()
			return func() { _ = os.Remove(f.lockPath) }, nil
		}
		if !errors.Is(err, os.ErrExist) {
			return nil, fmt.Errorf("%w: lock storage: %v", ErrUnavailable, err)
		}
		if time.Now().After(deadline) {
			return nil, fmt.Errorf("%w: storage lock timeout", ErrUnavailable)
		}
		time.Sleep(lockRetryWait)
	}
}

func (f *FileStore) readState(initIfMissing bool) (*fileState, bool, error) {
	raw, err := os.ReadFile(f.filePath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			if initIfMissing {
				return &fileState{
					SchemaVersion: SchemaVersion,
					Runs:          make(map[string]RunRecord),
					Datasets:      make(map[string]DatasetRecord),
				}, false, nil
			}
			return nil, false, fmt.Errorf("%w: state file missing", ErrUnavailable)
		}
		return nil, false, fmt.Errorf("%w: read state: %v", ErrUnavailable, err)
	}
	var st fileState
	if err := json.Unmarshal(raw, &st); err != nil {
		return nil, true, fmt.Errorf("%w: decode state: %v", ErrInvalidSchema, err)
	}
	if st.SchemaVersion != SchemaVersion {
		return nil, true, fmt.Errorf("%w: got version %d, expected %d", ErrInvalidSchema, st.SchemaVersion, SchemaVersion)
	}
	if st.Runs == nil {
		st.Runs = make(map[string]RunRecord)
	}
	if st.Datasets == nil {
		st.Datasets = make(map[string]DatasetRecord)
	}
	return &st, true, nil
}

func (f *FileStore) writeState(st *fileState) error {
	st.SchemaVersion = SchemaVersion
	raw, err := json.Marshal(st)
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(f.dir, ".state-*.tmp")
	if err != nil {
		return fmt.Errorf("%w: create temp file: %v", ErrUnavailable, err)
	}
	tmpName := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpName)
		}
	}()
	if _, err := tmp.Write(raw); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("%w: write temp file: %v", ErrUnavailable, err)
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("%w: sync temp file: %v", ErrUnavailable, err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("%w: close temp file: %v", ErrUnavailable, err)
	}
	if err := os.Chmod(tmpName, 0o600); err != nil {
		return fmt.Errorf("%w: chmod temp file: %v", ErrUnavailable, err)
	}
	if err := os.Rename(tmpName, f.filePath); err != nil {
		return fmt.Errorf("%w: replace state file: %v", ErrUnavailable, err)
	}
	cleanup = false
	return nil
}
