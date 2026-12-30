// Copyright 2026 doguhanniltextra
// SPDX-License-Identifier: Apache-2.0

package validate_test

import (
	"fmt"

	"github.com/equilens/equilens/internal/data/validate"
	"github.com/equilens/equilens/internal/fin"
)

func ExampleValidatePrices() {
	points := []fin.PricePoint{
		{Date: "2025-01-02", Open: 100, High: 102, Low: 99, Close: 101, AdjClose: 101, Volume: 1000},
		// 2025-01-03 is missing (weekday gap).
		{Date: "2025-01-06", Open: 101, High: 103, Low: 100, Close: 102, AdjClose: 102, Volume: 1200},
	}

	cfg := validate.DefaultConfig()
	res := validate.ValidatePrices("SYNTH", points, cfg)
	fmt.Printf("has_errors=%v issues=%d code=%s\n", res.HasErrors(), len(res.Issues), res.Issues[0].Code)
	// Output:
	// has_errors=false issues=1 code=PRICE_GAP
}
