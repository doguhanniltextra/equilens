// Copyright 2026 doguhanniltextra
// SPDX-License-Identifier: Apache-2.0

package report

import (
	"bytes"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"html/template"
	"math"
	"strings"
	"text/tabwriter"
)

// Render formats r into the requested output Format.
func Render(r *Report, format Format) ([]byte, error) {
	if r == nil {
		return nil, fmt.Errorf("report: nil report")
	}
	if err := format.Validate(); err != nil {
		return nil, err
	}
	switch format {
	case FormatJSON:
		return RenderJSON(r)
	case FormatTable:
		return RenderTable(r)
	case FormatCSV:
		return RenderCSV(r)
	case FormatMD:
		return RenderMarkdown(r)
	case FormatHTML:
		return RenderHTML(r)
	default:
		return nil, fmt.Errorf("%w: %q", ErrInvalidFormat, format)
	}
}

// RenderJSON emits deterministic indented JSON containing schema_version,
// all sections, assumptions, trace steps, warnings, limitations, and metadata.
func RenderJSON(r *Report) ([]byte, error) {
	if r == nil {
		return nil, fmt.Errorf("report: nil report")
	}
	out, err := json.MarshalIndent(r, "", "  ")
	if err != nil {
		return nil, err
	}
	return append(out, '\n'), nil
}

// RenderTable emits a terminal-friendly aligned plain-text report.
func RenderTable(r *Report) ([]byte, error) {
	if r == nil {
		return nil, fmt.Errorf("report: nil report")
	}
	var buf bytes.Buffer
	fmt.Fprintf(&buf, "=== %s (schema %s) ===\n", r.Metadata.Title, r.SchemaVersion)
	if r.Metadata.Ticker != "" {
		fmt.Fprintf(&buf, "Ticker: %s\n", r.Metadata.Ticker)
	}
	if r.Metadata.BaseCurrency != "" {
		fmt.Fprintf(&buf, "Currency: %s\n", r.Metadata.BaseCurrency)
	}
	buf.WriteString("\n")

	for _, sec := range r.Sections() {
		fmt.Fprintf(&buf, "[%s]\n", sec.Title)
		if !sec.Available {
			fmt.Fprintf(&buf, "  unavailable: %s\n\n", sec.UnavailableReason)
			continue
		}
		if len(sec.Metrics) > 0 {
			tw := tabwriter.NewWriter(&buf, 0, 2, 2, ' ', 0)
			for _, m := range sec.Metrics {
				fmt.Fprintf(tw, "  %s\t%s\t%s\n", m.Label, m.Value, m.Unit)
			}
			_ = tw.Flush()
		}
		if sec.Table != nil && len(sec.Table.Columns) > 0 {
			tw := tabwriter.NewWriter(&buf, 0, 2, 2, ' ', 0)
			fmt.Fprintf(tw, "  %s\n", strings.Join(sec.Table.Columns, "\t"))
			for _, row := range sec.Table.Rows {
				fmt.Fprintf(tw, "  %s\n", strings.Join(row, "\t"))
			}
			_ = tw.Flush()
		}
		if sec.Note != "" {
			fmt.Fprintf(&buf, "  Note: %s\n", sec.Note)
		}
		buf.WriteString("\n")
	}

	if len(r.Assumptions) > 0 {
		buf.WriteString("[Assumptions]\n")
		tw := tabwriter.NewWriter(&buf, 0, 2, 2, ' ', 0)
		fmt.Fprintln(tw, "  Name\tValue\tUnit\tSource")
		for _, a := range r.Assumptions {
			fmt.Fprintf(tw, "  %s\t%s\t%s\t%s\n", a.Name, a.Value, a.Unit, a.Source)
		}
		_ = tw.Flush()
		buf.WriteString("\n")
	}

	if len(r.Warnings) > 0 {
		buf.WriteString("[Warnings]\n")
		for _, w := range r.Warnings {
			fmt.Fprintf(&buf, "  [%s] %s: %s\n", w.Severity, w.Code, w.Message)
		}
		buf.WriteString("\n")
	}

	if len(r.Limitations) > 0 {
		buf.WriteString("[Limitations]\n")
		for _, l := range r.Limitations {
			fmt.Fprintf(&buf, "  - %s\n", l)
		}
		buf.WriteString("\n")
	}

	if len(r.Trace) > 0 {
		buf.WriteString("[Calculation Trace]\n")
		tw := tabwriter.NewWriter(&buf, 0, 2, 2, ' ', 0)
		fmt.Fprintln(tw, "  #\tName\tValue\tUnit\tFormula")
		for i, tr := range r.Trace {
			fmt.Fprintf(tw, "  %d\t%s\t%g\t%s\t%s\n", i+1, tr.Name, tr.Value, tr.Unit, tr.Formula)
		}
		_ = tw.Flush()
		buf.WriteString("\n")
	}

	buf.WriteString("[Reproducibility]\n")
	fmt.Fprintf(&buf, "  version=%s generated_at=%s seed=%d workers=%d config_hash=%s\n",
		r.Metadata.SoftwareVersion,
		r.Metadata.GeneratedAt.UTC().Format("2006-01-02T15:04:05Z"),
		r.Metadata.Seed,
		r.Metadata.Workers,
		r.Metadata.ConfigHash,
	)
	for _, dh := range r.Metadata.SortedDataHashes() {
		fmt.Fprintf(&buf, "  data_hash[%s]=%s\n", dh[0], dh[1])
	}
	return buf.Bytes(), nil
}

