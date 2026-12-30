// Copyright 2026 doguhanniltextra
// SPDX-License-Identifier: Apache-2.0

package store

import (
	"context"
	"sort"
	"sync"
	"time"
)

// MemoryStore is a thread-safe in-process Store implementation intended for
// local development, ephemeral single-instance pilots, and unit tests.
type MemoryStore struct {
	mu       sync.RWMutex
	opts     Options
	runs     map[string]RunRecord
	datasets map[string]DatasetRecord
	closed   bool
}

// NewMemoryStore constructs an empty in-memory Store.
func NewMemoryStore(opts Options) *MemoryStore {
	return &MemoryStore{
		opts:     normalizeOptions(opts),
		runs:     make(map[string]RunRecord),
		datasets: make(map[string]DatasetRecord),
	}
}

func (m *MemoryStore) Health(_ context.Context) error {
	m.mu.RLock()
	defer m.mu.RUnlock()
	if m.closed {
		return ErrUnavailable
	}
	return nil
}

func (m *MemoryStore) RecoverInFlight(_ context.Context, now time.Time) (int, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return 0, ErrUnavailable
	}
	recovered := 0
	for id, rec := range m.runs {
		if !isTerminal(rec.Status) {
			rec.Status = StatusFailed
			rec.Error = "interrupted by server restart"
			rec.UpdatedAt = now.UTC()
			m.runs[id] = rec
			recovered++
		}
	}
	return recovered, nil
}

func (m *MemoryStore) pruneLocked(now time.Time) {
	for id, rec := range m.runs {
		if now.Sub(rec.UpdatedAt) > m.opts.Retention && isTerminal(rec.Status) {
			delete(m.runs, id)
		}
	}
}

func (m *MemoryStore) PutRun(_ context.Context, rec RunRecord) error {
	cloned, err := cloneRun(rec)
	if err != nil {
		return err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return ErrUnavailable
	}
	m.pruneLocked(time.Now().UTC())
	if _, exists := m.runs[cloned.ID]; !exists && len(m.runs) >= m.opts.MaxRuns {
		return ErrFull
	}
	m.runs[cloned.ID] = cloned
	return nil
}

func (m *MemoryStore) GetRun(_ context.Context, id string) (RunRecord, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return RunRecord{}, ErrUnavailable
	}
	m.pruneLocked(time.Now().UTC())
	rec, ok := m.runs[id]
	if !ok {
		return RunRecord{}, ErrNotFound
	}
	return cloneRun(rec)
}

func (m *MemoryStore) ListRuns(_ context.Context, orgID, ownerID string) ([]RunRecord, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return nil, ErrUnavailable
	}
	m.pruneLocked(time.Now().UTC())
	out := make([]RunRecord, 0)
	for _, rec := range m.runs {
		if rec.OrgID != orgID {
			continue
		}
		if ownerID != "" && rec.OwnerID != ownerID {
			continue
		}
		cloned, err := cloneRun(rec)
		if err != nil {
			return nil, err
		}
		out = append(out, cloned)
	}
	sort.Slice(out, func(i, j int) bool {
		if !out[i].CreatedAt.Equal(out[j].CreatedAt) {
			return out[i].CreatedAt.After(out[j].CreatedAt)
		}
		return out[i].ID < out[j].ID
	})
	return out, nil
}

func (m *MemoryStore) UpdateRun(_ context.Context, rec RunRecord) error {
	cloned, err := cloneRun(rec)
	if err != nil {
		return err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return ErrUnavailable
	}
	if _, ok := m.runs[cloned.ID]; !ok {
		return ErrNotFound
	}
	m.runs[cloned.ID] = cloned
	return nil
}

func (m *MemoryStore) DeleteRun(_ context.Context, id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return ErrUnavailable
	}
	if _, ok := m.runs[id]; !ok {
		return ErrNotFound
	}
	delete(m.runs, id)
	return nil
}

func (m *MemoryStore) PutDataset(_ context.Context, rec DatasetRecord) error {
	cloned, err := cloneDataset(rec)
	if err != nil {
		return err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return ErrUnavailable
	}
	if _, exists := m.datasets[cloned.ID]; !exists && len(m.datasets) >= m.opts.MaxDatasets {
		return ErrFull
	}
	m.datasets[cloned.ID] = cloned
	return nil
}

func (m *MemoryStore) GetDataset(_ context.Context, id string) (DatasetRecord, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	if m.closed {
		return DatasetRecord{}, ErrUnavailable
	}
	rec, ok := m.datasets[id]
	if !ok {
		return DatasetRecord{}, ErrNotFound
	}
	return cloneDataset(rec)
}

func (m *MemoryStore) ListDatasets(_ context.Context, orgID, ownerID string) ([]DatasetRecord, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	if m.closed {
		return nil, ErrUnavailable
	}
	out := make([]DatasetRecord, 0)
	for _, rec := range m.datasets {
		if rec.OrgID != orgID || rec.OwnerID != ownerID {
			continue
		}
		cloned, err := cloneDataset(rec)
		if err != nil {
			return nil, err
		}
		out = append(out, cloned)
	}
	sort.Slice(out, func(i, j int) bool {
		if !out[i].CreatedAt.Equal(out[j].CreatedAt) {
			return out[i].CreatedAt.Before(out[j].CreatedAt)
		}
		return out[i].ID < out[j].ID
	})
	return out, nil
}

func (m *MemoryStore) DeleteDataset(_ context.Context, id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return ErrUnavailable
	}
	if _, ok := m.datasets[id]; !ok {
		return ErrNotFound
	}
	delete(m.datasets, id)
	return nil
}

func (m *MemoryStore) Close() error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.closed = true
	return nil
}
