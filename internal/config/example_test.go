// Copyright 2026 doguhanniltextra
// SPDX-License-Identifier: Apache-2.0

package config_test

import (
	"fmt"

	"github.com/equilens/equilens/internal/config"
)

func ExampleDefaultServerConfig() {
	cfg := config.DefaultServerConfig()
	fmt.Printf("addr=%s auth=%s loopback=%v\n", cfg.Server.Addr, cfg.Server.Auth.Mode, config.IsLoopbackAddr(cfg.Server.Addr))
	// Output: addr=127.0.0.1:8080 auth=none loopback=true
}
