// Copyright 2026 doguhanniltextra
// SPDX-License-Identifier: Apache-2.0

// Command equilens is the entry point for the Equilens command-line program.
package main

import (
	"context"
	"os"

	"github.com/equilens/equilens/internal/cli"
)

// These values are set by the release build. Their defaults are deliberately
// non-sensitive and make local, unreleased builds easy to identify.
var (
	version   = "dev"
	commit    = "unknown"
	buildDate = "unknown"
)

func main() {
	code := cli.Run(context.Background(), os.Args[1:], cli.BuildInfo{
		Version:   version,
		Commit:    commit,
		BuildDate: buildDate,
	}, cli.IO{
		Stdout: os.Stdout,
		Stderr: os.Stderr,
	})
	os.Exit(code)
}
