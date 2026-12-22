import React, { useState } from 'react';

type ApiFn = <T>(url: string, init?: RequestInit) => Promise<T>;

function fmt(n: number) {
  return Number(n || 0).toLocaleString(undefined, { maximumFractionDigits: 2 });
}

function parsePeers(raw: string, currency: string) {
  return raw
    .split(/[\s,;]+/)
    .filter(Boolean)
    .map((v, i) => ({ label: `Peer ${i + 1}`, currency, multiple: Number(v) }));
}

export function QuickTools({ api }: { api: ApiFn }) {
  const [tab, setTab] = useState<'multiples' | 'dividend' | 'pnl' | 'real_return' | 'compound'>('multiples');
  return (
    <section className="workspace tools-workspace">
      <div className="tool-tabs" role="tablist" aria-label="Quick tools">
        <button role="tab" aria-selected={tab === 'multiples'} className={tab === 'multiples' ? 'selected' : ''} onClick={() => setTab('multiples')}>
          Multiples (P/E · P/B · EV/EBITDA)
        </button>
        <button role="tab" aria-selected={tab === 'dividend'} className={tab === 'dividend' ? 'selected' : ''} onClick={() => setTab('dividend')}>
          Dividend income
        </button>
        <button role="tab" aria-selected={tab === 'pnl'} className={tab === 'pnl' ? 'selected' : ''} onClick={() => setTab('pnl')}>
          Portfolio P&amp;L
        </button>
        <button role="tab" aria-selected={tab === 'real_return'} className={tab === 'real_return' ? 'selected' : ''} onClick={() => setTab('real_return')}>
          Real return
        </button>
        <button role="tab" aria-selected={tab === 'compound'} className={tab === 'compound' ? 'selected' : ''} onClick={() => setTab('compound')}>
          Compound interest
        </button>
      </div>
      {tab === 'multiples' && <MultiplesTool api={api} />}
      {tab === 'dividend' && <DividendTool api={api} />}
      {tab === 'pnl' && <PnLTool api={api} />}
      {tab === 'real_return' && <RealReturnTool api={api} />}
      {tab === 'compound' && <CompoundTool api={api} />}
    </section>
  );
}