// RenderCSV exports metrics, tables, assumptions, warnings, and trace rows in a
// normalized CSV preserving section, ticker, date, label, value, unit, currency,
// status, and detail columns.
func RenderCSV(r *Report) ([]byte, error) {
	if r == nil {
		return nil, fmt.Errorf("report: nil report")
	}
	var buf bytes.Buffer
	w := csv.NewWriter(&buf)
	header := []string{"section", "status", "ticker", "date", "label", "value", "unit", "currency", "detail"}
	if err := w.Write(header); err != nil {
		return nil, err
	}

	baseCurr := string(r.Metadata.BaseCurrency)
	for _, sec := range r.Sections() {
		if !sec.Available {
			if err := w.Write([]string{sec.ID, "unavailable", r.Metadata.Ticker, "", sec.Title, "", "", baseCurr, sec.UnavailableReason}); err != nil {
				return nil, err
			}
			continue
		}
		for _, m := range sec.Metrics {
			tk := m.Ticker
			if tk == "" {
				tk = r.Metadata.Ticker
			}
			curr := m.Currency
			if curr == "" {
				curr = baseCurr
			}
			if err := w.Write([]string{sec.ID, "ok", tk, m.Date, m.Label, m.Value, m.Unit, curr, ""}); err != nil {
				return nil, err
			}
		}
		if sec.Table != nil {
			for rowIdx, row := range sec.Table.Rows {
				for colIdx, val := range row {
					colName := fmt.Sprintf("col_%d", colIdx)
					if colIdx < len(sec.Table.Columns) {
						colName = sec.Table.Columns[colIdx]
					}
					if err := w.Write([]string{sec.ID, "ok", r.Metadata.Ticker, "", fmt.Sprintf("row_%d.%s", rowIdx+1, colName), val, "", baseCurr, ""}); err != nil {
						return nil, err
					}
				}
			}
		}
	}

	for _, a := range r.Assumptions {
		if err := w.Write([]string{"assumptions", "ok", r.Metadata.Ticker, "", a.Name, a.Value, a.Unit, baseCurr, a.Source}); err != nil {
			return nil, err
		}
	}
	for _, warn := range r.Warnings {
		if err := w.Write([]string{"warnings", string(warn.Severity), r.Metadata.Ticker, "", warn.Code, "", "", "", warn.Message}); err != nil {
			return nil, err
		}
	}
	for i, tr := range r.Trace {
		if err := w.Write([]string{"trace", "ok", r.Metadata.Ticker, "", fmt.Sprintf("%d:%s", i+1, tr.Name), fmt.Sprintf("%g", tr.Value), tr.Unit, baseCurr, tr.Formula}); err != nil {
			return nil, err
		}
	}
	metaRows := [][]string{
		{"reproducibility", "ok", r.Metadata.Ticker, r.Metadata.GeneratedAt.UTC().Format("2006-01-02T15:04:05Z"), "software_version", r.Metadata.SoftwareVersion, "", "", ""},
		{"reproducibility", "ok", r.Metadata.Ticker, "", "config_hash", r.Metadata.ConfigHash, "", "", ""},
		{"reproducibility", "ok", r.Metadata.Ticker, "", "seed", fmt.Sprintf("%d", r.Metadata.Seed), "", "", ""},
		{"reproducibility", "ok", r.Metadata.Ticker, "", "workers", fmt.Sprintf("%d", r.Metadata.Workers), "", "", ""},
	}
	for _, dh := range r.Metadata.SortedDataHashes() {
		metaRows = append(metaRows, []string{"reproducibility", "ok", r.Metadata.Ticker, "", "data_hash:" + dh[0], dh[1], "", "", ""})
	}
	for _, mr := range metaRows {
		if err := w.Write(mr); err != nil {
			return nil, err
		}
	}
	w.Flush()
	if err := w.Error(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// RenderMarkdown emits GitHub-Flavored Markdown suitable for PRs, docs, or Obsidian.
func RenderMarkdown(r *Report) ([]byte, error) {
	if r == nil {
		return nil, fmt.Errorf("report: nil report")
	}
	var buf bytes.Buffer
	fmt.Fprintf(&buf, "# %s\n\n", r.Metadata.Title)
	fmt.Fprintf(&buf, "> Schema `%s` | Version `%s` | Generated `%s`\n\n",
		r.SchemaVersion, r.Metadata.SoftwareVersion, r.Metadata.GeneratedAt.UTC().Format("2006-01-02T15:04:05Z"))

	for _, sec := range r.Sections() {
		fmt.Fprintf(&buf, "## %s\n\n", sec.Title)
		if !sec.Available {
			fmt.Fprintf(&buf, "_Unavailable: %s_\n\n", sec.UnavailableReason)
			continue
		}
		if len(sec.Metrics) > 0 {
			buf.WriteString("| Metric | Value | Unit |\n|---|---|---|\n")
			for _, m := range sec.Metrics {
				fmt.Fprintf(&buf, "| %s | %s | %s |\n", mdEscape(m.Label), mdEscape(m.Value), mdEscape(m.Unit))
			}
			buf.WriteString("\n")
		}
		if sec.Table != nil && len(sec.Table.Columns) > 0 {
			buf.WriteString("| " + strings.Join(sec.Table.Columns, " | ") + " |\n")
			seps := make([]string, len(sec.Table.Columns))
			for i := range seps {
				seps[i] = "---"
			}
			buf.WriteString("| " + strings.Join(seps, " | ") + " |\n")
			for _, row := range sec.Table.Rows {
				esc := make([]string, len(row))
				for i, c := range row {
					esc[i] = mdEscape(c)
				}
				buf.WriteString("| " + strings.Join(esc, " | ") + " |\n")
			}
			buf.WriteString("\n")
		}
		if sec.Note != "" {
			fmt.Fprintf(&buf, "> %s\n\n", sec.Note)
		}
	}

	if len(r.Assumptions) > 0 {
		buf.WriteString("## Assumptions\n\n| Name | Value | Unit | Source |\n|---|---|---|---|\n")
		for _, a := range r.Assumptions {
			fmt.Fprintf(&buf, "| %s | %s | %s | %s |\n", mdEscape(a.Name), mdEscape(a.Value), mdEscape(a.Unit), mdEscape(a.Source))
		}
		buf.WriteString("\n")
	}

	if len(r.Warnings) > 0 {
		buf.WriteString("## Data Quality Warnings\n\n")
		for _, w := range r.Warnings {
			fmt.Fprintf(&buf, "- **`[%s]` `%s`**: %s\n", w.Severity, w.Code, w.Message)
		}
		buf.WriteString("\n")
	}

	if len(r.Limitations) > 0 {
		buf.WriteString("## Model Limitations\n\n")
		for _, l := range r.Limitations {
			fmt.Fprintf(&buf, "- %s\n", l)
		}
		buf.WriteString("\n")
	}

	if len(r.Trace) > 0 {
		buf.WriteString("## Calculation Trace\n\n| # | Name | Value | Unit | Formula |\n|---|---|---|---|---|\n")
		for i, tr := range r.Trace {
			fmt.Fprintf(&buf, "| %d | %s | %g | %s | `%s` |\n", i+1, mdEscape(tr.Name), tr.Value, mdEscape(tr.Unit), tr.Formula)
		}
		buf.WriteString("\n")
	}

	buf.WriteString("---\n\n## Reproducibility\n\n")
	fmt.Fprintf(&buf, "- **Config Hash:** `%s`\n- **Seed:** `%d`\n- **Workers:** `%d`\n- **Version:** `%s`\n- **Timestamp:** `%s`\n",
		r.Metadata.ConfigHash, r.Metadata.Seed, r.Metadata.Workers, r.Metadata.SoftwareVersion, r.Metadata.GeneratedAt.UTC().Format("2006-01-02T15:04:05Z"))
	for _, dh := range r.Metadata.SortedDataHashes() {
		fmt.Fprintf(&buf, "- **Data Hash (`%s`):** `%s`\n", dh[0], dh[1])
	}
	return buf.Bytes(), nil
}

func mdEscape(s string) string {
	return strings.ReplaceAll(s, "|", "\\|")
}

type htmlView struct {
	Report     *Report
	Sections   []htmlSectionView
	DataHashes [][2]string
	Timestamp  string
}

type htmlSectionView struct {
	Section
	BarSVG template.HTML
}

var htmlReportTmpl = template.Must(template.New("report").Parse(`<!DOCTYPE html>
<html lang="en">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>{{.Report.Metadata.Title}}</title>
<style>
  :root { color-scheme: light dark; font-family: system-ui, -apple-system, sans-serif; line-height: 1.5; }
  body { max-width: 1080px; margin: 0 auto; padding: 24px; background: #f8fafc; color: #0f172a; }
  h1 { margin: 0 0 4px 0; font-size: 1.8rem; }
  h2 { margin: 28px 0 10px 0; padding-bottom: 6px; border-bottom: 1px solid #cbd5e1; font-size: 1.2rem; }
  .meta { color: #475569; font-size: 0.9rem; margin-bottom: 20px; }
  .card { background: #ffffff; border: 1px solid #e2e8f0; border-radius: 8px; padding: 16px; margin-bottom: 16px; }
  .unavail { color: #64748b; font-style: italic; }
  table { width: 100%; border-collapse: collapse; font-size: 0.9rem; margin-top: 8px; }
  th, td { border: 1px solid #e2e8f0; padding: 6px 10px; text-align: left; }
  th { background: #f1f5f9; font-weight: 600; }
  .warn { border-left: 4px solid #f59e0b; padding: 6px 10px; margin: 6px 0; background: #fffbeb; }
  .warn.error { border-color: #ef4444; background: #fef2f2; }
  .note { margin-top: 8px; font-size: 0.85rem; color: #475569; }
  footer { margin-top: 32px; padding-top: 12px; border-top: 1px solid #cbd5e1; font-size: 0.82rem; color: #475569; }
  code { background: #e2e8f0; padding: 1px 4px; border-radius: 4px; font-size: 0.85em; }
</style>
</head>
<body>
  <header>
    <h1>{{.Report.Metadata.Title}}</h1>
    <div class="meta">Schema <code>{{.Report.SchemaVersion}}</code>{{if .Report.Metadata.Ticker}} · Ticker <strong>{{.Report.Metadata.Ticker}}</strong>{{end}}{{if .Report.Metadata.BaseCurrency}} · Currency <strong>{{.Report.Metadata.BaseCurrency}}</strong>{{end}} · Generated {{.Timestamp}}</div>
  </header>

  {{range .Sections}}
  <section class="card" id="{{.ID}}">
    <h2>{{.Title}}</h2>
    {{if not .Available}}
      <p class="unavail">Unavailable: {{.UnavailableReason}}</p>
    {{else}}
      {{if .Metrics}}
      <table>
        <thead><tr><th>Metric</th><th>Value</th><th>Unit</th></tr></thead>
        <tbody>
        {{range .Metrics}}<tr><td>{{.Label}}</td><td>{{.Value}}</td><td>{{.Unit}}</td></tr>{{end}}
        </tbody>
      </table>
      {{end}}
      {{if .BarSVG}}<div style="margin-top:12px;">{{.BarSVG}}</div>{{end}}
      {{if .Table}}
      <table>
        <thead><tr>{{range .Table.Columns}}<th>{{.}}</th>{{end}}</tr></thead>
        <tbody>
        {{range .Table.Rows}}<tr>{{range .}}<td>{{.}}</td>{{end}}</tr>{{end}}
        </tbody>
      </table>
      {{end}}
      {{if .Note}}<p class="note">{{.Note}}</p>{{end}}
    {{end}}
  </section>
  {{end}}

  <section class="card" id="assumptions">
    <h2>Assumptions</h2>
    {{if .Report.Assumptions}}
    <table>
      <thead><tr><th>Name</th><th>Value</th><th>Unit</th><th>Source</th></tr></thead>
      <tbody>
      {{range .Report.Assumptions}}<tr><td>{{.Name}}</td><td>{{.Value}}</td><td>{{.Unit}}</td><td>{{.Source}}</td></tr>{{end}}
      </tbody>
    </table>
    {{else}}
    <p class="unavail">No assumptions recorded.</p>
    {{end}}
  </section>

  <section class="card" id="warnings">
    <h2>Data Quality Warnings &amp; Model Limitations</h2>
    {{if .Report.Warnings}}
      {{range .Report.Warnings}}<div class="warn {{.Severity}}"><strong>[{{.Severity}}] <code>{{.Code}}</code></strong>: {{.Message}}</div>{{end}}
    {{else}}
      <p class="unavail">No warnings recorded.</p>
    {{end}}
    {{if .Report.Limitations}}
      <ul>{{range .Report.Limitations}}<li>{{.}}</li>{{end}}</ul>
    {{end}}
  </section>

  {{if .Report.Trace}}
  <section class="card" id="trace">
    <h2>Calculation Trace</h2>
    <table>
      <thead><tr><th>#</th><th>Name</th><th>Value</th><th>Unit</th><th>Formula</th></tr></thead>
      <tbody>
      {{range $i, $t := .Report.Trace}}<tr><td>{{$i}}</td><td>{{$t.Name}}</td><td>{{$t.Value}}</td><td>{{$t.Unit}}</td><td><code>{{$t.Formula}}</code></td></tr>{{end}}
      </tbody>
    </table>
  </section>
  {{end}}

  <footer>
    <strong>Reproducibility Footer</strong> —
    Version: <code>{{.Report.Metadata.SoftwareVersion}}</code> ·
    Seed: <code>{{.Report.Metadata.Seed}}</code> ·
    Workers: <code>{{.Report.Metadata.Workers}}</code> ·
    Config Hash: <code>{{.Report.Metadata.ConfigHash}}</code> ·
    Timestamp: <code>{{.Timestamp}}</code>
    {{range .DataHashes}}<div>Data Hash (<code>{{index . 0}}</code>): <code>{{index . 1}}</code></div>{{end}}
  </footer>
</body>
</html>
`))

// RenderHTML emits a self-contained, offline HTML report with embedded CSS,
// inline SVG range bars, escaped dynamic fields, explicit unavailable markers,
// warnings, limitations, ordered trace, and reproducibility footer.
func RenderHTML(r *Report) ([]byte, error) {
	if r == nil {
		return nil, fmt.Errorf("report: nil report")
	}
	rawSecs := r.Sections()
	secs := make([]htmlSectionView, len(rawSecs))
	for i, s := range rawSecs {
		secs[i] = htmlSectionView{
			Section: s,
			BarSVG:  renderBarSVG(s.Bars),
		}
	}
	view := htmlView{
		Report:     r,
		Sections:   secs,
		DataHashes: r.Metadata.SortedDataHashes(),
		Timestamp:  r.Metadata.GeneratedAt.UTC().Format("2006-01-02T15:04:05Z"),
	}
	var buf bytes.Buffer
	if err := htmlReportTmpl.Execute(&buf, view); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func renderBarSVG(bars []BarItem) template.HTML {
	if len(bars) == 0 {
		return ""
	}
	minV := math.Inf(1)
	maxV := math.Inf(-1)
	for _, b := range bars {
		if b.Low < minV {
			minV = b.Low
		}
		if b.Mid < minV {
			minV = b.Mid
		}
		if b.High > maxV {
			maxV = b.High
		}
		if b.Mid > maxV {
			maxV = b.Mid
		}
	}
	span := maxV - minV
	if span <= 0 || math.IsNaN(span) || math.IsInf(span, 0) {
		return ""
	}

	const (
		width    = 680
		labelW   = 180
		chartW   = 460
		rowH     = 28
		padTop   = 12
		barH     = 14
		padRight = 40
	)
	height := padTop + len(bars)*rowH + 8
	scale := func(v float64) float64 {
		return float64(labelW) + ((v-minV)/span)*float64(chartW)
	}

	var buf bytes.Buffer
	fmt.Fprintf(&buf, `<svg viewBox="0 0 %d %d" width="100%%" style="max-width:%dpx;" xmlns="http://www.w3.org/2000/svg">`, width, height, width)
	for i, b := range bars {
		y := padTop + i*rowH
		x1 := scale(b.Low)
		x2 := scale(b.High)
		xm := scale(b.Mid)
		w := x2 - x1
		if w < 2 {
			w = 2
		}
		fmt.Fprintf(&buf, `<text x="0" y="%d" font-size="12" fill="#334155">%s</text>`, y+11, template.HTMLEscapeString(b.Label))
		fmt.Fprintf(&buf, `<rect x="%.1f" y="%d" width="%.1f" height="%d" rx="3" fill="#3b82f6" opacity="0.75"/>`, x1, y, w, barH)
		fmt.Fprintf(&buf, `<line x1="%.1f" y1="%d" x2="%.1f" y2="%d" stroke="#0f172a" stroke-width="2"/>`, xm, y-1, xm, y+barH+1)
	}
	buf.WriteString(`</svg>`)
	return template.HTML(buf.String())
}
