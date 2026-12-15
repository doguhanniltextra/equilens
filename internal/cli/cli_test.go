package cli_test

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/equilens/equilens/internal/cli"
)

func runCLI(args ...string) (int, string, string) {
	var out, errBuf bytes.Buffer
	code := cli.Run(context.Background(), args, cli.BuildInfo{
		Version:   "0.1.0-test",
		Commit:    "abc123",
		BuildDate: "2026-12-15",
	}, cli.IO{Stdout: &out, Stderr: &errBuf})
	return code, out.String(), errBuf.String()
}

func TestHelpVersionAndUnknownCommand(t *testing.T) {
	code, out, _ := runCLI("--help")
	if code != cli.ExitOK || !strings.Contains(out, "equilens") {
		t.Fatalf("help got code=%d out=%q", code, out)
	}
	code, _, errOut := runCLI("nonexistent")
	if code != cli.ExitUsageError || !strings.Contains(errOut, "unknown command") {
		t.Fatalf("unknown got code=%d err=%q", code, errOut)
	}
	code, out, _ = runCLI("version", "--format", "json")
	if code != cli.ExitOK || !strings.Contains(out, `"version": "0.1.0-test"`) {
		t.Fatalf("version json got code=%d out=%q", code, out)
	}
}

func TestUILoopbackGuard(t *testing.T) {
	code, _, errOut := runCLI("ui", "--addr", "0.0.0.0:8080")
	if code != cli.ExitUsageError || !strings.Contains(errOut, "non-loopback") {
		t.Fatalf("ui non-loopback got code=%d err=%q", code, errOut)
	}
	code, _, errOut = runCLI("ui", "--addr", "127.0.0.1:8080", "--no-open")
	if code != cli.ExitRuntimeError || !strings.Contains(errOut, "not yet built") {
		t.Fatalf("ui loopback got code=%d err=%q", code, errOut)
	}
}

func TestOverwritePolicyAndExplain(t *testing.T) {
	dir := t.TempDir()
	outPath := filepath.Join(dir, "val.json")

	// Resolve repo root relative to package dir and chdir for fixture paths.
	origWD, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	root := filepath.Join("..", "..")
	if err := os.Chdir(root); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chdir(origWD) })
	cfgPath := filepath.Join("configs", "run.example.yaml")

	code, _, errOut := runCLI("value", "--config", cfgPath, "--format", "json", "--out", outPath)
	if code != cli.ExitOK {
		t.Fatalf("value write failed code=%d err=%s", code, errOut)
	}
	// Running again without --overwrite must return ExitFileConflict (3).
	code, _, _ = runCLI("value", "--config", cfgPath, "--format", "json", "--out", outPath)
	if code != cli.ExitFileConflict {
		t.Fatalf("overwrite=false got code=%d, want %d", code, cli.ExitFileConflict)
	}
	// With --overwrite it must succeed.
	code, _, errOut = runCLI("value", "--config", cfgPath, "--format", "json", "--out", outPath, "--overwrite")
	if code != cli.ExitOK {
		t.Fatalf("overwrite=true failed code=%d err=%s", code, errOut)
	}
	// explain should read trace and verify hash.
	code, out, errOut := runCLI("explain", "--run", outPath, "--verify-hash")
	if code != cli.ExitOK || !strings.Contains(out, "Canonical JSON SHA-256") {
		t.Fatalf("explain failed code=%d out=%q err=%q", code, out, errOut)
	}

	if _, err := os.Stat(outPath); err != nil {
		t.Fatalf("output missing: %v", err)
	}
}
