// Copyright 2026 doguhanniltextra
// SPDX-License-Identifier: Apache-2.0

package data

import (
	"context"
	"errors"
	"time"

	"github.com/equilens/equilens/internal/fin"
)

var (
	// ErrNotFound is returned when no dataset exists for the requested ticker or symbol.
	ErrNotFound = errors.New("data not found")

	// ErrInvalidData is returned when a record fails structural or domain validation.
	ErrInvalidData = errors.New("invalid data")

	// ErrDuplicateRecord is returned when duplicate dates or periods are encountered.
	ErrDuplicateRecord = errors.New("duplicate record")

	// ErrInvalidDateRange is returned when a query specifies from > to.
	ErrInvalidDateRange = errors.New("invalid date range")
)

// DataProvider supplies price histories, benchmark series, and company
// fundamentals in a format- and transport-independent manner.
type DataProvider interface {
	Prices(ctx context.Context, ticker string, from, to time.Time) ([]fin.PricePoint, error)
	Fundamentals(ctx context.Context, ticker string) (*fin.Fundamentals, error)
	Benchmark(ctx context.Context, symbol string, from, to time.Time) ([]fin.PricePoint, error)
}
