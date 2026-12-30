/**
 * Copyright 2026 doguhanniltextra
 * SPDX-License-Identifier: Apache-2.0
 */

import React, { useEffect, useRef, useState } from 'react';
import { createRoot } from 'react-dom/client';
import './style.css';
import { QuickTools } from './QuickTools';
import {
  DataTable,
  DcfBarChart,
  downloadBlob,
  ExportBar,
  fmt,
  pctBadge,
  ValuationRangeBar,
} from './Charts';

type Page = 'valuation' | 'risk' | 'data' | 'tools';

type Section = {
  id: string;
  title: string;
  available: boolean;
  unavailable_reason?: string;
  note?: string;
  metrics?: { label: string; value: string; unit?: string; currency?: string }[];
  table?: { columns: string[]; rows: string[][] };
  bars?: { label: string; low: number; mid: number; high: number; unit?: string }[];
};

type Report = {
  schema_version: string;
  metadata: {
    title: string;
    run_id?: string;
    ticker?: string;
    generated_at: string;
    software_version: string;
    config_hash?: string;
    seed?: number;
    workers?: number;
  };
  executive_summary: Section;
  football_field: Section;
  dcf_breakdown: Section;
  sensitivity: Section;
  monte_carlo: Section;
  risk_dashboard: Section;
  backtest: Section;
  assumptions?: { name: string; value: string; unit?: string; source?: string }[];
  trace?: { name: string; formula: string; value: number; unit?: string }[];
  warnings?: { severity: string; code: string; message: string }[];
  limitations?: string[];
};

type ApiErr = {
  error?: {
    code?: string;
    message?: string;
    request_id?: string;
    retryable?: boolean;
    details?: { field: string; message: string }[];
  };
};

type RunSummary = {
  run_id: string;
  status: string;
  created_at: string;
  updated_at: string;
  owner_id?: string;
  ticker?: string;
  title?: string;
  per_share?: number;
  currency?: string;
  error?: string;
};

type SensitivityCell = {
  x: number;
  y: number;
  status: string;
  per_share?: number;
  error?: string;
};

type SensitivityGridResult = {
  x_name: string;
  y_name: string;
  x_values: number[];
  y_values: number[];
  cells: SensitivityCell[][];
};

type DcfDraft = {
  ticker: string;
  baseRevenue: string;
  discount: string;
  growth: string;
  terminalGrowth: string;
  margin: string;
  taxRate: string;
  daRatio: string;
  capexRatio: string;
  nwcRatio: string;
  shares: string;
  currentPrice: string;
  debt: string;
  cash: string;
  minority: string;
  preferred: string;
  currency: string;
};

type RiskDraft = {
  riskReturns: string;
  riskConfidence: string;
  riskHorizon: string;
  riskValue: string;
  riskMethod: string;
  simulations: string;
  seed: string;
  stressTicker: string;
  stressWeight: string;
  stressSensitivity: string;
  targetLoss: string;
};

const DCF_DRAFT_KEY = 'equilens.dcf.draft.v1';
const RISK_DRAFT_KEY = 'equilens.risk.draft.v1';

const DEFAULT_DCF: DcfDraft = {
  ticker: 'ACME',
  baseRevenue: '100000000',
  discount: '0.1',
  growth: '0.04',
  terminalGrowth: '0.025',
  margin: '0.15',
  taxRate: '0.21',
  daRatio: '0.05',
  capexRatio: '0.04',
  nwcRatio: '0.1',
  shares: '10000000',
  currentPrice: '',
  debt: '0',
  cash: '0',
  minority: '0',
  preferred: '0',
  currency: 'USD',
};

const DEFAULT_RISK: RiskDraft = {
  riskReturns: '-0.012, 0.008, -0.004, 0.015, -0.009, 0.006, -0.003, 0.011',
  riskConfidence: '0.95',
  riskHorizon: '10',
  riskValue: '1000000',
  riskMethod: 'historical',
  simulations: '10000',
  seed: '42',
  stressTicker: 'ACME',
  stressWeight: '1',
  stressSensitivity: '0.2',
  targetLoss: '0.2',
};

function loadDraft<T extends Record<string, string>>(key: string, fallback: T): T {
  try {
    const raw = localStorage.getItem(key);
    if (!raw) return fallback;
    const parsed = JSON.parse(raw);
    if (parsed && typeof parsed === 'object') {
      return { ...fallback, ...parsed };
    }
  } catch {
    // Ignore storage errors
  }
  return fallback;
}

function pageFromPath(pathname: string): Page {
  if (pathname === '/risk') return 'risk';
  if (pathname === '/data') return 'data';
  if (pathname === '/tools') return 'tools';
  return 'valuation';
}

let accessToken: string | undefined;
let apiKey: string | undefined;

function authHeaders(): Record<string, string> {
  return {
    ...(accessToken ? { Authorization: `Bearer ${accessToken}` } : {}),
    ...(apiKey ? { 'X-API-Key': apiKey } : {}),
  };
}

async function api<T>(url: string, init?: RequestInit): Promise<T> {
  const r = await fetch(url, {
    ...init,
    headers: {
      'Content-Type': 'application/json',
      ...authHeaders(),
      ...(init?.headers || {}),
    },
  });
  if (r.status === 401) {
    accessToken = undefined;
    apiKey = undefined;
    window.dispatchEvent(new Event('equilens-auth-required'));
  }
  if (!r.ok) {
    const e = await r.json().catch(() => ({} as ApiErr));
    throw Object.assign(new Error(e.error?.message || `HTTP ${r.status}`), {
      status: r.status,
      body: e,
    });
  }
  return r.json();
}

let pkceVerifier = '';
let pkceState = '';

