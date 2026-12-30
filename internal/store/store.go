// Copyright 2026 doguhanniltextra
// SPDX-License-Identifier: Apache-2.0

// Package store defines persistence interfaces and adapters for API runs and
// imported datasets.
package store

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/equilens/equilens/internal/fin"
	"github.com/equilens/equilens/internal/report"
	"github.com/equilens/equilens/internal/valuation"
)

// SchemaVersion is the persisted state schema version.
const SchemaVersion = 1

// Run lifecycle statuses.
const (
	StatusPending   = "pending"
	StatusRunning   = "running"
	StatusSucceeded = "succeeded"
	StatusFailed    = "failed"
	StatusCancelled = "cancelled"
)

// Sentinel errors returned by Store implementations.
var (
	ErrNotFound      = errors.New("store: record not found")
	ErrFull          = errors.New("store: capacity limit reached")
	ErrUnavailable   = errors.New("store: backend unavailable")
	ErrInvalidSchema = errors.New("store: unsupported or corrupt schema")
)

// Options configures capacity limits and retention for a Store.
type Options struct {
	MaxRuns     int
	MaxDatasets int
	Retention   time.Duration
}

func normalizeOptions(opts Options) Options {
	if opts.MaxRuns <= 0 {
		opts.MaxRuns = 1000
	}
	if opts.MaxDatasets <= 0 {
		opts.MaxDatasets = 1000
	}
	if opts.Retention <= 0 {
		opts.Retention = 24 * time.Hour
	}
	return opts
}

// RunRecord persists an async valuation run, its lifecycle metadata, and its
// owner/tenant scope.
type RunRecord struct {
	ID        string               `json:"run_id"`
	Status    string               `json:"status"`
	CreatedAt time.Time            `json:"created_at"`
	UpdatedAt time.Time            `json:"updated_at"`
	Result    *valuation.DCFResult `json:"result,omitempty"`
	Report    *report.Report       `json:"report,omitempty"`
	Error     string               `json:"error,omitempty"`
	OrgID     string               `json:"org_id"`
	OwnerID   string               `json:"owner_id"`
}

// DatasetRecord persists an imported prices or fundamentals dataset scoped to
// its owning tenant and principal.
type DatasetRecord struct {
	ID           string            `json:"id"`
	Name         string            `json:"name"`
	Kind         string            `json:"kind"`
	Ticker       string            `json:"ticker,omitempty"`
	Rows         int               `json:"rows"`
	OrgID        string            `json:"org_id"`
	OwnerID      string            `json:"owner_id"`
	CreatedAt    time.Time         `json:"created_at"`
	Prices       fin.PriceSeries   `json:"prices,omitempty"`
	Fundamentals *fin.Fundamentals `json:"fundamentals,omitempty"`
}

// Store persists API runs and imported datasets across requests, restarts, and
// cooperating server instances.
type Store interface {
	Health(ctx context.Context) error
	RecoverInFlight(ctx context.Context, now time.Time) (int, error)
	PutRun(ctx context.Context, rec RunRecord) error
	GetRun(ctx context.Context, id string) (RunRecord, error)
	ListRuns(ctx context.Context, orgID, ownerID string) ([]RunRecord, error)
	UpdateRun(ctx context.Context, rec RunRecord) error
	DeleteRun(ctx context.Context, id string) error
	PutDataset(ctx context.Context, rec DatasetRecord) error
	GetDataset(ctx context.Context, id string) (DatasetRecord, error)
	ListDatasets(ctx context.Context, orgID, ownerID string) ([]DatasetRecord, error)
	DeleteDataset(ctx context.Context, id string) error
	Close() error
}

func isTerminal(status string) bool {
	return status != StatusPending && status != StatusRunning
}

func cloneRun(rec RunRecord) (RunRecord, error) {
	b, err := json.Marshal(rec)
	if err != nil {
		return RunRecord{}, err
	}
	var out RunRecord
	if err := json.Unmarshal(b, &out); err != nil {
		return RunRecord{}, err
	}
	return out, nil
}

func cloneDataset(rec DatasetRecord) (DatasetRecord, error) {
	b, err := json.Marshal(rec)
	if err != nil {
		return DatasetRecord{}, err
	}
	var out DatasetRecord
	if err := json.Unmarshal(b, &out); err != nil {
		return DatasetRecord{}, err
	}
	return out, nil
}
