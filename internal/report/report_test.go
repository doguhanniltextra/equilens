// Copyright 2026 doguhanniltextra
// SPDX-License-Identifier: Apache-2.0

package report_test

import (
	"bytes"
	"encoding/csv"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/equilens/equilens/internal/fin"
	"github.com/equilens/equilens/internal/report"
)

func TestReportGoldenFormats(t *testing.T) {
	for _, format := range []report.Format{report.FormatJSON, report.FormatCSV, report.FormatMD, report.FormatHTML, report.FormatTable} {
		t.Run(string(format), func(t *testing.T) {
			got, err := report.Render(sampleReport(), format)
			if err != nil {
				t.Fatal(err)
			}
			path := filepath.Join("..", "..", "testdata", "golden", "report."+string(format))
			if os.Getenv("UPDATE_GOLDEN") == "1" {
				if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(path, got, 0o644); err != nil {
					t.Fatal(err)
				}
				return
			}
			want, err := os.ReadFile(path)
			if err != nil {
				t.Fatalf("read golden %s (set UPDATE_GOLDEN=1 only for intentional changes): %v", path, err)
			}
			if !bytes.Equal(got, want) {
				t.Fatalf("%s output differs from golden %s", format, path)
			}
		})
	}
}

func sampleReport() *report.Report {
	r := report.NewReport(report.Metadata{
		Title:           "ACME <script>alert(1)</script> Report",
		Ticker:          "ACME",
		GeneratedAt:     time.Date(2026, 12, 15, 1, 0, 0, 0, time.UTC),
		SoftwareVersion: "0.1.0-test",
		ConfigHash:      "cfg_abc123",
		DataHashes:      map[string]string{"prices": "sha_p1", "fundamentals": "sha_f1"},
		Seed:            42,
		Workers:         4,
		BaseCurrency:    "USD",
	})
	r.ExecutiveSummary = report.Section{
		ID:        "executive_summary",
		Title:     "Executive Summary",
		Available: true,
		Metrics: []report.MetricRow{
			{Label: "Fair Value", Value: "123.45", Unit: "per_share", Currency: "USD", Date: "2026-12-15"},
		},
	}
	r.FootballField = report.Section{
		ID:        "football_field",
		Title:     "Football Field Valuation",
		Available: true,
		Bars: []report.BarItem{
			{Label: "DCF", Low: 100, Mid: 120, High: 140, Unit: "USD"},
			{Label: "DDM", Low: 95, Mid: 110, High: 125, Unit: "USD"},
		},
	}
	r.Assumptions = []report.Assumption{
		{Name: "WACC", Value: "0.095", Unit: "ratio", Source: "CAPM"},
	}
	r.Trace = []fin.TraceStep{
		{Name: "cost_of_equity", Value: 0.11, Unit: "ratio", Formula: "rf + beta*erp"},
		{Name: "wacc", Value: 0.095, Unit: "ratio", Formula: "wE*kE + wD*kD*(1-t)"},
	}
	r.Warnings = []fin.Warning{
		{Code: "SQRT_TIME_SCALING_CAVEAT", Message: "assumes i.i.d. returns", Severity: fin.SeverityWarn},
	}
	r.Limitations = []string{"VaR is not worst-case loss."}
	// Intentionally leave Backtest, Sensitivity, MonteCarlo, DCFBreakdown, RiskDashboard unavailable.
	return r
}

func TestRenderAllFormatsConsistencyAndUnavailable(t *testing.T) {
	r := sampleReport()

	for _, f := range []report.Format{
		report.FormatTable,
		report.FormatJSON,
		report.FormatCSV,
		report.FormatMD,
		report.FormatHTML,
	} {
		out, err := report.Render(r, f)
		if err != nil {
			t.Fatalf("Render(%s) error: %v", f, err)
		}
		s := string(out)
		for _, want := range []string{"123.45", "SQRT_TIME_SCALING_CAVEAT", "cfg_abc123", "sha_p1", "cost_of_equity", "unavailable"} {
			if !strings.Contains(strings.ToLower(s), strings.ToLower(want)) {
				t.Fatalf("format %s missing %q", f, want)
			}
		}
	}
}

func TestRenderJSONSchemaAndTraceOrder(t *testing.T) {
	r := sampleReport()
	raw, err := report.RenderJSON(r)
	if err != nil {
		t.Fatalf("RenderJSON error: %v", err)
	}
	var decoded report.Report
	if err := json.Unmarshal(raw, &decoded); err != nil {
		t.Fatalf("json.Unmarshal error: %v", err)
	}
	if decoded.SchemaVersion != report.SchemaVersion {
		t.Fatalf("schema_version = %q, want %q", decoded.SchemaVersion, report.SchemaVersion)
	}
	if len(decoded.Trace) != 2 || decoded.Trace[0].Name != "cost_of_equity" || decoded.Trace[1].Name != "wacc" {
		t.Fatalf("trace order lost: %+v", decoded.Trace)
	}
	if decoded.Backtest.Available {
		t.Fatalf("expected Backtest to remain unavailable")
	}

	h1, err := r.JSONHash()
	if err != nil {
		t.Fatalf("JSONHash err: %v", err)
	}
	h2, err := decoded.JSONHash()
	if err != nil {
		t.Fatalf("JSONHash decoded err: %v", err)
	}
	if h1 != h2 {
		t.Fatalf("canonical JSON hash not stable: %s != %s", h1, h2)
	}
}

func TestRenderCSVMetadataColumns(t *testing.T) {
	r := sampleReport()
	raw, err := report.RenderCSV(r)
	if err != nil {
		t.Fatalf("RenderCSV error: %v", err)
	}
	rows, err := csv.NewReader(bytes.NewReader(raw)).ReadAll()
	if err != nil {
		t.Fatalf("csv.ReadAll error: %v", err)
	}
	if len(rows) < 5 {
		t.Fatalf("too few CSV rows: %d", len(rows))
	}
	if rows[0][0] != "section" || rows[0][3] != "date" || rows[0][6] != "unit" || rows[0][7] != "currency" {
		t.Fatalf("unexpected CSV header: %v", rows[0])
	}
}

func TestRenderHTMLEscapingAndOfflineSelfContained(t *testing.T) {
	r := sampleReport()
	raw, err := report.RenderHTML(r)
	if err != nil {
		t.Fatalf("RenderHTML error: %v", err)
	}
	s := string(raw)
	if strings.Contains(s, "<script>alert(1)</script>") {
		t.Fatalf("HTML did not escape script tag")
	}
	if !strings.Contains(s, "&lt;script&gt;alert(1)&lt;/script&gt;") {
		t.Fatalf("expected escaped script text in HTML")
	}
	if strings.Contains(s, "https://") || strings.Contains(s, "http://cdn") {
		t.Fatalf("HTML report must be offline self-contained without external links")
	}
	if !strings.Contains(s, "<svg ") {
		t.Fatalf("expected inline SVG football field chart")
	}
}
