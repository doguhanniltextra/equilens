// Copyright 2026 doguhanniltextra
// SPDX-License-Identifier: Apache-2.0

package stats_test

import (
	"fmt"

	"github.com/equilens/equilens/internal/mathx/stats"
)

func ExampleSum() {
	s, err := stats.Sum([]float64{1e16, 1, 1, -1e16})
	if err != nil {
		fmt.Println(err)
		return
	}
	fmt.Printf("%.1f\n", s)
	// Output: 2.0
}

func ExampleWelford() {
	var w stats.Welford
	_ = w.AddSlice([]float64{2, 4, 4, 4, 5, 5, 7, 9})
	mean, _ := w.Mean()
	sd, _ := w.PopulationStdDev()
	fmt.Printf("mean=%.1f sd=%.1f\n", mean, sd)
	// Output: mean=5.0 sd=2.0
}

func ExampleQuantile() {
	xs := []float64{40, 10, 30, 20}
	med, _ := stats.Median(xs)
	iqr, _ := stats.IQR(xs)
	fmt.Printf("median=%.1f iqr=%.1f\n", med, iqr)
	// Output: median=25.0 iqr=15.0
}

func ExampleAlmostEqual() {
	fmt.Println(stats.AlmostEqual(1.0000001, 1.0, 1e-6, 0))
	// Output: true
}
