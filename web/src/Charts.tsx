/**
 * Copyright 2026 doguhanniltextra
 * SPDX-License-Identifier: Apache-2.0
 */

import React, { useState } from 'react';

export function fmt(n: number | null | undefined, digits = 2): string {
  if (n == null || !Number.isFinite(Number(n))) return '—';
  return Number(n).toLocaleString(undefined, { maximumFractionDigits: digits });
}

export function pctBadge(raw: string): string | null {
  const t = raw.trim();
  if (t === '') return null;
  const n = Number(t);
  if (!Number.isFinite(n)) return null;
  return `${(n * 100).toFixed(1)}%`;
}

function escapeCsv(v: string | number): string {
  const s = String(v ?? '');
  if (/[",\n\r]/.test(s)) {
    return `"${s.replace(/"/g, '""')}"`;
  }
  return s;
}

export function rowsToCsv(columns: string[], rows: (string | number)[][]): string {
  const header = columns.map(escapeCsv).join(',');
  const body = rows.map(r => r.map(escapeCsv).join(',')).join('\n');
  return body ? `${header}\n${body}` : header;
}

export function downloadBlob(filename: string, blob: Blob): void {
  const url = URL.createObjectURL(blob);
  const a = document.createElement('a');
  a.href = url;
  a.download = filename;
  document.body.appendChild(a);
  a.click();
  a.remove();
  setTimeout(() => URL.revokeObjectURL(url), 1000);
}

export function downloadText(filename: string, content: string, mime = 'text/csv;charset=utf-8'): void {
  downloadBlob(filename, new Blob([content], { type: mime }));
}

export type ExportBarProps = {
  columns: string[];
  rows: (string | number)[][];
  filename?: string;
  onReportDownload?: (format: string) => Promise<void> | void;
  reportBusy?: boolean;
};

export function ExportBar({
  columns,
  rows,
  filename = 'equilens-export.csv',
  onReportDownload,
  reportBusy,
}: ExportBarProps) {
  const [copied, setCopied] = useState(false);
  const [format, setFormat] = useState('md');

  async function handleCopy() {
    const csv = rowsToCsv(columns, rows);
    try {
      await navigator.clipboard.writeText(csv);
      setCopied(true);
      setTimeout(() => setCopied(false), 1600);
    } catch {
      const ta = document.createElement('textarea');
      ta.value = csv;
      document.body.appendChild(ta);
      ta.select();
      document.execCommand('copy');
      ta.remove();
      setCopied(true);
      setTimeout(() => setCopied(false), 1600);
    }
  }

  return (
    <div className="export-bar no-print">
      <button
        type="button"
        className="export-btn"
        onClick={() => downloadText(filename, rowsToCsv(columns, rows))}
        disabled={!rows.length}
      >
        ↓ CSV
      </button>
      <button
        type="button"
        className="export-btn"
        onClick={handleCopy}
        disabled={!rows.length}
      >
        {copied ? '✓ Copied' : '⧉ Copy'}
      </button>
      {onReportDownload && (
        <span className="report-export">
          <select
            aria-label="Report format"
            value={format}
            onChange={e => setFormat(e.target.value)}
          >
            <option value="json">JSON</option>
            <option value="csv">CSV</option>
            <option value="md">Markdown</option>
            <option value="html">HTML</option>
            <option value="table">Table</option>
          </select>
          <button
            type="button"
            className="export-btn"
            disabled={reportBusy}
            onClick={() => onReportDownload(format)}
          >
            {reportBusy ? 'Exporting…' : '↓ Report'}
          </button>
        </span>
      )}
    </div>
  );
}

export function DataTable({
  columns,
  rows,
  filename,
  hideExport,
}: {
  columns: string[];
  rows: (string | number)[][];
  filename?: string;
  hideExport?: boolean;
}) {
  return (
    <div>
      {!hideExport && rows.length > 0 && (
        <ExportBar columns={columns} rows={rows} filename={filename} />
      )}
      <div className="table-scroll">
        <table>
          <thead>
            <tr>
              {columns.map(c => (
                <th key={c}>{c}</th>
              ))}
            </tr>
          </thead>
          <tbody>
            {rows.length ? (
              rows.map((row, i) => (
                <tr key={i}>
                  {row.map((v, j) => (
                    <td key={j}>{v}</td>
                  ))}
                </tr>
              ))
            ) : (
              <tr>
                <td colSpan={columns.length}>No data</td>
              </tr>
            )}
          </tbody>
        </table>
      </div>
    </div>
  );
}

function compactNum(v: number): string {
  const abs = Math.abs(v);
  if (abs >= 1e9) return `${(v / 1e9).toFixed(1)}B`;
  if (abs >= 1e6) return `${(v / 1e6).toFixed(1)}M`;
  if (abs >= 1e3) return `${(v / 1e3).toFixed(1)}K`;
  return v.toFixed(0);
}

export function DcfBarChart({
  forecast,
  currency,
}: {
  forecast: { year: number; fcff: number; present_value: number }[];
  currency: string;
}) {
  if (!forecast || forecast.length === 0) return null;
  const w = 560;
  const h = 210;
  const padL = 56;
  const padR = 16;
  const padT = 18;
  const padB = 34;
  const plotW = w - padL - padR;
  const plotH = h - padT - padB;

  const vals = forecast.flatMap(d => [d.fcff || 0, d.present_value || 0]);
  const minVal = Math.min(0, ...vals);
  const maxVal = Math.max(0, ...vals);
  const span = maxVal - minVal || 1;
  const yOf = (v: number) => padT + ((maxVal - v) / span) * plotH;
  const yZero = yOf(0);
  const groupW = plotW / forecast.length;
  const barW = Math.min(28, Math.max(8, (groupW - 14) / 2));

  const ticks = [maxVal, (maxVal + minVal) / 2, minVal];

  return (
    <div className="chart-card">
      <div className="chart-head">
        <span>FCFF vs. Present Value ({currency})</span>
        <div className="chart-legend">
          <span><i style={{ background: '#10252b' }} />FCFF</span>
          <span><i style={{ background: '#94be4f' }} />Present value</span>
        </div>
      </div>
      <svg viewBox={`0 0 ${w} ${h}`} className="svg-chart" role="img" aria-label="DCF FCFF and Present Value bar chart">
        {ticks.map((t, idx) => {
          const y = yOf(t);
          return (
            <g key={idx}>
              <line x1={padL} y1={y} x2={w - padR} y2={y} stroke="#e7ede9" strokeDasharray={t === 0 ? undefined : '3 3'} />
              <text x={padL - 8} y={y + 4} textAnchor="end" fontSize="9.5" fill="#7c8f89" fontFamily="'DM Mono', monospace">
                {compactNum(t)}
              </text>
            </g>
          );
        })}
        <line x1={padL} y1={yZero} x2={w - padR} y2={yZero} stroke="#c8d5cf" strokeWidth="1" />
        {forecast.map((d, i) => {
          const cx = padL + i * groupW + groupW / 2;
          const fVal = d.fcff || 0;
          const pVal = d.present_value || 0;
          const fy = yOf(Math.max(0, fVal));
          const fh = Math.max(1, Math.abs(yOf(fVal) - yZero));
          const py = yOf(Math.max(0, pVal));
          const ph = Math.max(1, Math.abs(yOf(pVal) - yZero));
          return (
            <g key={d.year}>
              <rect x={cx - barW - 2} y={fy} width={barW} height={fh} rx="2" fill="#10252b">
                <title>{`Year ${d.year} FCFF: ${fmt(fVal)} ${currency}`}</title>
              </rect>
              <rect x={cx + 2} y={py} width={barW} height={ph} rx="2" fill="#94be4f">
                <title>{`Year ${d.year} PV: ${fmt(pVal)} ${currency}`}</title>
              </rect>
              <text x={cx} y={h - 12} textAnchor="middle" fontSize="10" fill="#566b66" fontFamily="'DM Mono', monospace">
                Y{d.year}
              </text>
            </g>
          );
        })}
      </svg>
    </div>
  );
}

export function ValuationRangeBar({
  fairValue,
  currentPrice,
  low,
  high,
  currency,
}: {
  fairValue: number;
  currentPrice?: number;
  low?: number;
  high?: number;
  currency: string;
}) {
  if (!Number.isFinite(fairValue)) return null;
  const rLow = low != null && Number.isFinite(low) ? low : fairValue * 0.8;
  const rHigh = high != null && Number.isFinite(high) ? high : fairValue * 1.2;
  const allPts = [rLow, rHigh, fairValue];
  if (currentPrice != null && Number.isFinite(currentPrice)) {
    allPts.push(currentPrice);
  }
  const minPt = Math.min(...allPts);
  const maxPt = Math.max(...allPts);
  const pad = (maxPt - minPt || Math.abs(fairValue) || 1) * 0.12;
  const dMin = minPt - pad;
  const dMax = maxPt + pad;
  const span = dMax - dMin || 1;
  const xPct = (v: number) => Math.max(2, Math.min(98, ((v - dMin) / span) * 100));

  const barLeft = xPct(Math.min(rLow, rHigh));
  const barWidth = Math.max(2, xPct(Math.max(rLow, rHigh)) - barLeft);
  const fairX = xPct(fairValue);
  const priceX = currentPrice != null && Number.isFinite(currentPrice) ? xPct(currentPrice) : null;

  return (
    <div className="chart-card range-card">
      <div className="chart-head">
        <span>Implied Valuation Range ({currency})</span>
        <div className="chart-legend">
          <span><i style={{ background: '#10252b' }} />Fair value</span>
          {priceX != null && <span><i style={{ background: '#c05a46' }} />Current price</span>}
        </div>
      </div>
      <div className="range-track-wrap">
        <div className="range-track">
          <div className="range-band" style={{ left: `${barLeft}%`, width: `${barWidth}%` }} />
          <div className="range-marker fair" style={{ left: `${fairX}%` }} title={`Fair value: ${fmt(fairValue)} ${currency}`}>
            <span>{fmt(fairValue)}</span>
          </div>
          {priceX != null && (
            <div className="range-marker price" style={{ left: `${priceX}%` }} title={`Current price: ${fmt(currentPrice)} ${currency}`}>
              <span>{fmt(currentPrice)}</span>
            </div>
          )}
        </div>
        <div className="range-ends">
          <span>Low {fmt(rLow)} {currency}</span>
          <span>High {fmt(rHigh)} {currency}</span>
        </div>
      </div>
    </div>
  );
}

export function GrowthChart({
  points,
  baseLabel,
  growthLabel,
  realLabel,
  currency,
}: {
  points: { label: string; base: number; growth: number; real?: number }[];
  baseLabel: string;
  growthLabel: string;
  realLabel?: string;
  currency: string;
}) {
  if (!points || points.length === 0) return null;
  const w = 560;
  const h = 210;
  const padL = 58;
  const padR = 16;
  const padT = 18;
  const padB = 34;
  const plotW = w - padL - padR;
  const plotH = h - padT - padB;

  const hasReal = points.some(p => p.real != null && Number.isFinite(p.real));
  const maxVal = Math.max(
    1,
    ...points.map(p => Math.max(0, p.base) + Math.max(0, p.growth)),
    ...points.map(p => p.real ?? 0),
  );
  const yOf = (v: number) => padT + ((maxVal - v) / maxVal) * plotH;
  const slotW = plotW / points.length;
  const barW = Math.min(34, Math.max(4, slotW * 0.68));
  const labelEvery = Math.max(1, Math.ceil(points.length / 10));

  const realPath = hasReal
    ? points
        .map((p, i) => {
          const cx = padL + i * slotW + slotW / 2;
          return `${i === 0 ? 'M' : 'L'}${cx.toFixed(1)},${yOf(p.real ?? 0).toFixed(1)}`;
        })
        .join(' ')
    : '';

  return (
    <div className="chart-card">
      <div className="chart-head">
        <span>Growth Trajectory ({currency})</span>
        <div className="chart-legend">
          <span><i style={{ background: '#10252b' }} />{baseLabel}</span>
          <span><i style={{ background: '#94be4f' }} />{growthLabel}</span>
          {hasReal && <span><i style={{ background: '#c97b32' }} />{realLabel || 'Real balance'}</span>}
        </div>
      </div>
      <svg viewBox={`0 0 ${w} ${h}`} className="svg-chart" role="img" aria-label="Growth stacked bar chart">
        {[1, 0.5, 0].map(frac => {
          const val = maxVal * frac;
          const y = yOf(val);
          return (
            <g key={frac}>
              <line x1={padL} y1={y} x2={w - padR} y2={y} stroke="#e7ede9" strokeDasharray={frac === 0 ? undefined : '3 3'} />
              <text x={padL - 8} y={y + 4} textAnchor="end" fontSize="9.5" fill="#7c8f89" fontFamily="'DM Mono', monospace">
                {compactNum(val)}
              </text>
            </g>
          );
        })}
        {points.map((p, i) => {
          const cx = padL + i * slotW + slotW / 2;
          const b = Math.max(0, p.base);
          const g = Math.max(0, p.growth);
          const by = yOf(b);
          const bh = Math.max(0, yOf(0) - by);
          const gy = yOf(b + g);
          const gh = Math.max(0, by - gy);
          return (
            <g key={p.label}>
              <rect x={cx - barW / 2} y={by} width={barW} height={bh} fill="#10252b">
                <title>{`${p.label} ${baseLabel}: ${fmt(b)} ${currency}`}</title>
              </rect>
              <rect x={cx - barW / 2} y={gy} width={barW} height={gh} rx="2" fill="#94be4f">
                <title>{`${p.label} ${growthLabel}: ${fmt(g)} ${currency}`}</title>
              </rect>
              {(i % labelEvery === 0 || i === points.length - 1) && (
                <text x={cx} y={h - 12} textAnchor="middle" fontSize="9.5" fill="#566b66" fontFamily="'DM Mono', monospace">
                  {p.label}
                </text>
              )}
            </g>
          );
        })}
        {hasReal && (
          <path d={realPath} fill="none" stroke="#c97b32" strokeWidth="2.2" strokeLinejoin="round" />
        )}
      </svg>
    </div>
  );
}

const PALETTE = ['#10252b', '#789846', '#2e6f73', '#b8d96e', '#c97b32', '#52736d', '#8c5347', '#6c8d9e'];

export function PortfolioWeightBar({
  positions,
  currency,
}: {
  positions: { ticker: string; market_value: number }[];
  currency: string;
}) {
  if (!positions || positions.length === 0) return null;
  const total = positions.reduce((acc, p) => acc + Math.max(0, p.market_value || 0), 0);
  if (total <= 0) return null;

  const sorted = [...positions]
    .map(p => ({
      ticker: p.ticker,
      value: Math.max(0, p.market_value || 0),
      weight: Math.max(0, p.market_value || 0) / total,
    }))
    .sort((a, b) => b.weight - a.weight);

  return (
    <div className="chart-card">
      <div className="chart-head">
        <span>Portfolio Allocation ({currency})</span>
        <span className="chart-sub">{fmt(total)} {currency} total</span>
      </div>
      <div className="weight-stack" role="img" aria-label="Portfolio weight stacked bar">
        {sorted.map((p, i) => (
          <div
            key={p.ticker}
            style={{ width: `${Math.max(1, p.weight * 100)}%`, background: PALETTE[i % PALETTE.length] }}
            title={`${p.ticker}: ${(p.weight * 100).toFixed(1)}% (${fmt(p.value)} ${currency})`}
          />
        ))}
      </div>
      <div className="weight-list">
        {sorted.map((p, i) => (
          <div className="weight-row" key={p.ticker}>
            <span className="weight-ticker">
              <i style={{ background: PALETTE[i % PALETTE.length] }} />
              {p.ticker}
            </span>
            <div className="weight-bar-bg">
              <div style={{ width: `${p.weight * 100}%`, background: PALETTE[i % PALETTE.length] }} />
            </div>
            <span className="weight-pct">{(p.weight * 100).toFixed(1)}%</span>
          </div>
        ))}
      </div>
    </div>
  );
}
