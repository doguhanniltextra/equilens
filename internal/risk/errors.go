// Copyright 2026 doguhanniltextra
// SPDX-License-Identifier: Apache-2.0

package risk

import "errors"

var (
	// ErrInvalidInput is returned when a parameter violates its domain contract.
	ErrInvalidInput = errors.New("risk: invalid input")

	// ErrInsufficientData is returned when a series lacks enough observations for an estimator.
	ErrInsufficientData = errors.New("risk: insufficient data")

	// ErrZeroVariance is returned when variance is zero and the statistic is undefined.
	ErrZeroVariance = errors.New("risk: zero variance")

	// ErrInvalidPrice is returned when a price is non-positive or non-finite where positive prices are required.
	ErrInvalidPrice = errors.New("risk: invalid price")

	// ErrInvalidOHLC is returned when OHLC prices violate structural ordering or positivity.
	ErrInvalidOHLC = errors.New("risk: invalid OHLC bar")

	// ErrNonFinite is returned when an intermediate or final result is NaN or infinite.
	ErrNonFinite = errors.New("risk: non-finite result")

	// ErrNoCommonDates is returned when aligned series share no overlapping dates.
	ErrNoCommonDates = errors.New("risk: no common dates")
)