function base64url(bytes: Uint8Array): string {
  return btoa(String.fromCharCode(...bytes))
    .replace(/\+/g, '-')
    .replace(/\//g, '_')
    .replace(/=+$/, '');
}

async function sha256(text: string): Promise<string> {
  return base64url(
    new Uint8Array(await crypto.subtle.digest('SHA-256', new TextEncoder().encode(text))),
  );
}

function PctLabel({ label, value }: { label: string; value: string }) {
  const pct = pctBadge(value);
  return (
    <span className="label-row">
      <span>{label}</span>
      {pct && <span className="pct-badge">{pct}</span>}
    </span>
  );
}

function buildDcfPayloadInputs(v: DcfDraft) {
  const priceTrim = v.currentPrice.trim();
  return {
    config: {
      forecast_years: 5,
      fade_years: 5,
      drivers: {
        revenue_growth: { constant: Number(v.growth) },
        ebit_margin: { constant: Number(v.margin) },
        capex_to_sales: { constant: Number(v.capexRatio) },
        nwc_to_sales: { constant: Number(v.nwcRatio) },
        da_to_sales: { constant: Number(v.daRatio) },
      },
      terminal: { method: 'gordon', growth: Number(v.terminalGrowth) },
    },
    cash_flow: 'fcff',
    currency: v.currency,
    base_revenue: Number(v.baseRevenue),
    tax_rate: Number(v.taxRate),
    discount_rate: Number(v.discount),
    debt: Number(v.debt),
    cash: Number(v.cash),
    minority_interest: Number(v.minority),
    preferred_equity: Number(v.preferred),
    diluted_shares: Number(v.shares),
    ...(priceTrim !== '' ? { current_price: Number(priceTrim) } : {}),
  };
}

function App() {
  const dcfInit = useRef(loadDraft(DCF_DRAFT_KEY, DEFAULT_DCF)).current;
  const riskInit = useRef(loadDraft(RISK_DRAFT_KEY, DEFAULT_RISK)).current;

  const [page, setPage] = useState<Page>(() => pageFromPath(location.pathname));

  // DCF form state
  const [ticker, setTicker] = useState(dcfInit.ticker);
  const [baseRevenue, setRevenue] = useState(dcfInit.baseRevenue);
  const [discount, setDiscount] = useState(dcfInit.discount);
  const [growth, setGrowth] = useState(dcfInit.growth);
  const [terminalGrowth, setTerminalGrowth] = useState(dcfInit.terminalGrowth);
  const [margin, setMargin] = useState(dcfInit.margin);
  const [taxRate, setTaxRate] = useState(dcfInit.taxRate);
  const [daRatio, setDaRatio] = useState(dcfInit.daRatio);
  const [capexRatio, setCapexRatio] = useState(dcfInit.capexRatio);
  const [nwcRatio, setNwcRatio] = useState(dcfInit.nwcRatio);
  const [shares, setShares] = useState(dcfInit.shares);
  const [currentPrice, setCurrentPrice] = useState(dcfInit.currentPrice);
  const [debt, setDebt] = useState(dcfInit.debt);
  const [cash, setCash] = useState(dcfInit.cash);
  const [minority, setMinority] = useState(dcfInit.minority);
  const [preferred, setPreferred] = useState(dcfInit.preferred);
  const [currency, setCurrency] = useState(dcfInit.currency);

  const [busy, setBusy] = useState(false);
  const [status, setStatus] = useState<'empty' | 'loading' | 'error' | 'pending' | 'failed' | 'cancelled' | 'done'>('empty');
  const [error, setError] = useState('');
  const [result, setResult] = useState<any>();
  const [report, setReport] = useState<Report>();
  const [runId, setRunId] = useState('');
  const [lastDcfInputs, setLastDcfInputs] = useState<any>();

  // Run history drawer & comparison state
  const [historyOpen, setHistoryOpen] = useState(false);
  const [runs, setRuns] = useState<RunSummary[]>([]);
  const [runsBusy, setRunsBusy] = useState(false);
  const [selectedRunIds, setSelectedRunIds] = useState<string[]>([]);
  const [compareDetails, setCompareDetails] = useState<any[]>([]);
  const [compareBusy, setCompareBusy] = useState(false);

  // Risk state
  const [riskReturns, setRiskReturns] = useState(riskInit.riskReturns);
  const [riskConfidence, setRiskConfidence] = useState(riskInit.riskConfidence);
  const [riskHorizon, setRiskHorizon] = useState(riskInit.riskHorizon);
  const [riskValue, setRiskValue] = useState(riskInit.riskValue);
  const [riskResult, setRiskResult] = useState<any>();
  const [riskMethod, setRiskMethod] = useState(riskInit.riskMethod);
  const [simulations, setSimulations] = useState(riskInit.simulations);
  const [seed, setSeed] = useState(riskInit.seed);
  const [stressTicker, setStressTicker] = useState(riskInit.stressTicker);
  const [stressWeight, setStressWeight] = useState(riskInit.stressWeight);
  const [stressSensitivity, setStressSensitivity] = useState(riskInit.stressSensitivity);
  const [targetLoss, setTargetLoss] = useState(riskInit.targetLoss);
  const [stressResult, setStressResult] = useState<any>();
  const [lastStressReq, setLastStressReq] = useState<{ ticker: string; weight: number; sensitivity: number; targetLoss: number }>();

  // Import data state
  const [file, setFile] = useState<File>();
  const [importKind, setImportKind] = useState<'prices' | 'fundamentals'>('prices');
  const [importTicker, setImportTicker] = useState('ACME');
  const [imported, setImported] = useState<any[]>([]);
  const [uploaded, setUploaded] = useState<any>();
  const [selectedDataset, setSelectedDataset] = useState('');

  // Auth state
  const [uiAuth, setUiAuth] = useState<{ auth_mode: string; issuer_url?: string; client_id?: string }>();
  const [signedIn, setSignedIn] = useState(false);
  const [authError, setAuthError] = useState('');
  const [identity, setIdentity] = useState<{ subject: string; org_id: string; role: string; auth_method: string }>();
  const [keyInput, setKeyInput] = useState('');

  const navigate = (next: Page) => {
    setPage(next);
    if (location.pathname !== `/${next}`) {
      history.pushState({}, '', `/${next}`);
    }
  };

  // Persist DCF draft
  useEffect(() => {
    try {
      const draft: DcfDraft = {
        ticker,
        baseRevenue,
        discount,
        growth,
        terminalGrowth,
        margin,
        taxRate,
        daRatio,
        capexRatio,
        nwcRatio,
        shares,
        currentPrice,
        debt,
        cash,
        minority,
        preferred,
        currency,
      };
      localStorage.setItem(DCF_DRAFT_KEY, JSON.stringify(draft));
    } catch {
      // Ignore storage errors
    }
  }, [
    ticker,
    baseRevenue,
    discount,
    growth,
    terminalGrowth,
    margin,
    taxRate,
    daRatio,
    capexRatio,
    nwcRatio,
    shares,
    currentPrice,
    debt,
    cash,
    minority,
    preferred,
    currency,
  ]);

  // Persist Risk draft
  useEffect(() => {
    try {
      const draft: RiskDraft = {
        riskReturns,
        riskConfidence,
        riskHorizon,
        riskValue,
        riskMethod,
        simulations,
        seed,
        stressTicker,
        stressWeight,
        stressSensitivity,
        targetLoss,
      };
      localStorage.setItem(RISK_DRAFT_KEY, JSON.stringify(draft));
    } catch {
      // Ignore storage errors
    }
  }, [
    riskReturns,
    riskConfidence,
    riskHorizon,
    riskValue,
    riskMethod,
    simulations,
    seed,
    stressTicker,
    stressWeight,
    stressSensitivity,
    targetLoss,
  ]);

  // Browser history popstate & keyboard shortcuts (1-4 views, Ctrl/Cmd+Enter submit)
  useEffect(() => {
    const onPopState = () => setPage(pageFromPath(location.pathname));
    const onKeyDown = (e: KeyboardEvent) => {
      const el = document.activeElement as HTMLElement | null;
      const inField =
        !!el &&
        (el.tagName === 'INPUT' ||
          el.tagName === 'TEXTAREA' ||
          el.tagName === 'SELECT' ||
          el.isContentEditable);

      if ((e.ctrlKey || e.metaKey) && e.key === 'Enter') {
        const form = el?.closest('form') || document.querySelector('main form');
        if (form instanceof HTMLFormElement) {
          e.preventDefault();
          form.requestSubmit();
        }
        return;
      }

      if (inField || e.ctrlKey || e.metaKey || e.altKey) return;
      if (e.key === '1') navigate('valuation');
      else if (e.key === '2') navigate('risk');
      else if (e.key === '3') navigate('data');
      else if (e.key === '4') navigate('tools');
    };
    window.addEventListener('popstate', onPopState);
    window.addEventListener('keydown', onKeyDown);
    return () => {
      window.removeEventListener('popstate', onPopState);
      window.removeEventListener('keydown', onKeyDown);
    };
  }, []);

  // Auth config & OIDC message handler
  useEffect(() => {
    fetch('/ui-config')
      .then(r => r.json())
      .then(c => setUiAuth(c))
      .catch(() => setUiAuth({ auth_mode: 'none' }));

    const onAuth = () => {
      setSignedIn(false);
      setIdentity(undefined);
    };

    const onMessage = async (e: MessageEvent) => {
      if (e.origin !== location.origin || e.data?.type !== 'equilens-oidc-code' || e.data.state !== pkceState) {
        return;
      }
      try {
        const cfg = uiAuth;
        if (!cfg?.issuer_url || !cfg.client_id) {
          throw new Error('OIDC configuration could not be loaded.');
        }
        const issuer = cfg.issuer_url.replace(/\/$/, '');
        const discovery = await fetch(`${issuer}/.well-known/openid-configuration`).then(r => r.json());
        const body = new URLSearchParams({
          grant_type: 'authorization_code',
          client_id: cfg.client_id,
          code: e.data.code,
          redirect_uri: `${location.origin}/auth/callback`,
          code_verifier: pkceVerifier,
        });
        const token = await fetch(discovery.token_endpoint, {
          method: 'POST',
          headers: { 'Content-Type': 'application/x-www-form-urlencoded' },
          body,
        }).then(async r => {
          if (!r.ok) throw new Error('OIDC token exchange failed.');
          return r.json();
        });
        if (!token.access_token) throw new Error('No access token returned by OIDC provider.');
        accessToken = token.access_token;
        setSignedIn(true);
        setAuthError('');
        pkceVerifier = '';
        pkceState = '';
      } catch (err: any) {
        setAuthError(err.message);
      }
    };

    window.addEventListener('equilens-auth-required', onAuth);
    window.addEventListener('message', onMessage);

    if (location.pathname === '/auth/callback') {
      const params = new URLSearchParams(location.search);
      window.opener?.postMessage(
        { type: 'equilens-oidc-code', code: params.get('code'), state: params.get('state') },
        location.origin,
      );
      window.close();
    }

    return () => {
      window.removeEventListener('equilens-auth-required', onAuth);
      window.removeEventListener('message', onMessage);
    };
  }, [uiAuth]);

  // Initial identity & imports load
  useEffect(() => {
    if (!uiAuth || (uiAuth.auth_mode === 'oidc' && !signedIn) || (uiAuth.auth_mode === 'api_key' && !signedIn)) {
      return;
    }
    api<{ subject: string; org_id: string; role: string; auth_method: string }>('/v1/me')
      .then(setIdentity)
      .catch(e => setError(e.message));
    api<{ datasets: any[] }>('/v1/imports')
      .then(data => {
        setImported(data.datasets || []);
        if (!selectedDataset) {
          const first = (data.datasets || []).find((d: any) => d.kind === 'prices');
          if (first) setSelectedDataset(first.id);
        }
      })
      .catch(e => setError(e.message));
  }, [uiAuth, signedIn]);

  async function refreshRuns() {
    setRunsBusy(true);
    try {
      const data = await api<{ runs: RunSummary[] }>('/v1/runs');
      const list = data.runs || [];
      setRuns(list);
    } catch (e: any) {
      setError(e.message);
    } finally {
      setRunsBusy(false);
    }
  }

  useEffect(() => {
    if (historyOpen) {
      void refreshRuns();
    }
  }, [historyOpen]);

  async function loadRunById(id: string) {
    setBusy(true);
    setError('');
    setStatus('loading');
    try {
      const run = await api<any>(`/v1/runs/${encodeURIComponent(id)}`);
      setRunId(run.run_id || id);
      if (run.status === 'succeeded' && run.result && run.report) {
        setResult(run.result);
        setReport(run.report);
        setLastDcfInputs(undefined);
        setStatus('done');
        navigate('valuation');
        setHistoryOpen(false);
      } else if (run.status === 'pending' || run.status === 'running') {
        setStatus('pending');
        navigate('valuation');
        setHistoryOpen(false);
      } else if (run.status === 'cancelled') {
        setStatus('cancelled');
      } else {
        setError(run.error || `Run status: ${run.status}`);
        setStatus('failed');
      }
    } catch (e: any) {
      setError(e.message);
      setStatus('error');
    } finally {
      setBusy(false);
    }
  }

  async function cancelSpecificRun(id: string) {
    try {
      await api(`/v1/runs/${encodeURIComponent(id)}`, { method: 'DELETE' });
      if (id === runId) {
        setStatus('cancelled');
        setBusy(false);
      }
      await refreshRuns();
    } catch (e: any) {
      setError(e.message);
    }
  }

  function toggleSelectRun(id: string) {
    setSelectedRunIds(prev => {
      if (prev.includes(id)) return prev.filter(x => x !== id);
      if (prev.length >= 3) return [...prev.slice(1), id];
      return [...prev, id];
    });
  }

  async function compareSelectedRuns() {
    if (selectedRunIds.length < 2) return;
    setCompareBusy(true);
    try {
      const details = await Promise.all(
        selectedRunIds.map(id => api<any>(`/v1/runs/${encodeURIComponent(id)}`)),
      );
      setCompareDetails(details);
    } catch (e: any) {
      setError(e.message);
    } finally {
      setCompareBusy(false);
    }
  }

  function signOut() {
    accessToken = undefined;
    apiKey = undefined;
    setSignedIn(false);
    setIdentity(undefined);
    setKeyInput('');
    setRuns([]);
    setResult(undefined);
    setReport(undefined);
    setStatus('empty');
  }

  async function startLogin() {
    if (!uiAuth?.issuer_url || !uiAuth.client_id) return;
    const popup = window.open('about:blank', 'equilens-login', 'width=520,height=700');
    if (!popup) {
      setAuthError('Could not open sign-in popup. Please allow pop-ups.');
      return;
    }
    try {
      pkceVerifier = base64url(crypto.getRandomValues(new Uint8Array(32)));
      pkceState = base64url(crypto.getRandomValues(new Uint8Array(24)));
      const issuer = uiAuth.issuer_url.replace(/\/$/, '');
      const discovery = await fetch(`${issuer}/.well-known/openid-configuration`).then(r => r.json());
      const url = new URL(discovery.authorization_endpoint);
      url.search = new URLSearchParams({
        response_type: 'code',
        client_id: uiAuth.client_id,
        redirect_uri: `${location.origin}/auth/callback`,
        scope: 'openid profile',
        state: pkceState,
        code_challenge: await sha256(pkceVerifier),
        code_challenge_method: 'S256',
      }).toString();
      popup.location.href = url.toString();
    } catch (err: any) {
      popup.close();
      setAuthError(err.message);
    }
  }

  const waccWarning = Number(discount) <= Number(terminalGrowth);
  const priceTrim = currentPrice.trim();
  const priceInvalid = priceTrim !== '' && (!Number.isFinite(Number(priceTrim)) || Number(priceTrim) <= 0);

  function resetDcfDefaults() {
    setTicker(DEFAULT_DCF.ticker);
    setRevenue(DEFAULT_DCF.baseRevenue);
    setDiscount(DEFAULT_DCF.discount);
    setGrowth(DEFAULT_DCF.growth);
    setTerminalGrowth(DEFAULT_DCF.terminalGrowth);
    setMargin(DEFAULT_DCF.margin);
    setTaxRate(DEFAULT_DCF.taxRate);
    setDaRatio(DEFAULT_DCF.daRatio);
    setCapexRatio(DEFAULT_DCF.capexRatio);
    setNwcRatio(DEFAULT_DCF.nwcRatio);
    setShares(DEFAULT_DCF.shares);
    setCurrentPrice(DEFAULT_DCF.currentPrice);
    setDebt(DEFAULT_DCF.debt);
    setCash(DEFAULT_DCF.cash);
    setMinority(DEFAULT_DCF.minority);
    setPreferred(DEFAULT_DCF.preferred);
    setCurrency(DEFAULT_DCF.currency);
    try {
      localStorage.removeItem(DCF_DRAFT_KEY);
    } catch {
      // Ignore
    }
  }

  function resetRiskDefaults() {
    setRiskReturns(DEFAULT_RISK.riskReturns);
    setRiskConfidence(DEFAULT_RISK.riskConfidence);
    setRiskHorizon(DEFAULT_RISK.riskHorizon);
    setRiskValue(DEFAULT_RISK.riskValue);
    setRiskMethod(DEFAULT_RISK.riskMethod);
    setSimulations(DEFAULT_RISK.simulations);
    setSeed(DEFAULT_RISK.seed);
    setStressTicker(DEFAULT_RISK.stressTicker);
    setStressWeight(DEFAULT_RISK.stressWeight);
    setStressSensitivity(DEFAULT_RISK.stressSensitivity);
    setTargetLoss(DEFAULT_RISK.targetLoss);
    try {
      localStorage.removeItem(RISK_DRAFT_KEY);
    } catch {
      // Ignore
    }
  }

  async function calculate(overrides?: Partial<DcfDraft>) {
    const merged: DcfDraft = {
      ticker,
      baseRevenue,
      discount,
      growth,
      terminalGrowth,
      margin,
      taxRate,
      daRatio,
      capexRatio,
      nwcRatio,
      shares,
      currentPrice,
      debt,
      cash,
      minority,
      preferred,
      currency,
      ...overrides,
    };
    const inputsPayload = buildDcfPayloadInputs(merged);
    setBusy(true);
    setStatus('loading');
    setError('');
    setResult(undefined);
    setReport(undefined);
    try {
      const data = await api<any>('/v1/valuations', {
        method: 'POST',
        body: JSON.stringify({ ticker: merged.ticker, async: true, inputs: inputsPayload }),
      });
      setLastDcfInputs(inputsPayload);
      if (data.status === 'pending' || data.status === 'running') {
        setRunId(data.run_id);
        setStatus('pending');
        for (;;) {
          await new Promise(r => setTimeout(r, 1000));
          const run = await api<any>(`/v1/runs/${encodeURIComponent(data.run_id)}`);
          if (run.status === 'succeeded') {
            setResult(run.result);
            setReport(run.report);
            setStatus('done');
            if (historyOpen) void refreshRuns();
            break;
          }
          if (run.status === 'failed') {
            setError(run.error || 'Run failed');
            setStatus('failed');
            break;
          }
          if (run.status === 'cancelled') {
            setStatus('cancelled');
            break;
          }
        }
      } else {
        setResult(data.result);
        setReport(data.report);
        setStatus('done');
        if (historyOpen) void refreshRuns();
      }
    } catch (e: any) {
      setError(e.message);
      setStatus('error');
    } finally {
      setBusy(false);
    }
  }

  async function cancelRun() {
    if (!runId) return;
    try {
      await api(`/v1/runs/${encodeURIComponent(runId)}`, { method: 'DELETE' });
      setStatus('cancelled');
    } catch (e: any) {
      setError(e.message);
      setStatus('error');
    } finally {
      setBusy(false);
    }
  }

  async function calculateRisk() {
    setBusy(true);
    setStatus('loading');
    setError('');
    setRiskResult(undefined);
    try {
      const returns = riskReturns
        .split(/[\s,;]+/)
        .filter(Boolean)
        .map(Number);
      if (returns.some(x => !Number.isFinite(x))) {
        throw new Error('Returns must contain only numeric values.');
      }
      if (riskMethod === 'historical') {
        const data = await api<any>('/v1/risk/dashboard', {
          method: 'POST',
          body: JSON.stringify({
            method: 'historical',
            ...(selectedDataset ? { dataset_id: selectedDataset } : { returns }),
            confidence_level: Number(riskConfidence),
            horizon_days: Number(riskHorizon),
            portfolio_value: Number(riskValue),
          }),
        });
        setRiskResult(data);
      } else {
        if (selectedDataset) {
          throw new Error('Enter returns manually for this VaR method.');
        }
        const mean = returns.reduce((a, b) => a + b, 0) / returns.length;
        const variance =
          returns.reduce((a, b) => a + (b - mean) ** 2, 0) / Math.max(1, returns.length - 1);
        const data = await api<any>('/v1/risk/var', {
          method: 'POST',
          body: JSON.stringify({
            method: riskMethod,
            returns,
            confidence_levels: [Number(riskConfidence)],
            horizon_days: Number(riskHorizon),
            portfolio_value: Number(riskValue),
            ...(riskMethod === 'monte_carlo'
              ? {
                  means: [mean],
                  weights: [1],
                  covariance: [[variance]],
                  simulations: Number(simulations),
                  seed: Number(seed),
                  innovations: 'normal',
                }
              : {}),
          }),
        });
        setRiskResult({ var: data });
      }
      setStatus('done');
    } catch (e: any) {
      setError(e.message);
      setStatus('error');
    } finally {
      setBusy(false);
    }
  }

  async function calculateStress() {
    setBusy(true);
    setError('');
    setStressResult(undefined);
    const reqMeta = {
      ticker: stressTicker,
      weight: Number(stressWeight),
      sensitivity: Number(stressSensitivity),
      targetLoss: Number(targetLoss),
    };
    try {
      const res = await api<any>('/v1/risk/stress', {
        method: 'POST',
        body: JSON.stringify({
          mode: 'reverse',
          tickers: [reqMeta.ticker],
          weights: [reqMeta.weight],
          sensitivities: [reqMeta.sensitivity],
          target_loss: reqMeta.targetLoss,
          max_abs_shock: 1,
          tolerance: 0.000001,
        }),
      });
      setLastStressReq(reqMeta);
      setStressResult(res);
    } catch (e: any) {
      setError(e.message);
    } finally {
      setBusy(false);
    }
  }

  function chooseFile(f?: File) {
    if (!f) return;
    setFile(f);
    setUploaded(undefined);
  }

  async function uploadFile() {
    if (!file) return;
    setBusy(true);
    setError('');
    try {
      const form = new FormData();
      form.append('file', file);
      form.append('kind', importKind);
      form.append('ticker', importTicker);
      const response = await fetch('/v1/imports', {
        method: 'POST',
        headers: authHeaders(),
        body: form,
      });
      const data = await response.json();
      if (!response.ok) throw new Error(data.error?.message || `HTTP ${response.status}`);
      setUploaded(data.dataset);
      setImported(xs => [data.dataset, ...xs]);
      if (data.dataset.kind === 'prices') setSelectedDataset(data.dataset.id);
    } catch (e: any) {
      setError(e.message);
    } finally {
      setBusy(false);
    }
  }

  async function deleteDataset(dataset: any) {
    const ok = window.confirm(`Delete dataset "${dataset.name}" (${dataset.ticker})?`);
    if (!ok) return;
    setError('');
    try {
      await api(`/v1/imports/${encodeURIComponent(dataset.id)}`, { method: 'DELETE' });
      setImported(prev => prev.filter(d => d.id !== dataset.id));
      if (selectedDataset === dataset.id) setSelectedDataset('');
      if (uploaded?.id === dataset.id) setUploaded(undefined);
    } catch (e: any) {
      setError(e.message);
    }
  }

  function applyFundamentals(d: any) {
    const v = d?.valuation_inputs;
    if (!v) return;
    const values: Partial<DcfDraft> = {
      ticker: String(v.ticker),
      baseRevenue: String(v.base_revenue),
      shares: String(v.diluted_shares),
      debt: String(v.debt),
      cash: String(v.cash),
      minority: String(v.minority_interest ?? 0),
      preferred: String(v.preferred_equity ?? 0),
      currency: String(v.currency),
      margin: String(v.ebit_margin),
      growth: String(v.revenue_growth ?? growth),
      daRatio: String(v.d_and_a_to_sales ?? 0),
      capexRatio: String(v.capex_to_sales ?? 0),
      nwcRatio: String(v.change_nwc_to_sales ?? 0),
    };
    if (values.ticker !== undefined) setTicker(values.ticker);
    if (values.baseRevenue !== undefined) setRevenue(values.baseRevenue);
    if (values.shares !== undefined) setShares(values.shares);
    if (values.debt !== undefined) setDebt(values.debt);
    if (values.cash !== undefined) setCash(values.cash);
    if (values.minority !== undefined) setMinority(values.minority);
    if (values.preferred !== undefined) setPreferred(values.preferred);
    if (values.currency !== undefined) setCurrency(values.currency);
    if (values.margin !== undefined) setMargin(values.margin);
    if (values.growth !== undefined) setGrowth(values.growth);
    if (values.daRatio !== undefined) setDaRatio(values.daRatio);
    if (values.capexRatio !== undefined) setCapexRatio(values.capexRatio);
    if (values.nwcRatio !== undefined) setNwcRatio(values.nwcRatio);
    setRunId('');
    navigate('valuation');
    void calculate(values);
  }

  if (location.pathname === '/auth/callback') {
    return (
      <main className="auth-shell">
        <p>Completing sign-in…</p>
      </main>
    );
  }

  if (!uiAuth) {
    return (
      <main className="auth-shell">
        <div className="spinner" />
        <p>Loading application configuration…</p>
      </main>
    );
  }

  if ((uiAuth.auth_mode === 'oidc' || uiAuth.auth_mode === 'api_key') && !signedIn) {
    return (
      <main className="auth-shell">
        <div className="auth-card">
          <span className="mark">E</span>
          <h1>{uiAuth.auth_mode === 'oidc' ? 'Enterprise sign in' : 'Sign in with API key'}</h1>
          <p>Use the configured authentication method to access the Equilens workspace.</p>
          {authError && (
            <div className="notice warning" role="alert">
              {authError}
            </div>
          )}
          {uiAuth.auth_mode === 'oidc' ? (
            <>
              <button className="primary" onClick={startLogin}>
                Sign in with enterprise account <b>→</b>
              </button>
              <small>OIDC Authorization Code + PKCE · access token is kept in memory only.</small>
            </>
          ) : (
            <form
              onSubmit={async e => {
                e.preventDefault();
                apiKey = keyInput;
                try {
                  const who = await api<any>('/v1/me');
                  setIdentity(who);
                  setSignedIn(true);
                  setAuthError('');
                } catch (err: any) {
                  apiKey = undefined;
                  setAuthError(err.message);
                }
              }}
            >
              <label>
                API key
                <input
                  type="password"
                  autoComplete="off"
                  value={keyInput}
                  onChange={e => setKeyInput(e.target.value)}
                />
              </label>
              <button type="submit" className="primary">
                Sign in <b>→</b>
              </button>
              <small>The key is kept in memory only while this page is open.</small>
            </form>
          )}
        </div>
      </main>
    );
  }

  return (
    <div className="shell">
      <aside className="sidebar no-print">
        <div className="brand">
          <span className="mark">E</span>
          <span>
            equilens
            <small>RESEARCH WORKSPACE</small>
          </span>
        </div>
        <nav aria-label="Main menu">
          <button
            className={page === 'valuation' ? 'selected' : ''}
            onClick={() => navigate('valuation')}
            title="Shortcut: 1"
          >
            ◈ <span>Valuation</span>
          </button>
          <button
            className={page === 'risk' ? 'selected' : ''}
            onClick={() => navigate('risk')}
            title="Shortcut: 2"
          >
            ⌁ <span>Portfolio &amp; risk</span>
          </button>
          <button
            className={page === 'data' ? 'selected' : ''}
            onClick={() => navigate('data')}
            title="Shortcut: 3"
          >
            ⇧ <span>Import data</span>
          </button>
          <button
            className={page === 'tools' ? 'selected' : ''}
            onClick={() => navigate('tools')}
            title="Shortcut: 4"
          >
            ⊞ <span>Quick tools</span>
          </button>
        </nav>
        <div className="side-foot">
          <i />
          {identity?.auth_method === 'none'
            ? 'Local workspace'
            : identity?.auth_method === 'oidc'
            ? 'Enterprise session'
            : identity?.auth_method === 'api_key'
            ? 'API key session'
            : 'Loading session'}
          <small>{identity ? `${identity.org_id} · ${identity.role}` : 'Authenticating'}</small>
          {identity && identity.auth_method !== 'none' && (
            <button type="button" className="signout-btn" onClick={signOut}>
              Sign out
            </button>
          )}
        </div>
      </aside>

      <main>
        <header>
          <div>
            <span className="eyebrow">
              ANALYSIS /{' '}
              {page === 'valuation'
                ? 'VALUATION'
                : page === 'risk'
                ? 'PORTFOLIO & RISK'
                : page === 'tools'
                ? 'QUICK TOOLS'
                : 'DATA'}
            </span>
            <h1>
              {page === 'valuation'
                ? 'Valuation workspace'
                : page === 'risk'
                ? 'Portfolio and risk'
                : page === 'tools'
                ? 'Quick tools'
                : 'Data import'}
            </h1>
          </div>
          <div className="header-right no-print">
            <button
              type="button"
              className="secondary history-toggle"
              onClick={() => setHistoryOpen(o => !o)}
            >
              ◷ {historyOpen ? 'Close history' : 'Run history'}
            </button>
            <div className="profile">
              <span className="avatar">{(identity?.subject || '…').slice(0, 1).toUpperCase()}</span>
              <span>
                {identity?.subject || 'Loading identity'}
                <small>
                  {identity ? `${identity.role} · ${identity.auth_method}` : 'Awaiting API verification'}
                </small>
              </span>
            </div>
          </div>
        </header>

        {historyOpen && (
          <section className="history-drawer no-print" aria-label="Run history">
            <div className="history-head">
              <div>
                <h2>Run history</h2>
                <p>Reload past valuations, cancel active jobs, or check 2–3 runs to compare side by side.</p>
              </div>
              <div className="history-head-actions">
                <button type="button" className="export-btn" onClick={() => void refreshRuns()} disabled={runsBusy}>
                  {runsBusy ? 'Refreshing…' : '↻ Refresh'}
                </button>
                {selectedRunIds.length >= 2 && (
                  <button
                    type="button"
                    className="export-btn compare-btn"
                    onClick={() => void compareSelectedRuns()}
                    disabled={compareBusy}
                  >
                    {compareBusy ? 'Loading…' : `Compare (${selectedRunIds.length})`}
                  </button>
                )}
              </div>
            </div>
            {runs.length === 0 ? (
              <p className="history-empty">{runsBusy ? 'Loading runs…' : 'No saved runs yet.'}</p>
            ) : (
              <div className="table-scroll">
                <table>
                  <thead>
                    <tr>
                      <th />
                      <th>Ticker</th>
                      <th>Status</th>
                      <th>Fair value</th>
                      <th>Created</th>
                      <th>Actions</th>
                    </tr>
                  </thead>
                  <tbody>
                    {runs.map(r => (
                      <tr key={r.run_id}>
                        <td>
                          <input
                            type="checkbox"
                            aria-label={`Select run ${r.run_id}`}
                            checked={selectedRunIds.includes(r.run_id)}
                            onChange={() => toggleSelectRun(r.run_id)}
                            disabled={r.status !== 'succeeded'}
                          />
                        </td>
                        <td>{r.ticker || '—'}</td>
                        <td>
                          <span className={`run-badge run-${r.status}`}>{r.status}</span>
                        </td>
                        <td>
                          {r.per_share != null ? `${fmt(r.per_share)} ${r.currency || ''}` : '—'}
                        </td>
                        <td>{r.created_at ? new Date(r.created_at).toLocaleString() : '—'}</td>
                        <td className="history-row-actions">
                          <button type="button" className="export-btn" onClick={() => void loadRunById(r.run_id)}>
                            Open
                          </button>
                          {(r.status === 'pending' || r.status === 'running') && (
                            <button
                              type="button"
                              className="export-btn danger-btn"
                              onClick={() => void cancelSpecificRun(r.run_id)}
                            >
                              Cancel
                            </button>
                          )}
                        </td>
                      </tr>
                    ))}
                  </tbody>
                </table>
              </div>
            )}
            {compareDetails.length >= 2 && (
              <div className="compare-panel">
                <div className="history-head">
                  <h3>Side-by-side comparison</h3>
                  <button type="button" className="export-btn" onClick={() => setCompareDetails([])}>
                    Clear
                  </button>
                </div>
                <div className="compare-grid" style={{ gridTemplateColumns: `repeat(${compareDetails.length}, 1fr)` }}>
                  {compareDetails.map(d => {
                    const val = d.result?.valuation;
                    const meta = d.report?.metadata;
                    const assumptions: { name: string; value: string }[] = d.report?.assumptions || [];
                    return (
                      <div className="compare-card" key={d.run_id}>
                        <span className="eyebrow">{meta?.ticker || 'RUN'} · {d.run_id.slice(0, 10)}</span>
                        <strong>{val ? `${fmt(val.per_share)} ${val.currency}` : '—'}</strong>
                        <small>EV: {val ? `${fmt(val.enterprise_value, 0)} ${val.currency}` : '—'}</small>
                        <small>Equity: {val ? `${fmt(val.equity_value, 0)} ${val.currency}` : '—'}</small>
                        <div className="compare-assumptions">
                          {assumptions.slice(0, 6).map(a => (
                            <div key={a.name}>
                              <span>{a.name}</span>
                              <b>{a.value}</b>
                            </div>
                          ))}
                        </div>
                      </div>
                    );
                  })}
                </div>
              </div>
            )}
          </section>
        )}

        {page === 'valuation' ? (
          <div className="layout">
            <section className="form-panel no-print">
              <div className="panel-title">
                <div>
                  <h2>DCF assumptions</h2>
                  <p>Edit model inputs and run the valuation. Ctrl/Cmd+Enter runs quickly.</p>
                </div>
                <span className="tag">{currency} · FCFF</span>
              </div>
              <form
                onSubmit={e => {
                  e.preventDefault();
                  if (!busy && ticker && Number(baseRevenue) > 0 && Number(shares) > 0 && !waccWarning && !priceInvalid) {
                    void calculate();
                  }
                }}
              >
                <div className="form-grid">
                  <label>
                    Ticker
                    <span className="input-wrap">
                      <input
                        value={ticker}
                        onChange={e => setTicker(e.target.value.toUpperCase())}
                        aria-describedby="ticker-help"
                      />
                      <small id="ticker-help">Market symbol</small>
                    </span>
                  </label>
                  <label>
                    Currency
                    <span className="input-wrap">
                      <select value={currency} onChange={e => setCurrency(e.target.value)}>
                        <option value="USD">USD</option>
                        <option value="EUR">EUR</option>
                        <option value="TRY">TRY</option>
                      </select>
                      <small>Reporting &amp; valuation currency</small>
                    </span>
                  </label>
                  <label>
                    Base revenue
                    <span className="input-wrap">
                      <input
                        type="number"
                        min="0"
                        value={baseRevenue}
                        onChange={e => setRevenue(e.target.value)}
                        aria-describedby="rev-unit"
                      />
                      <small id="rev-unit">{currency} · annual revenue</small>
                    </span>
                  </label>
                  <label>
                    <PctLabel label="Discount rate" value={discount} />
                    <span className="input-wrap">
                      <input
                        type="number"
                        step="0.005"
                        value={discount}
                        onChange={e => setDiscount(e.target.value)}
                        aria-describedby="disc-unit"
                      />
                      <small id="disc-unit">Decimal · e.g. 0.10 = 10%</small>
                    </span>
                  </label>
                  <label>
                    <PctLabel label="Revenue growth" value={growth} />
                    <span className="input-wrap">
                      <input
                        type="number"
                        step="0.005"
                        value={growth}
                        onChange={e => setGrowth(e.target.value)}
                      />
                      <small>Annual explicit forecast · decimal</small>
                    </span>
                  </label>
                  <label>
                    <PctLabel label="Terminal growth" value={terminalGrowth} />
                    <span className="input-wrap">
                      <input
                        type="number"
                        step="0.005"
                        value={terminalGrowth}
                        onChange={e => setTerminalGrowth(e.target.value)}
                      />
                      <small>Perpetual growth · decimal</small>
                    </span>
                  </label>
                  <label>
                    <PctLabel label="EBIT margin" value={margin} />
                    <span className="input-wrap">
                      <input
                        type="number"
                        step="0.01"
                        value={margin}
                        onChange={e => setMargin(e.target.value)}
                        aria-describedby="margin-unit"
                      />
                      <small id="margin-unit">Annual decimal · source: user</small>
                    </span>
                  </label>
                  <label>
                    <PctLabel label="D&A / sales" value={daRatio} />
                    <span className="input-wrap">
                      <input
                        type="number"
                        step="0.005"
                        value={daRatio}
                        onChange={e => setDaRatio(e.target.value)}
                      />
                      <small>Annual ratio · EBITDA bridge</small>
                    </span>
                  </label>
                  <label>
                    <PctLabel label="Tax rate" value={taxRate} />
                    <span className="input-wrap">
                      <input
                        type="number"
                        step="0.01"
                        value={taxRate}
                        onChange={e => setTaxRate(e.target.value)}
                      />
                      <small>Decimal · EBIT tax</small>
                    </span>
                  </label>
                  <label>
                    <PctLabel label="CapEx / sales" value={capexRatio} />
                    <span className="input-wrap">
                      <input
                        type="number"
                        step="0.005"
                        value={capexRatio}
                        onChange={e => setCapexRatio(e.target.value)}
                      />
                      <small>Annual ratio</small>
                    </span>
                  </label>
                  <label>
                    <PctLabel label="NWC / sales" value={nwcRatio} />
                    <span className="input-wrap">
                      <input
                        type="number"
                        step="0.005"
                        value={nwcRatio}
                        onChange={e => setNwcRatio(e.target.value)}
                      />
                      <small>Annual ratio · ΔNWC/sales proxy on import</small>
                    </span>
                  </label>
                  <label>
                    Debt
                    <span className="input-wrap">
                      <input type="number" value={debt} onChange={e => setDebt(e.target.value)} />
                      <small>{currency}</small>
                    </span>
                  </label>
                  <label>
                    Cash
                    <span className="input-wrap">
                      <input type="number" value={cash} onChange={e => setCash(e.target.value)} />
                      <small>{currency}</small>
                    </span>
                  </label>
                  <label>
                    Minority interest
                    <span className="input-wrap">
                      <input type="number" value={minority} onChange={e => setMinority(e.target.value)} />
                      <small>{currency}</small>
                    </span>
                  </label>
                  <label>
                    Preferred equity
                    <span className="input-wrap">
                      <input type="number" value={preferred} onChange={e => setPreferred(e.target.value)} />
                      <small>{currency}</small>
                    </span>
                  </label>
                  <label>
                    Diluted shares
                    <span className="input-wrap">
                      <input
                        type="number"
                        min="1"
                        value={shares}
                        onChange={e => setShares(e.target.value)}
                        aria-describedby="shares-unit"
                      />
                      <small id="shares-unit">Share count</small>
                    </span>
                  </label>
                  <label>
                    Current price
                    <span className="input-wrap">
                      <input
                        type="number"
                        min="0"
                        step="0.01"
                        placeholder="Optional"
                        value={currentPrice}
                        onChange={e => setCurrentPrice(e.target.value)}
                        aria-describedby="price-unit"
                      />
                      <small id="price-unit">Optional · same currency ({currency})</small>
                    </span>
                  </label>
                </div>
                {waccWarning && (
                  <div className="notice warning" role="status">
                    ⚠ Discount rate must be higher than terminal growth.
                  </div>
                )}
                {priceInvalid && (
                  <div className="notice warning" role="status">
                    ⚠ Current price must be greater than 0.
                  </div>
                )}
                <div className="assumption-note">
                  ⓘ{' '}
                  <span>
                    The model uses annual FCFF and Gordon growth terminal value. Financial calculations run on the server API.
                  </span>
                </div>
                <div className="form-actions-row">
                  <button
                    type="submit"
                    className="primary"
                    disabled={busy || !ticker || Number(baseRevenue) <= 0 || Number(shares) <= 0 || waccWarning || priceInvalid}
                  >
                    {busy ? 'Running…' : 'Run valuation'} <b>→</b>
                  </button>
                  <button type="button" className="reset-btn" onClick={resetDcfDefaults}>
                    Reset defaults
                  </button>
                </div>
              </form>
            </section>

            <section className="result-panel">
              {status === 'empty' && (
                <div className="empty">
                  <div className="empty-icon">◈</div>
                  <h2>Valuation result</h2>
                  <p>Enter assumptions and run the model to view results, assumptions, and calculation trace here.</p>
                  <span className="mini-state">● Waiting</span>
                </div>
              )}
              {status === 'loading' && (
                <div className="empty">
                  <div className="spinner" />
                  <h2>Calculating valuation</h2>
                  <p>Sending request to server…</p>
                </div>
              )}
              {status === 'pending' && (
                <div className="empty">
                  <div className="spinner" />
                  <h2>Valuation running</h2>
                  <p>Server queued the job. Run {runId}</p>
                  <button className="secondary" onClick={cancelRun}>
                    Cancel job
                  </button>
                </div>
              )}
              {(status === 'error' || status === 'failed') && (
                <div className="error-box" role="alert">
                  <h2>{status === 'failed' ? 'Run failed' : 'Request failed'}</h2>
                  <p>{error}</p>
                  <button onClick={() => void calculate()}>Try again</button>
                </div>
              )}
              {status === 'cancelled' && <div className="notice">Request cancelled.</div>}
              {status === 'done' && result && report && (
                <Results
                  result={result}
                  report={report}
                  runId={runId || report.metadata.run_id || ''}
                  dcfInputs={lastDcfInputs}
                />
              )}
            </section>
          </div>
        ) : page === 'tools' ? (
          <QuickTools api={api} />
        ) : page === 'data' ? (
          <section className="workspace">
            <h2>Import analysis data</h2>
            <p>
              Files are parsed and validated on the server before being added to your data catalog. CSV, JSON, and XLSX are supported.
            </p>
            <div className="risk-grid">
              <label>
                Data type
                <span className="input-wrap">
                  <select value={importKind} onChange={e => setImportKind(e.target.value as any)}>
                    <option value="prices">Price series · risk</option>
                    <option value="fundamentals">Fundamentals · DCF</option>
                  </select>
                  <small>
                    {importKind === 'prices'
                      ? 'Required CSV columns: date, open, high, low, close, adj_close, volume. Same field names apply for JSON.'
                      : 'Required CSV columns: ticker, currency, shares_out, diluted_shares, inflation, fiscal_year, start, end, period_type, revenue, ebitda, ebit, net_income, d_and_a, cap_ex, change_nwc, cash, debt, minority_interest, preferred_equity, book_value_equity, dividends_per_share.'}
                  </small>
                </span>
              </label>
              {importKind === 'prices' && (
                <label>
                  Ticker
                  <span className="input-wrap">
                    <input value={importTicker} onChange={e => setImportTicker(e.target.value.toUpperCase())} />
                    <small>e.g. ACME or SPX</small>
                  </span>
                </label>
              )}
            </div>
            <label
              className="drop"
              onDragOver={e => e.preventDefault()}
              onDrop={e => {
                e.preventDefault();
                chooseFile(e.dataTransfer.files[0]);
              }}
            >
              <input
                type="file"
                accept=".csv,.json,.xlsx,text/csv,application/json,application/vnd.openxmlformats-officedocument.spreadsheetml.sheet"
                onChange={e => chooseFile(e.target.files?.[0])}
              />
              <b>Drop file here</b>
              <span>or choose a file · CSV, JSON, XLSX (up to 20 MB)</span>
            </label>
            {file && (
              <div className="card">
                <h3>{file.name}</h3>
                <p>{(file.size / 1024).toFixed(1)} KB · File contents will be validated on the server during upload.</p>
                <button className="primary" disabled={busy} onClick={uploadFile}>
                  {busy ? 'Uploading and validating…' : 'Validate and import'} <b>→</b>
                </button>
              </div>
            )}
            {error && (
              <div className="error-box" role="alert">
                <p>{error}</p>
              </div>
            )}
            {uploaded && (
              <div className="card">
                <h3>Import completed</h3>
                <p>
                  {uploaded.name} · {uploaded.ticker} · {uploaded.rows} records
                </p>
                <span className="tag">
                  Validated by server · {uploaded.kind === 'prices' ? 'Ready for risk analysis' : 'Ready for DCF inputs'}
                </span>
                {uploaded.kind === 'fundamentals' && (
                  <button className="primary" onClick={() => applyFundamentals(uploaded)}>
                    Apply fundamentals and run valuation <b>→</b>
                  </button>
                )}
                {uploaded.kind === 'prices' && (
                  <button
                    className="primary"
                    onClick={() => {
                      setSelectedDataset(uploaded.id);
                      navigate('risk');
                    }}
                  >
                    Calculate VaR with these prices <b>→</b>
                  </button>
                )}
              </div>
            )}
            {imported.length > 0 && (
              <div className="card">
                <h3>Datasets in your catalog</h3>
                {imported.map(d => (
                  <div key={d.id} className="dataset-row">
                    <p>
                      <strong>{d.name}</strong> · {d.ticker} · {d.rows} records ·{' '}
                      {d.kind === 'prices' ? 'Prices' : 'Fundamentals'}
                    </p>
                    <div className="dataset-actions no-print">
                      {d.kind === 'fundamentals' && d.valuation_inputs && (
                        <button type="button" className="secondary" onClick={() => applyFundamentals(d)}>
                          Apply to DCF
                        </button>
                      )}
                      {d.kind === 'prices' && (
                        <button
                          type="button"
                          className="secondary"
                          onClick={() => {
                            setSelectedDataset(d.id);
                            navigate('risk');
                          }}
                        >
                          Use in risk analysis
                        </button>
                      )}
                      <button
                        type="button"
                        className="export-btn danger-btn"
                        onClick={() => void deleteDataset(d)}
                      >
                        Delete
                      </button>
                    </div>
                  </div>
                ))}
              </div>
            )}
          </section>
        ) : (
          <section className="workspace">
            <h2>VaR and risk</h2>
            <p>
              VaR is computed over the selected horizon. Backtest forecasts are evaluated against 1-day realized returns. Use decimal returns.
            </p>
            <form
              onSubmit={e => {
                e.preventDefault();
                if (
                  !busy &&
                  Number(riskConfidence) > 0 &&
                  Number(riskConfidence) < 1 &&
                  Number(riskHorizon) >= 1 &&
                  Number(riskValue) > 0
                ) {
                  void calculateRisk();
                }
              }}
            >
              <div className="risk-grid">
                <label>
                  VaR method
                  <span className="input-wrap">
                    <select
                      value={riskMethod}
                      onChange={e => {
                        setRiskMethod(e.target.value);
                        if (e.target.value !== 'historical') setSelectedDataset('');
                      }}
                    >
                      <option value="historical">Historical VaR + backtest</option>
                      <option value="parametric">Parametric normal</option>
                      <option value="cornish_fisher">Cornish-Fisher</option>
                      <option value="monte_carlo">Monte Carlo</option>
                    </select>
                    <small>Seed controls Monte Carlo reproducibility.</small>
                  </span>
                </label>
                <label>
                  Source price series
                  <span className="input-wrap">
                    <select value={selectedDataset} onChange={e => setSelectedDataset(e.target.value)}>
                      <option value="">Enter returns manually</option>
                      {imported
                        .filter(d => d.kind === 'prices')
                        .map(d => (
                          <option key={d.id} value={d.id}>
                            {d.ticker} · {d.name} ({d.rows} prices)
                          </option>
                        ))}
                    </select>
                    <small>Adjusted close returns are computed automatically from price files.</small>
                  </span>
                </label>
                {!selectedDataset && (
                  <label>
                    Returns
                    <span className="input-wrap">
                      <textarea
                        value={riskReturns}
                        onChange={e => setRiskReturns(e.target.value)}
                        aria-describedby="returns-help"
                      />
                      <small id="returns-help">Comma- or space-separated daily decimal returns</small>
                    </span>
                  </label>
                )}
                <label>
                  <PctLabel label="Confidence level" value={riskConfidence} />
                  <span className="input-wrap">
                    <input
                      type="number"
                      min="0.01"
                      max="0.99"
                      step="0.01"
                      value={riskConfidence}
                      onChange={e => setRiskConfidence(e.target.value)}
                      aria-describedby="conf-help"
                    />
                    <small id="conf-help">(0, 1) · e.g. 0.95</small>
                  </span>
                </label>
                <label>
                  Horizon (days)
                  <span className="input-wrap">
                    <input
                      type="number"
                      min="1"
                      value={riskHorizon}
                      onChange={e => setRiskHorizon(e.target.value)}
                      aria-describedby="horizon-help"
                    />
                    <small id="horizon-help">At least 1 day</small>
                  </span>
                </label>
                <label>
                  Portfolio value
                  <span className="input-wrap">
                    <input
                      type="number"
                      min="0.01"
                      value={riskValue}
                      onChange={e => setRiskValue(e.target.value)}
                      aria-describedby="value-help"
                    />
                    <small id="value-help">Currency amount</small>
                  </span>
                </label>
                {riskMethod === 'monte_carlo' && (
                  <>
                    <label>
                      Simulations
                      <span className="input-wrap">
                        <input
                          type="number"
                          min="2"
                          value={simulations}
                          onChange={e => setSimulations(e.target.value)}
                        />
                        <small>At least 2 scenarios</small>
                      </span>
                    </label>
                    <label>
                      Seed
                      <span className="input-wrap">
                        <input type="number" min="0" value={seed} onChange={e => setSeed(e.target.value)} />
                        <small>Same inputs produce the same result</small>
                      </span>
                    </label>
                  </>
                )}
              </div>
              <div className="tool-actions no-print">
                <button
                  type="submit"
                  className="primary risk-submit"
                  disabled={
                    busy ||
                    Number(riskConfidence) <= 0 ||
                    Number(riskConfidence) >= 1 ||
                    Number(riskHorizon) < 1 ||
                    Number(riskValue) <= 0
                  }
                >
                  Calculate VaR <b>→</b>
                </button>
                <button type="button" className="reset-btn" onClick={resetRiskDefaults}>
                  Reset defaults
                </button>
              </div>
            </form>
            {status === 'loading' && <p role="status">Calculating risk metrics…</p>}
            {status === 'error' && (
              <div className="error-box" role="alert">
                <p>{error}</p>
                <button onClick={() => void calculateRisk()}>Try again</button>
              </div>
            )}
            {riskResult && <RiskDashboardResult result={riskResult} />}

            <section className="subsection stress-panel">
              <h2>Reverse stress test</h2>
              <p>Compute the factor shock required for the portfolio to reach the target loss.</p>
              <form
                onSubmit={e => {
                  e.preventDefault();
                  if (!busy && stressTicker && Number(stressSensitivity) !== 0 && Number(targetLoss) > 0) {
                    void calculateStress();
                  }
                }}
              >
                <div className="risk-grid">
                  <label>
                    Ticker
                    <input value={stressTicker} onChange={e => setStressTicker(e.target.value.toUpperCase())} />
                  </label>
                  <label>
                    Weight
                    <input type="number" step="0.01" value={stressWeight} onChange={e => setStressWeight(e.target.value)} />
                  </label>
                  <label>
                    Factor sensitivity
                    <input
                      type="number"
                      step="0.01"
                      value={stressSensitivity}
                      onChange={e => setStressSensitivity(e.target.value)}
                    />
                  </label>
                  <label>
                    <PctLabel label="Target loss (fraction)" value={targetLoss} />
                    <input
                      type="number"
                      min="0.001"
                      max="1"
                      step="0.01"
                      value={targetLoss}
                      onChange={e => setTargetLoss(e.target.value)}
                    />
                  </label>
                </div>
                <button
                  type="submit"
                  className="primary risk-submit no-print"
                  disabled={busy || !stressTicker || Number(stressSensitivity) === 0 || Number(targetLoss) <= 0}
                >
                  Run reverse stress <b>→</b>
                </button>
              </form>
              {stressResult && <ReverseStressCard result={stressResult} req={lastStressReq} />}
            </section>
          </section>
        )}
      </main>
    </div>
  );
}

function Unavailable({ title, reason }: { title: string; reason: string }) {
  return (
    <div className="unavailable">
      <span>— Unavailable</span>
      <h3>{title}</h3>
      <p>{reason}</p>
    </div>
  );
}

function ReverseStressCard({
  result: s,
  req,
}: {
  result: any;
  req?: { ticker: string; weight: number; sensitivity: number; targetLoss: number };
}) {
  const estContribution = req ? -req.weight * req.sensitivity * (s.shock_scalar || 0) : null;
  return (
    <div className="card stress-result">
      <div className="result-head">
        <div>
          <span className="eyebrow">REVERSE STRESS · {String(s.method || 'linear').toUpperCase()}</span>
          <h3>{s.found ? 'Target loss reachable' : 'Target not reachable'}</h3>
        </div>
        <span className={`run-badge ${s.found ? 'run-succeeded' : 'run-failed'}`}>
          {s.found ? '✓ Found' : 'Out of bounds'}
        </span>
      </div>
      <div className="metrics">
        <div className="metric">
          <span>Required shock</span>
          <strong>{((s.shock_scalar || 0) * 100).toFixed(2)}%</strong>
          <small>Max ±{((s.max_abs_shock || 0) * 100).toFixed(0)}%</small>
        </div>
        <div className="metric">
          <span>Target loss</span>
          <strong>{((s.target_loss || 0) * 100).toFixed(2)}%</strong>
          <small>Achieved {((s.achieved_loss || 0) * 100).toFixed(2)}%</small>
        </div>
        <div className="metric">
          <span>Residual</span>
          <strong>{Number(s.residual || 0).toExponential(2)}</strong>
          <small>Tol {Number(s.tolerance || 0).toExponential(1)}</small>
        </div>
      </div>
      {req && (
        <DataTable
          filename="reverse-stress.csv"
          columns={['Ticker', 'Weight', 'Sensitivity', 'Required shock', 'Est. loss contribution']}
          rows={[
            [
              req.ticker,
              req.weight.toFixed(2),
              req.sensitivity.toFixed(3),
              `${((s.shock_scalar || 0) * 100).toFixed(2)}%`,
              estContribution != null ? `${(estContribution * 100).toFixed(2)}%` : '—',
            ],
          ]}
        />
      )}
      {s.note && <p className="stress-note">{s.note}</p>}
      <details>
        <summary>Raw JSON</summary>
        <pre>{JSON.stringify(s, null, 2)}</pre>
      </details>
    </div>
  );
}

function RiskDashboardResult({ result: r }: { result: any }) {
  const v = r.var;
  const points: any[] = v?.points || [];
  const point = points[0];
  const p = r.performance;
  const d = r.drawdown;
  const b = r.backtest;

  return (
    <div className="card risk-dashboard">
      <div className="result-head">
        <div>
          <span className="eyebrow">{String(v?.method || 'historical').toUpperCase()}</span>
          <h3>{p ? 'Risk Dashboard & Backtest' : 'VaR Summary'}</h3>
        </div>
        {v?.horizon_days != null && <span className="tag">{v.horizon_days}-day · {v.observations || 0} obs</span>}
      </div>
      {p && (
        <p>
          {p.observations} observations · {p.start_date} – {p.end_date}
        </p>
      )}
      <div className="metrics">
        <div className="metric">
          <span>
            {Math.round((point?.confidence || 0) * 100)}% · {v?.horizon_days ?? '—'}-day VaR
          </span>
          <strong>{fmt(point?.var_monetary)}</strong>
          <small>
            {point?.var != null ? `${(point.var * 100).toFixed(2)}% · ` : ''}
            ES {fmt(point?.es_monetary)}
          </small>
        </div>
        {p ? (
          <>
            <div className="metric">
              <span>Max drawdown</span>
              <strong>{((d?.max_drawdown || 0) * 100).toFixed(2)}%</strong>
              <small>{d?.max_drawdown_duration_bars || 0} bars</small>
            </div>
            <div className="metric">
              <span>Annualized volatility</span>
              <strong>{((p?.annualized_volatility || 0) * 100).toFixed(2)}%</strong>
              <small>Sharpe {p?.sharpe?.available ? p.sharpe.value.toFixed(2) : '—'}</small>
            </div>
          </>
        ) : (
          <>
            <div className="metric">
              <span>Expected shortfall</span>
              <strong>{point?.has_es ? fmt(point?.es_monetary) : '—'}</strong>
              <small>{point?.has_es && point?.es != null ? `${(point.es * 100).toFixed(2)}%` : 'N/A'}</small>
            </div>
            <div className="metric">
              <span>Portfolio value</span>
              <strong>{fmt(v?.portfolio_value)}</strong>
              <small>{v?.observations || 0} observations</small>
            </div>
          </>
        )}
      </div>
      {points.length > 0 && (
        <section className="subsection">
          <h4>VaR &amp; Expected Shortfall table</h4>
          <DataTable
            filename="var-results.csv"
            columns={['Confidence', 'Alpha', 'VaR %', 'VaR monetary', 'ES %', 'ES monetary']}
            rows={points.map(pt => [
              `${(pt.confidence * 100).toFixed(1)}%`,
              pt.alpha != null ? pt.alpha.toFixed(3) : '—',
              pt.var != null ? `${(pt.var * 100).toFixed(2)}%` : '—',
              fmt(pt.var_monetary),
              pt.has_es && pt.es != null ? `${(pt.es * 100).toFixed(2)}%` : '—',
              pt.has_es ? fmt(pt.es_monetary) : '—',
            ])}
          />
        </section>
      )}
      {b ? (
        <section className="subsection">
          <h4>VaR backtest · 1-day</h4>
          <p>
            Tested on next-day returns · {b.observations} forecasts · {b.exceptions} exceptions ·{' '}
            {((b.exception_rate || 0) * 100).toFixed(2)}% exception rate
          </p>
          <DataTable
            filename="var-backtest.csv"
            columns={['Test', 'Statistic', 'p-value', 'Result']}
            rows={['kupiec', 'christoffersen_ind', 'conditional_coverage'].map((k: any) => {
              const t = b[k];
              return [k, t?.lr ?? '—', t?.p_value ?? '—', t?.reject_5pct ? 'Rejected' : 'Not rejected'];
            })}
          />
        </section>
      ) : p ? (
        <p>Backtest requires at least 4 returns and an estimation window of at least 2 observations.</p>
      ) : null}
      {(v?.warnings || []).length > 0 && (
        <div className="notice warning">
          {v.warnings.map((w: any, i: number) => (
            <div key={i}>{w.message || w.code}</div>
          ))}
        </div>
      )}
      <details>
        <summary>Raw JSON</summary>
        <pre>{JSON.stringify(r, null, 2)}</pre>
      </details>
    </div>
  );
}

function SensitivityHeatmap({
  inputs,
  currency,
  baseFairValue,
  currentPrice,
  onRange,
}: {
  inputs: any;
  currency: string;
  baseFairValue: number;
  currentPrice?: number;
  onRange?: (low: number, high: number) => void;
}) {
  const [grid, setGrid] = useState<SensitivityGridResult>();
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState('');
  const [xStep, setXStep] = useState('0.01');
  const [yStep, setYStep] = useState('0.005');

  async function runGrid() {
    if (!inputs) return;
    setBusy(true);
    setErr('');
    try {
      const data = await api<SensitivityGridResult>('/v1/valuations/sensitivity', {
        method: 'POST',
        body: JSON.stringify({
          inputs,
          grid: {
            x: 'discount_rate',
            x_step: Number(xStep) || 0.01,
            y: 'terminal_growth',
            y_step: Number(yStep) || 0.005,
            steps: 2,
          },
        }),
      });
      setGrid(data);
      const okVals = (data.cells || [])
        .flat()
        .filter(c => c.status === 'ok' && c.per_share != null)
        .map(c => c.per_share as number);
      if (okVals.length > 0 && onRange) {
        onRange(Math.min(...okVals), Math.max(...okVals));
      }
    } catch (e: any) {
      setErr(e.message);
    } finally {
      setBusy(false);
    }
  }

  useEffect(() => {
    if (inputs) {
      void runGrid();
    } else {
      setGrid(undefined);
    }
  }, [inputs]);

  if (!inputs) {
    return (
      <Unavailable
        title="Sensitivity matrix"
        reason="Re-run valuation from the form to compute the live WACC × terminal growth grid."
      />
    );
  }

  const refPrice = currentPrice != null && Number.isFinite(currentPrice) ? currentPrice : baseFairValue;
  const centerY = grid ? Math.floor(grid.y_values.length / 2) : -1;
  const centerX = grid ? Math.floor(grid.x_values.length / 2) : -1;

  function cellStyle(cell: SensitivityCell): React.CSSProperties {
    if (cell.status !== 'ok' || cell.per_share == null || refPrice <= 0) {
      return { background: '#f2f4f3', color: '#8b9792' };
    }
    const diff = (cell.per_share - refPrice) / refPrice;
    const strength = Math.min(1, Math.abs(diff) / 0.35);
    if (diff >= 0) {
      const alpha = (0.1 + strength * 0.42).toFixed(2);
      return { background: `rgba(82, 160, 102, ${alpha})`, color: '#1b3d25' };
    }
    const alpha = (0.1 + strength * 0.42).toFixed(2);
    return { background: `rgba(196, 86, 68, ${alpha})`, color: '#5c2118' };
  }

  return (
    <section className="subsection sens-section">
      <div className="sens-head">
        <div>
          <h3>Sensitivity heatmap (WACC × Terminal growth)</h3>
          <p>
            Color-coded vs. {currentPrice != null ? `current price (${fmt(currentPrice)} ${currency})` : `base fair value (${fmt(baseFairValue)} ${currency})`}.
          </p>
        </div>
        <div className="sens-controls no-print">
          <label>
            WACC step
            <input type="number" step="0.002" min="0.001" value={xStep} onChange={e => setXStep(e.target.value)} />
          </label>
          <label>
            g step
            <input type="number" step="0.001" min="0.001" value={yStep} onChange={e => setYStep(e.target.value)} />
          </label>
          <button type="button" className="export-btn" onClick={() => void runGrid()} disabled={busy}>
            {busy ? 'Computing…' : '↻ Update'}
          </button>
        </div>
      </div>
      {err && <div className="notice warning">{err}</div>}
      {grid && (
        <div className="table-scroll">
          <table className="sens-heatmap">
            <thead>
              <tr>
                <th>g ↓ / WACC →</th>
                {grid.x_values.map(x => (
                  <th key={x}>{(x * 100).toFixed(2)}%</th>
                ))}
              </tr>
            </thead>
            <tbody>
              {grid.y_values.map((y, yi) => (
                <tr key={y}>
                  <th>{(y * 100).toFixed(2)}%</th>
                  {grid.cells[yi].map((cell, xi) => {
                    const isBase = yi === centerY && xi === centerX;
                    return (
                      <td
                        key={`${yi}-${xi}`}
                        className={`sens-cell${isBase ? ' sens-base' : ''}`}
                        style={cellStyle(cell)}
                        title={
                          cell.status === 'ok'
                            ? `WACC ${(cell.x * 100).toFixed(2)}%, g ${(cell.y * 100).toFixed(2)}%: ${fmt(cell.per_share)} ${currency}`
                            : cell.error || 'Invalid'
                        }
                      >
                        {cell.status === 'ok' && cell.per_share != null ? fmt(cell.per_share) : '—'}
                      </td>
                    );
                  })}
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}
    </section>
  );
}

function Results({
  result,
  report: r,
  runId,
  dcfInputs,
}: {
  result: any;
  report: Report;
  runId: string;
  dcfInputs?: any;
}) {
  const [rangeLow, setRangeLow] = useState<number>();
  const [rangeHigh, setRangeHigh] = useState<number>();
  const [reportBusy, setReportBusy] = useState(false);

  const v = result.valuation;
  const mos = result.margin_of_safety;
  const mosLabel =
    mos?.status === 'undervalued'
      ? 'Undervalued'
      : mos?.status === 'fair'
      ? 'Fair value'
      : 'Overvalued';
  const mosPct = mos?.margin_of_safety_pct != null ? `${(mos.margin_of_safety_pct * 100).toFixed(1)}%` : null;

  const forecastRows = (result.forecast || []).map((x: any) => [
    x.year,
    fmt(x.revenue),
    fmt(x.ebitda),
    fmt(x.fcff),
    fmt(x.present_value),
  ]);

  async function downloadRunReport(format: string) {
    if (!runId) return;
    setReportBusy(true);
    try {
      const resp = await fetch(`/v1/runs/${encodeURIComponent(runId)}/report?format=${encodeURIComponent(format)}`, {
        headers: authHeaders(),
      });
      if (!resp.ok) throw new Error(`Report download failed (HTTP ${resp.status})`);
      const blob = await resp.blob();
      const ext = format === 'table' ? 'txt' : format;
      downloadBlob(`${runId}.${ext}`, blob);
    } catch (e: any) {
      alert(e.message);
    } finally {
      setReportBusy(false);
    }
  }

  return (
    <div className="results">
      <div className="result-head">
        <div>
          <span className="eyebrow">COMPLETED · {r.metadata.ticker}</span>
          <h2>{r.metadata.title}</h2>
        </div>
        <span className="status-pill">✓ Succeeded</span>
      </div>

      {runId && (
        <ExportBar
          columns={['Year', 'Revenue', 'EBITDA', 'FCFF', 'Present value']}
          rows={forecastRows}
          filename={`${(r.metadata.ticker || 'dcf').toLowerCase()}-forecast.csv`}
          onReportDownload={downloadRunReport}
          reportBusy={reportBusy}
        />
      )}

      {mos && (
        <div className={`mos-banner mos-${mos.status}`}>
          <div>
            <strong>
              {mosPct ? `${mosPct} ` : ''}
              {mosLabel}
            </strong>
            <span>
              Current price {fmt(mos.current_price)} {mos.currency} · Fair value {fmt(mos.per_share_value)}{' '}
              {mos.currency}
            </span>
          </div>
          <b>
            {mos.upside_pct >= 0 ? '+' : ''}
            {(mos.upside_pct * 100).toFixed(1)}% upside
          </b>
        </div>
      )}

      <div className="metrics">
        <div className="metric">
          <span>Per-share value</span>
          <strong>{Number(v.per_share).toLocaleString(undefined, { maximumFractionDigits: 2 })}</strong>
          <small>{v.currency}</small>
        </div>
        <div className="metric">
          <span>Equity value</span>
          <strong>{Number(v.equity_value).toLocaleString(undefined, { maximumFractionDigits: 0 })}</strong>
          <small>{v.currency}</small>
        </div>
        <div className="metric">
          <span>Enterprise value</span>
          <strong>{Number(v.enterprise_value).toLocaleString(undefined, { maximumFractionDigits: 0 })}</strong>
          <small>{v.currency}</small>
        </div>
      </div>

      <ValuationRangeBar
        fairValue={Number(v.per_share)}
        currentPrice={mos?.current_price}
        low={rangeLow}
        high={rangeHigh}
        currency={v.currency}
      />

      <DcfBarChart forecast={result.forecast || []} currency={v.currency} />

      <section className="subsection">
        <h3>DCF forecast</h3>
        <DataTable
          filename={`${(r.metadata.ticker || 'dcf').toLowerCase()}-forecast.csv`}
          columns={['Year', 'Revenue', 'EBITDA', 'FCFF', 'Present value']}
          rows={forecastRows}
        />
      </section>

      <SensitivityHeatmap
        inputs={dcfInputs}
        currency={v.currency}
        baseFairValue={Number(v.per_share)}
        currentPrice={mos?.current_price}
        onRange={(low, high) => {
          setRangeLow(low);
          setRangeHigh(high);
        }}
      />

      <section className="subsection">
        <h3>Assumptions</h3>
        <DataTable
          filename={`${(r.metadata.ticker || 'dcf').toLowerCase()}-assumptions.csv`}
          columns={['Input', 'Value', 'Unit', 'Source']}
          rows={(r.assumptions || []).map(a => [a.name, a.value, a.unit || '—', a.source || '—'])}
        />
        {!(r.assumptions || []).length && (
          <p>Assumptions were not provided in the report; form inputs were supplied by the user.</p>
        )}
      </section>

      <section className="subsection">
        <h3>Calculation trace</h3>
        <DataTable
          filename={`${(r.metadata.ticker || 'dcf').toLowerCase()}-trace.csv`}
          columns={['Step', 'Formula', 'Value', 'Unit']}
          rows={(r.trace || []).map(t => [t.name, t.formula, String(t.value), t.unit || '—'])}
        />
      </section>

      {(r.warnings || []).length > 0 && (
        <section className="subsection">
          <h3>Warnings</h3>
          {r.warnings!.map(w => (
            <div className="notice warning" key={w.code}>
              {w.severity.toUpperCase()} · {w.code}: {w.message}
            </div>
          ))}
        </section>
      )}

      <div className="prov">
        Report schema {r.schema_version} · {r.metadata.software_version} · {r.metadata.workers || 0} workers · hash{' '}
        {r.metadata.config_hash?.slice(0, 12) || '—'}
      </div>

      {[r.football_field, r.monte_carlo, r.risk_dashboard, r.backtest].map(s => (
        <Unavailable key={s.id} title={s.title} reason={s.unavailable_reason || 'No data was produced in this run.'} />
      ))}
    </div>
  );
}

createRoot(document.getElementById('root')!).render(<App />);
