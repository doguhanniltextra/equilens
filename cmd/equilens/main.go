// Command equilens is the entry point for the Equilens command-line program.
package main

import (
	"fmt"
	"os"
)

// These values are set by the release build. Their defaults are deliberately
// non-sensitive and make local, unreleased builds easy to identify.
var (
	version   = "dev"
	commit    = "unknown"
	buildDate = "unknown"
)

func main() {
	if len(os.Args) == 2 && os.Args[1] == "version" {
		fmt.Printf("equilens %s (commit %s, built %s)\n", version, commit, buildDate)
		return
	}

	if len(os.Args) == 2 && (os.Args[1] == "-h" || os.Args[1] == "--help" || os.Args[1] == "help") {
		fmt.Fprintln(os.Stdout, "Equilens — equity valuation and portfolio risk tools")
		fmt.Fprintln(os.Stdout, "\nUsage: equilens <command>")
		fmt.Fprintln(os.Stdout, "\nCommands:\n  version  Print build version information")
		return
	}

	fmt.Fprintln(os.Stderr, "equilens: no command provided; run 'equilens --help'")
	os.Exit(2)
}
