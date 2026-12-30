// Copyright 2026 doguhanniltextra
// SPDX-License-Identifier: Apache-2.0

package cli_test

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/equilens/equilens/internal/cli"
	"github.com/equilens/equilens/internal/report"
)

func chdirRepoRoot(t *testing.T) {
	t.Helper()
	origWD, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(filepath.Join("..", "..")); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chdir(origWD) })
}

func TestValueSensitivityAndMonteCarlo(t *testing.T) {
	chdirRepoRoot(t)
	cfgPath := filepath.Join("configs", "run.example.yaml")

	code, out, errOut := runCLI("value", "--config", cfgPath, "--sensitivity", "--monte-carlo", "--format", "json", "--seed", "42")
	if code != cli.ExitOK {
		t.Fatalf("value --sensitivity --monte-carlo failed code=%d err=%s", code, errOut)
	}
	var rep report.Report
	if err := json.Unmarshal([]byte(out), &rep); err != nil {
		t.Fatalf("invalid report JSON: %v", err)
	}
	if !rep.Sensitivity.Available || rep.Sensitivity.Table == nil || len(rep.Sensitivity.Table.Rows) == 0 {
		t.Fatalf("expected populated sensitivity table, got available=%v", rep.Sensitivity.Available)
	}
	if !rep.MonteCarlo.Available || len(rep.MonteCarlo.Metrics) == 0 {
		t.Fatalf("expected populated monte carlo section, got available=%v", rep.MonteCarlo.Available)
	}
}