function MultiplesTool({ api }: { api: ApiFn }) {
  const [currency, setCurrency] = useState('TRY');
  const [ticker, setTicker] = useState('ACME');
  const [price, setPrice] = useState('100');
  const [eps, setEps] = useState('10');
  const [pePeers, setPePeers] = useState('12, 14, 16');
  const [bvps, setBvps] = useState('50');
  const [pbPeers, setPbPeers] = useState('2.2, 2.5');
  const [ebitda, setEbitda] = useState('20');
  const [netDebt, setNetDebt] = useState('10');
  const [evPeers, setEvPeers] = useState('7, 8, 9');
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState('');
  const [res, setRes] = useState<any>();

  async function run() {
    setBusy(true);
    setError('');
    setRes(undefined);
    try {
      const body: any = { currency, ticker };
      if (price.trim() !== '') body.current_price = Number(price);
      if (eps.trim() !== '') {
        body.eps = Number(eps);
        body.pe_peers = parsePeers(pePeers, currency);
      }
      if (bvps.trim() !== '') {
        body.bvps = Number(bvps);
        body.pb_peers = parsePeers(pbPeers, currency);
      }
      if (ebitda.trim() !== '') {
        body.ebitda_per_share = Number(ebitda);
        body.net_debt_per_share = Number(netDebt || 0);
        body.ev_ebitda_peers = parsePeers(evPeers, currency);
      }
      const data = await api<any>('/v1/valuations/multiples', { method: 'POST', body: JSON.stringify(body) });
      setRes(data);
    } catch (e: any) {
      setError(e.message);
    } finally {
      setBusy(false);
    }
  }

  return (
    <div>
      <h2>Simple multiples calculator</h2>
      <p>Compare P/E, P/B, and EV/EBITDA against peer or sector median multiples. Negative or zero denominators are marked not applicable.</p>
      <div className="risk-grid">
        <label>Ticker<input value={ticker} onChange={e => setTicker(e.target.value.toUpperCase())} /></label>
        <label>Currency<select className="tool-select" value={currency} onChange={e => setCurrency(e.target.value)}><option value="TRY">TRY</option><option value="USD">USD</option><option value="EUR">EUR</option></select></label>
        <label>Current price (optional)<input type="number" step="0.01" value={price} onChange={e => setPrice(e.target.value)} /></label>
        <label>Net debt / share (for EV/EBITDA)<input type="number" step="0.01" value={netDebt} onChange={e => setNetDebt(e.target.value)} /></label>
        <label>EPS (earnings / share)<input type="number" step="0.01" value={eps} onChange={e => setEps(e.target.value)} /></label>
        <label>Peer P/E multiples<input value={pePeers} onChange={e => setPePeers(e.target.value)} placeholder="e.g. 12, 14, 16" /></label>
        <label>BVPS (book value / share)<input type="number" step="0.01" value={bvps} onChange={e => setBvps(e.target.value)} /></label>
        <label>Peer P/B multiples<input value={pbPeers} onChange={e => setPbPeers(e.target.value)} placeholder="e.g. 2.0, 2.5" /></label>
        <label>EBITDA / share<input type="number" step="0.01" value={ebitda} onChange={e => setEbitda(e.target.value)} /></label>
        <label>Peer EV/EBITDA multiples<input value={evPeers} onChange={e => setEvPeers(e.target.value)} placeholder="e.g. 7, 8, 9" /></label>
      </div>
      <button className="primary risk-submit" disabled={busy} onClick={run}>{busy ? 'Calculating…' : 'Compare multiples'} <b>→</b></button>
      {error && <div className="error-box" role="alert"><p>{error}</p></div>}
      {res && (
        <div className="card">
          <h3>{res.ticker || 'Company'} · Multiples summary ({res.currency})</h3>
          <div className="table-scroll">
            <table>
              <thead>
                <tr><th>Multiple</th><th>Company</th><th>Peer median</th><th>Implied value</th><th>Diff vs. price</th><th>Status</th></tr>
              </thead>
              <tbody>
                {(res.rows || []).map((r: any) => (
                  <tr key={r.type}>
                    <td>{r.label}</td>
                    <td>{r.target_multiple != null ? `${r.target_multiple.toFixed(2)}x` : '—'}</td>
                    <td>{r.peer_median != null ? `${r.peer_median.toFixed(2)}x (${r.used_peer_count})` : '—'}</td>
                    <td>{r.implied_per_share != null ? `${fmt(r.implied_per_share)} ${res.currency}` : '—'}</td>
                    <td>{r.diff_pct != null ? `${r.diff_pct >= 0 ? '+' : ''}${(r.diff_pct * 100).toFixed(1)}%` : '—'}</td>
                    <td>{r.status === 'ok' ? (r.assessment || 'ok') : `Not applicable: ${r.reason}`}</td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        </div>
      )}
    </div>
  );
}

function DividendTool({ api }: { api: ApiFn }) {
  const [currency, setCurrency] = useState('TRY');
  const [shares, setShares] = useState('1000');
  const [price, setPrice] = useState('50');
  const [dps, setDps] = useState('2.5');
  const [growth, setGrowth] = useState('0.10');
  const [tax, setTax] = useState('0.10');
  const [years, setYears] = useState('5');
  const [reqReturn, setReqReturn] = useState('');
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState('');
  const [res, setRes] = useState<any>();

  async function run() {
    setBusy(true);
    setError('');
    setRes(undefined);
    try {
      const body: any = {
        currency,
        shares: Number(shares),
        current_price: Number(price),
        dividend_per_share: Number(dps),
        growth_rate: Number(growth),
        tax_rate: Number(tax || 0),
        years: Number(years || 5),
      };
      if (reqReturn.trim() !== '') body.required_return = Number(reqReturn);
      const data = await api<any>('/v1/valuations/dividend-income', { method: 'POST', body: JSON.stringify(body) });
      setRes(data);
    } catch (e: any) {
      setError(e.message);
    } finally {
      setBusy(false);
    }
  }

  return (
    <div>
      <h2>Dividend yield &amp; passive income</h2>
      <p>Project annual gross and net dividend payouts for your share count, with an optional Gordon DDM fair value.</p>
      <div className="risk-grid">
        <label>Currency<select className="tool-select" value={currency} onChange={e => setCurrency(e.target.value)}><option value="TRY">TRY</option><option value="USD">USD</option><option value="EUR">EUR</option></select></label>
        <label>Share count (lots)<input type="number" min="1" value={shares} onChange={e => setShares(e.target.value)} /></label>
        <label>Current price<input type="number" min="0.01" step="0.01" value={price} onChange={e => setPrice(e.target.value)} /></label>
        <label>Dividend / share (annual)<input type="number" min="0" step="0.01" value={dps} onChange={e => setDps(e.target.value)} /></label>
        <label>Dividend growth (decimal)<input type="number" step="0.01" value={growth} onChange={e => setGrowth(e.target.value)} /></label>
        <label>Withholding tax (decimal)<input type="number" min="0" max="0.99" step="0.01" value={tax} onChange={e => setTax(e.target.value)} /></label>
        <label>Years<input type="number" min="1" max="30" value={years} onChange={e => setYears(e.target.value)} /></label>
        <label>Required return for DDM (optional)<input type="number" step="0.01" placeholder="e.g. 0.15" value={reqReturn} onChange={e => setReqReturn(e.target.value)} /></label>
      </div>
      <button className="primary risk-submit" disabled={busy} onClick={run}>{busy ? 'Calculating…' : 'Calculate income'} <b>→</b></button>
      {error && <div className="error-box" role="alert"><p>{error}</p></div>}
      {res && (
        <div className="card">
          <div className="metrics">
            <div className="metric"><span>Dividend yield</span><strong>{(res.dividend_yield * 100).toFixed(2)}%</strong><small>Net {(res.net_dividend_yield * 100).toFixed(2)}%</small></div>
            <div className="metric"><span>Total gross ({res.schedule.length}y)</span><strong>{fmt(res.total_gross)}</strong><small>{res.currency}</small></div>
            <div className="metric"><span>Total net ({res.schedule.length}y)</span><strong>{fmt(res.total_net)}</strong><small>{res.ddm_per_share != null ? `DDM ${fmt(res.ddm_per_share)} ${res.currency}` : res.currency}</small></div>
          </div>
          {res.ddm_unavailable_reason && <div className="notice warning">DDM unavailable: {res.ddm_unavailable_reason}</div>}
          <div className="table-scroll">
            <table>
              <thead><tr><th>Year</th><th>DPS</th><th>Gross income</th><th>Net income</th><th>Cumulative net</th></tr></thead>
              <tbody>
                {(res.schedule || []).map((y: any) => (
                  <tr key={y.year}>
                    <td>{y.year}</td>
                    <td>{fmt(y.dividend_per_share)}</td>
                    <td>{fmt(y.gross_income)} {res.currency}</td>
                    <td>{fmt(y.net_income)} {res.currency}</td>
                    <td>{fmt(y.cumulative_net)} {res.currency}</td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        </div>
      )}
    </div>
  );
}

type LotRow = { ticker: string; quantity: string; buy_price: string; commission: string; current_price: string };

function PnLTool({ api }: { api: ApiFn }) {
  const [baseCurrency, setBaseCurrency] = useState('TRY');
  const [rows, setRows] = useState<LotRow[]>([
    { ticker: 'ACME', quantity: '10', buy_price: '100', commission: '0', current_price: '130' },
    { ticker: 'ACME', quantity: '10', buy_price: '120', commission: '0', current_price: '130' },
  ]);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState('');
  const [res, setRes] = useState<any>();

  function updateRow(i: number, field: keyof LotRow, value: string) {
    setRows(prev => prev.map((r, idx) => (idx === i ? { ...r, [field]: field === 'ticker' ? value.toUpperCase() : value } : r)));
  }

  async function run() {
    setBusy(true);
    setError('');
    setRes(undefined);
    try {
      const positions = rows.map(r => ({
        ticker: r.ticker,
        currency: baseCurrency,
        quantity: Number(r.quantity),
        buy_price: Number(r.buy_price),
        commission: Number(r.commission || 0),
        current_price: Number(r.current_price),
      }));
      const data = await api<any>('/v1/portfolio/pnl', {
        method: 'POST',
        body: JSON.stringify({ base_currency: baseCurrency, positions }),
      });
      setRes(data);
    } catch (e: any) {
      setError(e.message);
    } finally {
      setBusy(false);
    }
  }

  return (
    <div>
      <h2>Portfolio P&amp;L &amp; average cost</h2>
      <p>Add one or more buy entries per ticker to compute weighted-average cost, market value, net profit/loss, and concentration warnings. Duplicate tickers are merged automatically.</p>
      <div className="risk-grid">
        <label>Currency<select className="tool-select" value={baseCurrency} onChange={e => setBaseCurrency(e.target.value)}><option value="TRY">TRY</option><option value="USD">USD</option><option value="EUR">EUR</option></select></label>
      </div>
      <div className="table-scroll pnl-editor">
        <table>
          <thead><tr><th>Ticker</th><th>Qty</th><th>Buy price</th><th>Commission</th><th>Current price</th><th /></tr></thead>
          <tbody>
            {rows.map((r, i) => (
              <tr key={i}>
                <td><input value={r.ticker} onChange={e => updateRow(i, 'ticker', e.target.value)} /></td>
                <td><input type="number" min="0" step="any" value={r.quantity} onChange={e => updateRow(i, 'quantity', e.target.value)} /></td>
                <td><input type="number" min="0" step="any" value={r.buy_price} onChange={e => updateRow(i, 'buy_price', e.target.value)} /></td>
                <td><input type="number" min="0" step="any" value={r.commission} onChange={e => updateRow(i, 'commission', e.target.value)} /></td>
                <td><input type="number" min="0" step="any" value={r.current_price} onChange={e => updateRow(i, 'current_price', e.target.value)} /></td>
                <td><button type="button" className="row-del" onClick={() => setRows(prev => prev.filter((_, idx) => idx !== i))} disabled={rows.length === 1}>×</button></td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>
      <div className="tool-actions">
        <button type="button" className="secondary" onClick={() => setRows(prev => [...prev, { ticker: '', quantity: '1', buy_price: '0', commission: '0', current_price: '0' }])}>+ Add row</button>
        <button type="button" className="primary risk-submit" disabled={busy} onClick={run}>{busy ? 'Calculating…' : 'Calculate P&L'} <b>→</b></button>
      </div>
      {error && <div className="error-box" role="alert"><p>{error}</p></div>}
      {res && (
        <div className="card">
          {res.concentration && (
            <div className={`mos-banner mos-${res.concentration.status === 'ok' ? 'undervalued' : res.concentration.status === 'warn' ? 'fair' : 'overvalued'}`}>
              <div>
                <strong>
                  {res.concentration.status === 'ok'
                    ? 'Balanced concentration'
                    : res.concentration.status === 'warn'
                    ? 'Concentration warning'
                    : 'High single-stock risk'}
                </strong>
                <span>
                  Top holding: {res.concentration.top_ticker} ({(res.concentration.max_weight * 100).toFixed(1)}%)
                  {res.concentration.position_count > 1 ? ` · Top 3: ${(res.concentration.top3_weight * 100).toFixed(1)}%` : ''}
                </span>
                {(res.concentration.warnings || []).map((w: string, idx: number) => (
                  <span key={idx}>{w}</span>
                ))}
              </div>
              <b>-{(res.concentration.impact_20pct_drop * 100).toFixed(1)}% on -20% drop</b>
            </div>
          )}
          <div className="metrics">
            <div className="metric"><span>Total cost</span><strong>{fmt(res.total_cost)}</strong><small>{res.base_currency}</small></div>
            <div className="metric"><span>Market value</span><strong>{fmt(res.total_market_value)}</strong><small>{res.base_currency}</small></div>
            <div className="metric"><span>Net P&amp;L</span><strong>{res.total_pnl >= 0 ? '+' : ''}{fmt(res.total_pnl)}</strong><small>{res.total_pnl_pct != null ? `${res.total_pnl_pct >= 0 ? '+' : ''}${(res.total_pnl_pct * 100).toFixed(2)}%` : '—'}</small></div>
          </div>
          <div className="table-scroll">
            <table>
              <thead><tr><th>Ticker</th><th>Lots</th><th>Qty</th><th>Avg cost</th><th>Total cost</th><th>Value</th><th>P&amp;L</th><th>P&amp;L %</th></tr></thead>
              <tbody>
                {(res.positions || []).map((p: any) => (
                  <tr key={p.ticker}>
                    <td>{p.ticker}</td>
                    <td>{p.lot_count}</td>
                    <td>{fmt(p.quantity)}</td>
                    <td>{fmt(p.average_cost)}</td>
                    <td>{fmt(p.total_cost)}</td>
                    <td>{fmt(p.market_value)}</td>
                    <td>{p.pnl >= 0 ? '+' : ''}{fmt(p.pnl)}</td>
                    <td>{p.pnl_pct != null ? `${p.pnl_pct >= 0 ? '+' : ''}${(p.pnl_pct * 100).toFixed(2)}%` : '—'}</td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        </div>
      )}
    </div>
  );
}

function RealReturnTool({ api }: { api: ApiFn }) {
  const [nominal, setNominal] = useState('0.40');
  const [inflation, setInflation] = useState('0.45');
  const [usd, setUsd] = useState('0.30');
  const [gold, setGold] = useState('0.50');
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState('');
  const [res, setRes] = useState<any>();

  async function run() {
    setBusy(true);
    setError('');
    setRes(undefined);
    try {
      const benchmarks: { label: string; rate: number }[] = [];
      if (inflation.trim() !== '') benchmarks.push({ label: 'Inflation', rate: Number(inflation) });
      if (usd.trim() !== '') benchmarks.push({ label: 'USD / FX', rate: Number(usd) });
      if (gold.trim() !== '') benchmarks.push({ label: 'Gold', rate: Number(gold) });
      const data = await api<any>('/v1/tools/real-return', {
        method: 'POST',
        body: JSON.stringify({ nominal_return: Number(nominal), benchmarks }),
      });
      setRes(data);
    } catch (e: any) {
      setError(e.message);
    } finally {
      setBusy(false);
    }
  }

  return (
    <div>
      <h2>Real return calculator</h2>
      <p>Check whether your nominal return actually beat inflation, FX, or gold using the Fisher equation. Enter decimal rates (0.40 = 40%).</p>
      <div className="risk-grid">
        <label>Your nominal return<input type="number" step="0.01" value={nominal} onChange={e => setNominal(e.target.value)} /></label>
        <label>Inflation rate (optional)<input type="number" step="0.01" value={inflation} onChange={e => setInflation(e.target.value)} /></label>
        <label>USD / FX change (optional)<input type="number" step="0.01" value={usd} onChange={e => setUsd(e.target.value)} /></label>
        <label>Gold return (optional)<input type="number" step="0.01" value={gold} onChange={e => setGold(e.target.value)} /></label>
      </div>
      <button className="primary risk-submit" disabled={busy} onClick={run}>{busy ? 'Calculating…' : 'Calculate real return'} <b>→</b></button>
      {error && <div className="error-box" role="alert"><p>{error}</p></div>}
      {res && (
        <div className="card">
          <h3>Real return vs. benchmarks (nominal {(res.nominal_return * 100).toFixed(2)}%)</h3>
          <div className="table-scroll">
            <table>
              <thead><tr><th>Benchmark</th><th>Benchmark %</th><th>Real return</th><th>Purchasing power</th><th>Result</th></tr></thead>
              <tbody>
                {(res.results || []).map((item: any) => (
                  <tr key={item.label}>
                    <td>{item.label}</td>
                    <td>{(item.benchmark_rate * 100).toFixed(2)}%</td>
                    <td>{item.real_return >= 0 ? '+' : ''}{(item.real_return * 100).toFixed(2)}%</td>
                    <td>{item.purchasing_power_index.toFixed(3)}x</td>
                    <td>{item.status === 'gain' ? 'Real gain' : item.status === 'loss' ? 'Real loss' : 'Flat'}</td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        </div>
      )}
    </div>
  );
}

function CompoundTool({ api }: { api: ApiFn }) {
  const [currency, setCurrency] = useState('TRY');
  const [initial, setInitial] = useState('10000');
  const [monthly, setMonthly] = useState('2500');
  const [annualReturn, setAnnualReturn] = useState('0.20');
  const [years, setYears] = useState('10');
  const [inflation, setInflation] = useState('');
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState('');
  const [res, setRes] = useState<any>();

  async function run() {
    setBusy(true);
    setError('');
    setRes(undefined);
    try {
      const body: any = {
        currency,
        initial_amount: Number(initial),
        monthly_contribution: Number(monthly),
        annual_return: Number(annualReturn),
        years: Number(years),
      };
      if (inflation.trim() !== '') body.inflation_rate = Number(inflation);
      const data = await api<any>('/v1/tools/compound-interest', { method: 'POST', body: JSON.stringify(body) });
      setRes(data);
    } catch (e: any) {
      setError(e.message);
    } finally {
      setBusy(false);
    }
  }

  return (
    <div>
      <h2>Compound interest &amp; savings calculator</h2>
      <p>Project monthly-compounded portfolio growth over time, with an optional inflation adjustment for today's purchasing power.</p>
      <div className="risk-grid">
        <label>Currency<select className="tool-select" value={currency} onChange={e => setCurrency(e.target.value)}><option value="TRY">TRY</option><option value="USD">USD</option><option value="EUR">EUR</option></select></label>
        <label>Initial amount<input type="number" min="0" step="100" value={initial} onChange={e => setInitial(e.target.value)} /></label>
        <label>Monthly contribution<input type="number" min="0" step="100" value={monthly} onChange={e => setMonthly(e.target.value)} /></label>
        <label>Expected annual return (decimal)<input type="number" step="0.01" value={annualReturn} onChange={e => setAnnualReturn(e.target.value)} /></label>
        <label>Years<input type="number" min="1" max="100" value={years} onChange={e => setYears(e.target.value)} /></label>
        <label>Inflation rate (optional, decimal)<input type="number" step="0.01" placeholder="e.g. 0.15" value={inflation} onChange={e => setInflation(e.target.value)} /></label>
      </div>
      <button className="primary risk-submit" disabled={busy} onClick={run}>{busy ? 'Calculating…' : 'Project growth'} <b>→</b></button>
      {error && <div className="error-box" role="alert"><p>{error}</p></div>}
      {res && (
        <div className="card">
          <div className="metrics">
            <div className="metric"><span>Total contributed</span><strong>{fmt(res.total_contributed)}</strong><small>{res.currency}</small></div>
            <div className="metric"><span>Total earnings</span><strong>{fmt(res.total_earnings)}</strong><small>{res.currency}</small></div>
            <div className="metric"><span>Final balance</span><strong>{fmt(res.final_balance)}</strong><small>{res.final_real_balance != null ? `Real ${fmt(res.final_real_balance)} ${res.currency}` : res.currency}</small></div>
          </div>
          <div className="table-scroll">
            <table>
              <thead>
                <tr>
                  <th>Year</th>
                  <th>Contributed</th>
                  <th>Earnings</th>
                  <th>Balance</th>
                  {res.final_real_balance != null && <th>Real balance</th>}
                </tr>
              </thead>
              <tbody>
                {(res.schedule || []).map((y: any) => (
                  <tr key={y.year}>
                    <td>{y.year}</td>
                    <td>{fmt(y.total_contributed)}</td>
                    <td>{fmt(y.earnings)}</td>
                    <td>{fmt(y.balance)} {res.currency}</td>
                    {res.final_real_balance != null && <td>{fmt(y.real_balance)} {res.currency}</td>}
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        </div>
      )}
    </div>
  );
}
