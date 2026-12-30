// Copyright 2026 doguhanniltextra
// SPDX-License-Identifier: Apache-2.0

package fin_test

import (
	"fmt"
	"github.com/equilens/equilens/internal/fin"
)

func ExampleNewPriceSeries() {
	day := fin.Date("2025-01-02")
	series, err := fin.NewPriceSeries([]fin.PricePoint{{Date: day, Open: 10, High: 12, Low: 9, Close: 11, AdjClose: 10.5, Volume: 100}})
	if err != nil {
		fmt.Println(err)
		return
	}
	fmt.Printf("%s close %.2f\n", series[0].Date, series[0].Close)
	// Output: 2025-01-02 close 11.00
}