func TestValueBatchAndFailFast(t *testing.T) {
	chdirRepoRoot(t)
	dir := t.TempDir()
	cfgPath, err := filepath.Abs(filepath.Join("configs", "run.example.yaml"))
	if err != nil {
		t.Fatal(err)
	}

	// YAML list batch with one valid and one missing config.
	batchYAML := filepath.Join(dir, "batch.yaml")
	if err := os.WriteFile(batchYAML, []byte("- "+cfgPath+"\n- /nonexistent/missing.yaml\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	code, _, errOut := runCLI("value", "--batch", batchYAML, "--format", "table")
	if code == cli.ExitOK {
		t.Fatalf("expected non-zero exit code for batch with missing config, err=%s", errOut)
	}

	// Comma-separated batch with --fail-fast starting with missing config stops immediately.
	batchCSV := filepath.Join(dir, "batch.txt")
	if err := os.WriteFile(batchCSV, []byte("/nonexistent/first.yaml,"+cfgPath+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	code, out, _ := runCLI("value", "--batch", batchCSV, "--fail-fast", "--format", "table")
	if code == cli.ExitOK {
		t.Fatalf("expected non-zero exit code with --fail-fast")
	}
	if strings.Contains(out, "Executive Summary") {
		t.Fatalf("expected --fail-fast to stop before second config, got output: %s", out)
	}
}

func TestToolsSubcommands(t *testing.T) {
	// compound
	code, out, errOut := runCLI("tools", "compound", "--initial", "10000", "--monthly", "500", "--return", "0.08", "--years", "5", "--inflation", "0.03", "--format", "json")
	if code != cli.ExitOK || !strings.Contains(out, `"final_balance"`) || !strings.Contains(out, `"final_real_balance"`) {
		t.Fatalf("tools compound failed code=%d out=%s err=%s", code, out, errOut)
	}
	// real-return
	code, out, errOut = runCLI("tools", "real-return", "--nominal", "0.50", "--benchmark", "inflation=0.30,usd=0.20", "--format", "json")
	if code != cli.ExitOK || !strings.Contains(out, `"purchasing_power_index"`) {
		t.Fatalf("tools real-return failed code=%d out=%s err=%s", code, out, errOut)
	}
	// multiples
	code, out, errOut = runCLI("tools", "multiples", "--ticker", "DEMO", "--price", "100", "--eps", "10", "--pe-peers", "A=12,B=15,C=18", "--format", "json")
	if code != cli.ExitOK || !strings.Contains(out, `"implied_per_share"`) {
		t.Fatalf("tools multiples failed code=%d out=%s err=%s", code, out, errOut)
	}
	// dividend-income
	code, out, errOut = runCLI("tools", "dividend-income", "--shares", "100", "--price", "50", "--dps", "2", "--growth", "0.05", "--tax", "0.10", "--years", "5", "--required-return", "0.10", "--format", "json")
	if code != cli.ExitOK || !strings.Contains(out, `"ddm_per_share"`) {
		t.Fatalf("tools dividend-income failed code=%d out=%s err=%s", code, out, errOut)
	}
	// pnl
	code, out, errOut = runCLI("tools", "pnl", "--currency", "USD", "--lots", "AAPL:10:150:180:5,MSFT:5:300:350", "--format", "json")
	if code != cli.ExitOK || !strings.Contains(out, `"total_pnl"`) {
		t.Fatalf("tools pnl failed code=%d out=%s err=%s", code, out, errOut)
	}
	// concentration
	code, out, errOut = runCLI("tools", "concentration", "--weights", "AAPL=0.55,MSFT=0.30,GOOG=0.15", "--format", "json")
	if code != cli.ExitOK || !strings.Contains(out, `"critical"`) {
		t.Fatalf("tools concentration failed code=%d out=%s err=%s", code, out, errOut)
	}
}

func TestRiskStressFactor(t *testing.T) {
	chdirRepoRoot(t)
	cfgPath := filepath.Join("configs", "risk.example.yaml")
	if _, err := os.Stat(cfgPath); err != nil {
		t.Skipf("risk example config not found: %v", err)
	}
	code, out, errOut := runCLI("risk", "stress", "--config", cfgPath, "--factor", "equity=-0.20,rates=100bps", "--scenario", "shock_test", "--format", "json")
	if code != cli.ExitOK {
		t.Fatalf("risk stress --factor failed code=%d err=%s", code, errOut)
	}
	var rep report.Report
	if err := json.Unmarshal([]byte(out), &rep); err != nil {
		t.Fatalf("invalid report JSON: %v", err)
	}
	if len(rep.ExtraSections) == 0 || rep.ExtraSections[0].Title != "Factor Stress Test" {
		t.Fatalf("expected Factor Stress Test section, got %+v", rep.ExtraSections)
	}
}

func TestDataValidateXLSX(t *testing.T) {
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	writeEntry := func(name, content string) {
		t.Helper()
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(content)); err != nil {
			t.Fatal(err)
		}
	}
	writeEntry("xl/worksheets/sheet1.xml", `<?xml version="1.0" encoding="UTF-8"?>
<worksheet><sheetData>
  <row r="1"><c r="A1" t="inlineStr"><is><t>date</t></is></c><c r="B1" t="inlineStr"><is><t>open</t></is></c><c r="C1" t="inlineStr"><is><t>high</t></is></c><c r="D1" t="inlineStr"><is><t>low</t></is></c><c r="E1" t="inlineStr"><is><t>close</t></is></c><c r="F1" t="inlineStr"><is><t>adj_close</t></is></c><c r="G1" t="inlineStr"><is><t>volume</t></is></c></row>
  <row r="2"><c r="A2" t="inlineStr"><is><t>2026-01-02</t></is></c><c r="B2"><v>99</v></c><c r="C2"><v>101</v></c><c r="D2"><v>98</v></c><c r="E2"><v>100</v></c><c r="F2"><v>100</v></c><c r="G2"><v>1000</v></c></row>
  <row r="3"><c r="A3" t="inlineStr"><is><t>2026-01-05</t></is></c><c r="B3"><v>100</v></c><c r="C3"><v>103</v></c><c r="D3"><v>99</v></c><c r="E3"><v>102</v></c><c r="F3"><v>102</v></c><c r="G3"><v>1200</v></c></row>
</sheetData></worksheet>`)
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	xlsxPath := filepath.Join(t.TempDir(), "prices.xlsx")
	if err := os.WriteFile(xlsxPath, buf.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	code, out, errOut := runCLI("data", "validate", "--provider", "xlsx", "--kind", "prices", "--path", xlsxPath, "--format", "json")
	if code != cli.ExitOK {
		t.Fatalf("data validate xlsx failed code=%d out=%s err=%s", code, out, errOut)
	}
	if !json.Valid([]byte(out)) {
		t.Fatalf("expected valid validate json output, got: %s", out)
	}
}
