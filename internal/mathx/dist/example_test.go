// Copyright 2026 doguhanniltextra
// SPDX-License-Identifier: Apache-2.0

package dist_test

import (
	"fmt"

	"github.com/equilens/equilens/internal/mathx/dist"
)

func ExampleNormal_InvCDF() {
	n, _ := dist.NewNormal(0, 1)
	q, _ := n.InvCDF(0.95)
	fmt.Printf("%.4f\n", q)
	// Output: 1.6449
}

func ExampleChiSquare_Survival() {
	cs, _ := dist.NewChiSquare(1)
	p, _ := cs.Survival(3.841458820694124)
	fmt.Printf("%.2f\n", p)
	// Output: 0.05
}
