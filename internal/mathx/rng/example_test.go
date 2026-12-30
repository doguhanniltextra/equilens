// Copyright 2026 doguhanniltextra
// SPDX-License-Identifier: Apache-2.0

package rng_test

import (
	"fmt"

	"github.com/equilens/equilens/internal/mathx/rng"
)

func ExampleNewChunkStream() {
	s1 := rng.NewChunkStream(42, 0)
	s2 := rng.NewChunkStream(42, 0)
	fmt.Println(s1.Uint64() == s2.Uint64())
	// Output: true
}
