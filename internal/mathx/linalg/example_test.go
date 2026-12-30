// Copyright 2026 doguhanniltextra
// SPDX-License-Identifier: Apache-2.0

package linalg_test

import (
	"fmt"

	"github.com/equilens/equilens/internal/mathx/linalg"
)

func ExampleCholesky() {
	a, _ := linalg.NewMatrix(2, 2, []float64{4, 2, 2, 3})
	l, _ := linalg.Cholesky(a)
	l00, _ := l.At(0, 0)
	l10, _ := l.At(1, 0)
	fmt.Printf("L[0,0]=%.1f L[1,0]=%.1f\n", l00, l10)
	// Output: L[0,0]=2.0 L[1,0]=1.0
}

func ExampleRepairPSD() {
	bad, _ := linalg.NewMatrix(2, 2, []float64{1, 2, 2, 1})
	res, _ := linalg.RepairPSD(bad)
	fmt.Printf("repaired=%v method=%s\n", res.Repaired, res.Method)
	// Output: repaired=true method=eigen_clip
}
