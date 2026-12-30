// Copyright 2026 doguhanniltextra
// SPDX-License-Identifier: Apache-2.0

package csvprovider_test

import (
	"context"
	"fmt"
	"strings"

	"github.com/equilens/equilens/internal/data/csvprovider"
)

func ExampleParsePricesCSV() {
	raw := "date,open,high,low,close,adj_close,volume\n2026-01-02,10,12,9,11,11,100\n"
	series, err := csvprovider.ParsePricesCSV(context.Background(), strings.NewReader(raw))
	if err != nil {
		fmt.Println(err)
		return
	}
	fmt.Printf("%s close=%.1f\n", series[0].Date, series[0].Close)
	// Output: 2026-01-02 close=11.0
}
