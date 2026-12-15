# Equilens

> An equity valuation and portfolio risk engine written in Go: DCF, DDM, relative valuation, Monte Carlo, VaR / Expected Shortfall, and VaR backtesting, with a concurrent core, a CLI, an HTTP API, and an embedded local-first Web UI.

![Go Version](https://img.shields.io/badge/go-1.23%2B-00ADD8)
![License](https://img.shields.io/badge/license-MIT-green)
![Coverage](https://img.shields.io/badge/coverage-target%2085%25%2B-brightgreen)
![Race Detector](https://img.shields.io/badge/race%20detector-clean-success)

> ⚠️ **Disclaimer:** Equilens is an educational and analytical tool. Nothing it produces is investment advice. See [Limitations & Model Risk](#24-limitations--model-risk).

---

## Table of Contents

1. [Overview](#1-overview)
2. [Design Goals](#2-design-goals)
3. [Scope](#3-scope)
4. [Features at a Glance](#4-features-at-a-glance)
5. [Architecture](#5-architecture)
6. [Repository Layout](#6-repository-layout)
7. [Data Layer](#7-data-layer)
8. [Valuation Engine](#8-valuation-engine)
9. [Risk Engine](#9-risk-engine)
10. [Portfolio Module](#10-portfolio-module)
11. [Concurrency Model](#11-concurrency-model)
12. [Numerical Considerations](#12-numerical-considerations)
13. [Configuration](#13-configuration)
14. [Deployment Modes & Web UI](#14-deployment-modes--web-ui)
15. [CLI Usage](#15-cli-usage)
16. [HTTP API](#16-http-api)
17. [Authentication, Authorization & Audit](#17-authentication-authorization--audit)
18. [Reports & Output Formats](#18-reports--output-formats)
19. [Testing & Validation](#19-testing--validation)
20. [Performance Targets & Benchmarks](#20-performance-targets--benchmarks)
21. [Observability & Error Handling](#21-observability--error-handling)
22. [Development Workflow](#22-development-workflow)
23. [Roadmap](#23-roadmap)
24. [Limitations & Model Risk](#24-limitations--model-risk)
25. [Contributing & License](#25-contributing--license)
26. [References](#26-references)

---

## 1. Overview

Equilens answers two questions that sit at the heart of investing:

1. **What is this company worth?** (valuation)
2. **How much could I lose holding it, alone or in a portfolio?** (risk)

It takes company fundamentals and price history as input, runs a configurable set of valuation models and risk metrics, and produces a transparent, auditable output: every number can be traced back to the inputs, assumptions, and formulas that produced it.

**Who it is for:** financial analysts and portfolio managers who want an interactive, auditable alternative to fragile spreadsheets; finance students; and quantitative engineers.

**What makes it different from a spreadsheet:**

- **Zero-setup local browser UI (`equilens ui`) or central server (`equilens serve`):** analysts can drag-and-drop CSV/Excel files and adjust assumptions visually without touching YAML or a terminal, while quants and pipelines can automate runs via CLI, HTTP API, or Python/Excel integrations.
- **Reproducible by design:** every assumption lives in a versioned config or audit record, so any valuation or risk run can be reproduced bit for bit.
- **Native multi-core concurrency:** sensitivity grids, scenario runs, and 100k+ path Monte Carlo simulations execute in parallel across local or server CPU cores in seconds.
- **Validated math:** models are tested against closed-form solutions and independent reference implementations.
- **Emerging-market realities:** high inflation, currency denomination, and inflation-adjusted financials (IAS 29 / TMS 29) are first-class concerns, not afterthoughts.

---

## 2. Design Goals

| # | Goal | What it means in practice |
|---|------|---------------------------|
| 1 | **Correctness first** | Each model is tested against textbook closed forms and independent references before any optimization. |
| 2 | **Transparency** | Results carry a full "calculation trace": inputs, intermediate values, formulas applied. No black boxes. |
| 3 | **Reproducibility** | Same config + same data = same output, bit for bit, including Monte Carlo (seeded, deterministic across worker counts). |
| 4 | **Composable** | Valuation and risk are independent libraries; CLI, HTTP API, and the embedded Web UI are thin layers on top. |
| 5 | **Concurrent by design** | Heavy workloads (Monte Carlo, multi-ticker runs, sensitivity grids) use bounded worker pools and respect `context.Context`. |
| 6 | **Honest about uncertainty** | Valuation outputs are ranges and distributions, never a single "true" price. |
| 7 | **Single-binary portability** | Ships as a single self-contained Go binary (`CGO_ENABLED=0`) with the Web UI embedded via `go:embed`. |

---

## 3. Scope

### In scope

- Single-company intrinsic valuation (DCF, DDM, residual income, multiples).
- Sensitivity, scenario, and Monte Carlo analysis of valuation outputs.
- Single-asset and multi-asset portfolio risk metrics.
- Risk model validation (VaR backtesting).
- Local data ingestion (CSV/JSON) plus a pluggable provider interface.
- Interactive local-first Web UI (embedded SPA), CLI, stateless HTTP API (supporting Web, Excel add-ins, and Python/Jupyter workflows), and static report generation (table, JSON, CSV, Markdown, HTML).
- Two-mode security: zero-auth local execution (`127.0.0.1`) and enterprise server mode (OIDC SSO, scoped API keys, RBAC, and immutable audit logging).

### Out of scope (non-goals)

- Order execution, live trading, or broker integration.
- Real-time streaming market data.
- Price prediction or "buy/sell" signals.
- Derivatives pricing beyond what is needed for risk context (a possible future extension).
- Heavy native desktop wrappers (Electron, Wails, Qt). The visual layer is a lightweight Web SPA embedded into the Go binary via `go:embed`, serving both local single-user sessions and multi-user server deployments.
- Custom username/password databases or self-signup identity management (authentication is delegated to enterprise OIDC providers and scoped API keys).

---

## 4. Features at a Glance

### Valuation

| Module | Methods |
|--------|---------|
| Cost of capital | CAPM, optional country-risk and size premia, after-tax cost of debt, WACC, target vs. current capital structure |
| DCF | FCFF and FCFE, explicit forecast period, fade period, Gordon growth and exit-multiple terminal values, mid-year convention |
| DDM | Gordon growth, two-stage, H-model |
| Residual income | Book value plus discounted residual income |
| Relative valuation | P/E, P/B, EV/EBITDA, EV/Sales, EV/EBIT against peer sets, with outlier handling |
| Analysis | Sensitivity grids, bear/base/bull scenarios, Monte Carlo on assumptions, "football field" summary |
| Inflation handling | Real vs. nominal modeling, currency conversion of discount rates via inflation differentials |

### Risk

| Module | Methods |
|--------|---------|
| Returns and volatility | Simple and log returns, historical and EWMA volatility, rolling windows, annualization |
| Market risk | Beta (OLS, rolling), correlation and covariance matrices, shrinkage estimation |
| Value at Risk | Historical, parametric (normal), Cornish-Fisher, Monte Carlo |
| Tail risk | Expected Shortfall (CVaR), tail statistics, skewness and kurtosis |
| Performance | Sharpe, Sortino, Treynor, Calmar, Information ratio, tracking error |
| Drawdown | Maximum drawdown, drawdown duration, underwater curve |
| Decomposition | Marginal VaR, component VaR, risk contribution per position |
| Stress testing | Historical scenarios and user-defined shocks |
| Validation | VaR backtesting with Kupiec POF and Christoffersen independence tests |

---

## 5. Architecture

Equilens follows the standard institutional quantitative architecture: a **headless, stateless calculation core** exposed over a **versioned HTTP API** and **CLI**, paired with a **browser-based Web UI** embedded directly into the binary.

```mermaid
flowchart LR
    subgraph Clients["Clients & Interfaces"]
        UI[Web UI<br/>Embedded SPA]
        EX[Excel Add-in /<br/>Python SDK]
        CLI[CLI<br/>Batch & UI Launcher]
    end

    subgraph Gateway["API & Security Layer"]
        MW[Auth & Audit Middleware<br/>Local None / OIDC SSO / API Key]
        API[HTTP API<br/>Sync & 202 Async Jobs]
        REP[Report Generator<br/>Table, JSON, CSV, MD, HTML]
    end

    subgraph Core["Headless Core (Pure Libraries)"]
        DATA[Data Layer<br/>Providers, Cache, Validation]
        VAL[Valuation Engine]
        RISK[Risk Engine]
        PORT[Portfolio Module]
        MATH[mathx & fin<br/>Stats, RNG, Linalg, Types]
    end

    subgraph Sources["Inputs & Identity"]
        FILES[CSV / JSON / YAML]
        EXT[HTTP Data Provider]
        IDP[Enterprise IdP<br/>Entra ID / Okta / Google / Keycloak]
    end

    UI --> MW
    EX --> MW
    MW --> API
    IDP -.->|JWKS / OIDC| MW
    CLI -->|equilens ui| API
    CLI -->|batch runs| VAL
    CLI -->|batch runs| RISK

    API --> VAL
    API --> RISK
    API --> PORT
    API --> REP

    FILES --> DATA
    EXT --> DATA
    DATA --> VAL
    DATA --> RISK
    RISK --> PORT

    VAL --> MATH
    RISK --> MATH
    PORT --> MATH
    VAL --> REP
    RISK --> REP
    PORT --> REP
```

**Layering rules**

- `valuation`, `risk`, and `portfolio` never import `cli`, `api`, `auth`, `ui`, or `report`.
- All packages depend on `mathx` and `fin` (core types); nothing in the core depends on transport, UI, or identity layers.
- Every public function that can take time accepts a `context.Context` as its first argument.
- Models are pure: given the same inputs they return the same outputs and perform no I/O.

---

## 6. Repository Layout

```
equilens/
├── cmd/
│   └── equilens/
│       └── main.go                 # entrypoint, wires CLI, UI launcher, and HTTP server
├── web/                            # React + TypeScript SPA source (interactive UI)
│   ├── src/
│   ├── package.json
│   └── vite.config.ts
├── internal/
│   ├── config/                     # YAML loading, validation, defaults (run & server)
│   ├── auth/                       # OIDC JWT/JWKS verifier, API key auth, RBAC, audit log
│   ├── ui/                         # go:embed static asset handler & local browser launcher
│   ├── data/
│   │   ├── provider.go             # DataProvider interface
│   │   ├── csvprovider/            # local CSV/JSON implementation
│   │   ├── httpprovider/           # optional remote provider, rate-limited
│   │   ├── cache/                  # on-disk and in-memory caching
│   │   └── validate/               # sanity checks, gap and outlier detection
│   ├── fin/                        # core types: Money, Rate, Period, TimeSeries
│   ├── mathx/
│   │   ├── stats/                  # mean, variance, quantiles, skew, kurtosis
│   │   ├── dist/                   # normal, t, chi-square helpers (via gonum)
│   │   ├── rng/                    # seeded, splittable RNG streams
│   │   └── linalg/                 # Cholesky, covariance, shrinkage wrappers
│   ├── valuation/
│   │   ├── wacc/
│   │   ├── dcf/
│   │   ├── ddm/
│   │   ├── residual/
│   │   ├── multiples/
│   │   ├── sensitivity/
│   │   ├── scenario/
│   │   └── montecarlo/
│   ├── risk/
│   │   ├── returns/
│   │   ├── volatility/
│   │   ├── beta/
│   │   ├── covariance/
│   │   ├── var/                    # historical, parametric, CF, MC
│   │   ├── es/
│   │   ├── drawdown/
│   │   ├── ratios/
│   │   ├── stress/
│   │   ├── attribution/            # marginal and component VaR
│   │   └── backtest/               # Kupiec, Christoffersen
│   ├── portfolio/                  # weights, aggregation, optimization
│   ├── report/                     # table, json, csv, markdown, html templates
│   ├── api/                        # HTTP handlers, async job runner, middleware
│   └── cli/                        # cobra commands (value, risk, ui, serve, data, explain)
├── pkg/
│   └── equilens/                   # stable, public facade over internal packages
├── testdata/
│   ├── fundamentals/               # synthetic financial statements
│   ├── prices/                     # synthetic price series
│   └── golden/                     # expected outputs for golden-file tests
├── examples/
│   ├── config.valuation.yaml
│   ├── config.risk.yaml
│   ├── server.yaml
│   └── notebook-crosscheck/        # Python scripts used to cross-validate results
├── docs/
│   ├── methodology.md              # every formula, assumption, and reference
│   ├── validation.md               # how each module was verified
│   ├── openapi.yaml                # OpenAPI 3.0 specification
│   ├── adr/                        # architecture decision records
│   └── images/
├── scripts/                        # benchmark and fixture-generation helpers
├── .github/workflows/ci.yml
├── .golangci.yml
├── Dockerfile
├── Makefile
├── go.mod
├── LICENSE
└── README.md
```

---

## 7. Data Layer

### 7.1 Core types

```go
type PricePoint struct {
    Date     time.Time
    Open     float64
    High     float64
    Low      float64
    Close    float64
    AdjClose float64 // adjusted for splits and dividends
    Volume   float64
}

type Fundamentals struct {
    Ticker        string
    Currency      string          // reporting currency
    Periods       []FinancialPeriod
    SharesOut     float64         // basic
    DilutedShares float64
    Inflation     InflationBasis  // nominal | inflation-adjusted (e.g. IAS 29)
}

type FinancialPeriod struct {
    FiscalYear                                    int
    Revenue, EBITDA, EBIT, NetIncome              float64
    DandA, CapEx, ChangeNWC                       float64
    Cash, Debt, MinorityInterest, PreferredEquity float64
    BookValueEquity                               float64
    DividendsPerShare                             float64
}
```

### 7.2 Provider interface

```go
type DataProvider interface {
    Prices(ctx context.Context, ticker string, from, to time.Time) ([]PricePoint, error)
    Fundamentals(ctx context.Context, ticker string) (*Fundamentals, error)
    Benchmark(ctx context.Context, symbol string, from, to time.Time) ([]PricePoint, error)
}
```

Providers shipped in the repository:

| Provider | Purpose |
|----------|---------|
| `csvprovider` | Reads user-supplied CSV/JSON files (or files uploaded via Web UI). Default and fully offline. |
| `httpprovider` | Skeleton for any REST data source: retries, backoff with jitter, per-host rate limiting, `context` cancellation. |

> **Data licensing note:** Equilens ships only **synthetic** fixtures. Market data from exchanges and vendors is usually license-restricted, so users supply their own data through a provider or local file upload. This keeps the repository clean and the tests deterministic.

### 7.3 Validation pipeline

Before any model runs, input data passes through `data/validate`:

- Missing trading days and gap detection against a calendar.
- Outlier flags (returns beyond a configurable number of standard deviations, plus split-like jumps).
- Corporate-action consistency (adjusted vs. unadjusted close).
- Fundamentals sanity checks: balance sheet identities, negative revenue, share count discontinuities.
- Currency and unit consistency (thousands vs. millions).

Each issue carries a severity (`info`, `warn`, `error`); `error` aborts the run, `warn` is attached to the final report.

### 7.4 Caching

- Content-addressed on-disk cache keyed by provider, ticker, and date range.
- In-memory LRU in front of it for API/UI mode.
- Cache entries record the fetch timestamp and are included in the report for auditability.

---

## 8. Valuation Engine

### 8.1 Conventions

- Cash flows are indexed by period `t = 1..N`. Default valuation date is configurable.
- All models return a `ValuationResult`:

```go
type ValuationResult struct {
    Method          string
    EnterpriseValue float64
    EquityValue     float64
    PerShare        float64
    Currency        string
    Assumptions     map[string]any
    Trace           []TraceStep    // ordered, human-readable calculation steps
    Warnings        []string
}
```

- The **trace** records each intermediate quantity (e.g. "PV of FCFF year 3 = ...") so any number can be audited.

### 8.2 Cost of capital (`valuation/wacc`)

**Cost of equity (CAPM, with optional premia):**

$$r_e = r_f + \beta \cdot ERP + CRP + SP$$

where `r_f` is the risk-free rate, `ERP` the equity risk premium, `CRP` an optional country risk premium, and `SP` an optional size premium.

**After-tax cost of debt:**

$$r_d^{after} = r_d \cdot (1 - t)$$

**WACC:**

$$WACC = \frac{E}{D+E} r_e + \frac{D}{D+E} r_d (1 - t)$$

Features:

- Target capital structure or current market-value structure (selectable).
- Beta input: raw regression beta, Blume-adjusted beta, or **unlevered peer beta re-levered** to the target structure (Hamada).
- Validation: `WACC > g` is enforced for every terminal value calculation.

### 8.3 Discounted Cash Flow (`valuation/dcf`)

**Free cash flow to the firm:**

$$FCFF = EBIT(1 - t) + D\&A - CapEx - \Delta NWC$$

**Free cash flow to equity:**

$$FCFE = FCFF - Interest(1 - t) + NetBorrowing$$

**Enterprise value:**

$$EV = \sum_{t=1}^{N} \frac{FCFF_t}{(1 + WACC)^t} + \frac{TV_N}{(1 + WACC)^N}$$

**Terminal value options:**

| Method | Formula |
|--------|---------|
| Gordon growth | $TV_N = \dfrac{FCFF_N (1+g)}{WACC - g}$ |
| Exit multiple | $TV_N = EBITDA_N \times \text{multiple}$ |

**Equity bridge:**

```
Equity value = EV
             - Debt
             - Minority interest
             - Preferred equity
             + Cash and equivalents
             + Non-operating assets
Per-share    = Equity value / Diluted shares
```

Capabilities:

- **Forecast drivers:** revenue growth path, EBIT margin path, tax rate, capex/sales, D&A/capex, NWC/sales. Each can be a constant, a vector, or a linear fade between two values.
- **Three-phase growth:** explicit forecast, fade period, terminal.
- **Mid-year convention** toggle (discount exponent becomes `t - 0.5`).
- **Implied metrics:** terminal value share of EV, implied exit multiple from Gordon TV, implied perpetual growth from exit multiple (the two TV methods cross-check each other).
- **Sanity warnings:** terminal growth above long-run nominal GDP proxy, reinvestment rate inconsistent with growth (`g = ROIC × reinvestment rate`), TV above a configurable share of EV.

### 8.4 Dividend Discount Models (`valuation/ddm`)

| Model | Formula |
|-------|---------|
| Gordon | $P_0 = \dfrac{D_1}{r - g}$ |
| Two-stage | $P_0 = \sum_{t=1}^{n}\dfrac{D_t}{(1+r)^t} + \dfrac{D_{n+1}}{(r-g_L)(1+r)^n}$ |
| H-model | $P_0 = \dfrac{D_0 (1+g_L) + D_0 H (g_S - g_L)}{r - g_L}$ |

Intended for mature dividend-paying companies; the tool warns when payout ratio is near zero or volatile.

### 8.5 Residual Income (`valuation/residual`)

$$V_0 = B_0 + \sum_{t=1}^{N} \frac{RI_t}{(1+r_e)^t} + \frac{TV_{RI}}{(1+r_e)^N}, \qquad RI_t = NI_t - r_e \cdot B_{t-1}$$

Useful for financial companies where FCFF is poorly defined; requires clean-surplus checks (reported in warnings).

### 8.6 Relative Valuation (`valuation/multiples`)

- Peer set supplied as a file, UI table, or config block.
- Multiples: P/E, P/B, EV/EBITDA, EV/EBIT, EV/Sales (trailing and forward).
- Statistics: mean, **median**, trimmed mean, interquartile range. Median is the default to resist outliers.
- Outlier policy: negative or undefined multiples excluded and logged; optional winsorization.
- Output: implied value per share at the 25th, 50th, and 75th percentile of the peer distribution.
- Optional regression-based multiples (multiple vs. growth/margin) for peer sets large enough.

### 8.7 Sensitivity Analysis (`valuation/sensitivity`)

Two-way grids evaluated in parallel:

- WACC × terminal growth
- WACC × exit multiple
- Revenue growth × EBIT margin
- Any two numeric assumptions via config or UI

One-way **tornado analysis**: each assumption is flexed ±X% while others stay fixed; results are ranked by impact on value per share. This answers "which assumption actually matters?"

### 8.8 Scenario Analysis (`valuation/scenario`)

Named scenarios (bear, base, bull, or custom) override sets of assumptions:

```yaml
scenarios:
  bear: { revenue_growth: [0.04, 0.03, 0.03], ebit_margin: 0.12, terminal_growth: 0.025 }
  base: { revenue_growth: [0.08, 0.07, 0.06], ebit_margin: 0.16, terminal_growth: 0.03 }
  bull: { revenue_growth: [0.12, 0.10, 0.08], ebit_margin: 0.19, terminal_growth: 0.035 }
  weights: { bear: 0.25, base: 0.50, bull: 0.25 }
```

Output includes the probability-weighted expected value per share.

### 8.9 Monte Carlo Valuation (`valuation/montecarlo`)

Instead of point estimates, assumptions are sampled from distributions:

| Assumption | Typical distribution |
|------------|----------------------|
| Revenue growth | Normal or truncated normal |
| EBIT margin | Triangular or beta |
| WACC | Normal, truncated |
| Terminal growth | Triangular |
| Exit multiple | Lognormal |

Features:

- Correlated assumptions via a correlation matrix (Cholesky decomposition).
- Draws with `WACC <= g` are rejected and counted; the rejection rate is reported.
- Output: histogram of value per share, mean, median, standard deviation, percentiles (5/25/50/75/95), probability that intrinsic value exceeds the market price.
- 100k+ simulations in parallel; deterministic results regardless of worker count (see [Concurrency Model](#11-concurrency-model)).

### 8.10 High-Inflation and Currency Handling

Emerging-market valuation has pitfalls that generic tools ignore. Equilens treats them explicitly:

- **Consistency rule:** nominal cash flows are discounted with nominal rates; real cash flows with real rates. Mixing them is rejected by validation.
- **Fisher relation:**

$$1 + r_{nominal} = (1 + r_{real})(1 + \pi)$$

- **Currency conversion of discount rates** via inflation differentials:

$$1 + r_{TRY} = (1 + r_{USD}) \cdot \frac{1 + \pi_{TRY}}{1 + \pi_{USD}}$$

  This allows valuing a local-currency business with a hard-currency cost of capital (and vice versa) without silently mixing currencies.
- **Inflation-adjusted financial statements** (such as IAS 29 / TMS 29 reporting): the input model carries an `InflationBasis` flag. Mixing adjusted historical figures with unadjusted forecasts triggers a warning, and ratio-based drivers are computed on a consistent basis.
- **Country risk premium** as an explicit, separately reported component of the cost of equity.

### 8.11 Football Field Summary

All methods are combined into a single range chart and table (low / base / high per method), alongside the current market price. This is the headline output of a valuation run.

---

## 9. Risk Engine

### 9.1 Returns

- Simple: $r_t = \dfrac{P_t}{P_{t-1}} - 1$
- Log: $r_t = \ln\dfrac{P_t}{P_{t-1}}$
- Aggregation across horizons, calendar alignment of multiple series, and handling of non-synchronous trading days (forward-fill with explicit logging).

### 9.2 Volatility

- **Historical:** sample standard deviation, annualized by $\sigma_{ann} = \sigma_{daily}\sqrt{252}$ (trading days configurable).
- **EWMA** (RiskMetrics style):

$$\sigma_t^2 = \lambda\,\sigma_{t-1}^2 + (1-\lambda)\,r_{t-1}^2, \qquad \lambda = 0.94 \text{ (default)}$$

- **Rolling windows** with configurable length and minimum observations.
- Optional Parkinson / Garman-Klass range-based estimators when OHLC data is available.

### 9.3 Beta and Correlation

$$\beta_i = \frac{Cov(r_i, r_m)}{Var(r_m)}$$

- OLS regression beta with standard error, R², and confidence interval.
- Rolling beta and beta stability diagnostics.
- Blume adjustment: $\beta_{adj} = 0.67\,\beta_{raw} + 0.33$.
- Correlation and covariance matrices with optional **Ledoit-Wolf shrinkage** for stability when the number of assets is large relative to observations.

### 9.4 Value at Risk (`risk/var`)

VaR at confidence level $1-\alpha$ over horizon $h$: the loss threshold exceeded with probability $\alpha$.

| Method | Description | Strengths | Weaknesses |
|--------|-------------|-----------|------------|
| **Historical** | Empirical quantile of past portfolio returns | No distribution assumption | Backward-looking, needs long history |
| **Parametric (normal)** | $VaR = -(\mu + z_\alpha \sigma) \cdot V$ | Fast, analytic, decomposable | Understates fat tails |
| **Cornish-Fisher** | Adjusts the normal quantile for skewness and kurtosis | Captures some tail shape | Unstable for extreme moments |
| **Monte Carlo** | Simulated correlated returns | Flexible, handles nonlinearity | Compute-heavy, model-dependent |

- Horizon scaling via $\sqrt{h}$ for parametric methods (with a documented caveat); overlapping-window historical methods for multi-day VaR.
- Multiple confidence levels per run (e.g. 95%, 99%).
- Monte Carlo price paths use geometric Brownian motion:

$$S_{t+\Delta t} = S_t \exp\!\Big[\big(\mu - \tfrac{1}{2}\sigma^2\big)\Delta t + \sigma\sqrt{\Delta t}\,Z\Big]$$

  with correlated shocks from a Cholesky factor of the covariance matrix. Student-t innovations are available for fat tails.

### 9.5 Expected Shortfall (`risk/es`)

The average loss in the worst $\alpha$ fraction of outcomes:

$$ES_\alpha = -\mathbb{E}[\,r \mid r \le -VaR_\alpha\,]$$

- Historical, parametric (normal closed form), and Monte Carlo variants.
- Always reported next to VaR: VaR says where the tail starts, ES says how bad it gets.

### 9.6 Drawdown (`risk/drawdown`)

$$DD_t = \frac{\max_{s\le t} V_s - V_t}{\max_{s\le t} V_s}$$

- Maximum drawdown, drawdown duration, recovery time.
- Full underwater curve and top-N drawdown episodes with start, trough, and recovery dates.

### 9.7 Performance Ratios (`risk/ratios`)

| Ratio | Formula |
|-------|---------|
| Sharpe | $\dfrac{R_p - R_f}{\sigma_p}$ |
| Sortino | $\dfrac{R_p - R_f}{\sigma_{downside}}$ |
| Treynor | $\dfrac{R_p - R_f}{\beta_p}$ |
| Calmar | $\dfrac{CAGR}{MaxDD}$ |
| Information ratio | $\dfrac{R_p - R_b}{TE}$ |
| Tracking error | $\sigma(r_p - r_b)$ |

Risk-free rate can be a constant or a time series.

### 9.8 Risk Decomposition (`risk/attribution`)

For portfolio volatility $\sigma_p = \sqrt{w^\top \Sigma w}$:

- **Marginal contribution:** $\dfrac{\partial \sigma_p}{\partial w_i} = \dfrac{(\Sigma w)_i}{\sigma_p}$
- **Component contribution:** $w_i \cdot \dfrac{\partial \sigma_p}{\partial w_i}$, which sums to $\sigma_p$ (Euler allocation).
- Same decomposition for parametric VaR.
- Answers: "Which position is driving my risk?"

### 9.9 Stress Testing (`risk/stress`)

- **Historical scenarios:** replay a defined historical window against current weights.
- **Hypothetical shocks:** user-defined factor shocks (e.g. equity index −20%, currency −15%, rates +300 bp) mapped to assets through betas.
- **Reverse stress test:** find the smallest shock of a given form that produces a target loss.

### 9.10 VaR Backtesting (`risk/backtest`)

A VaR model is only useful if it is right. Equilens tests its own models:

- **Exception counting:** days where the realized loss exceeded VaR, compared with the expected count.
- **Kupiec proportion-of-failures (POF) test** for unconditional coverage:

$$LR_{POF} = -2\ln\!\left[(1-p)^{T-x}\,p^{x}\right] + 2\ln\!\left[\left(1-\tfrac{x}{T}\right)^{T-x}\left(\tfrac{x}{T}\right)^{x}\right] \sim \chi^2(1)$$

- **Christoffersen independence test** for exception clustering.
- Basel-style traffic-light zone classification as a readable summary.
- Rolling out-of-sample backtest harness that re-estimates the model at each step (no lookahead).

---

## 10. Portfolio Module

- Portfolio definition by positions (shares) or weights, in a single base currency.
- Aggregation of position-level metrics to portfolio level through the covariance matrix.
- **Optional optimization (stretch goal):** minimum-variance portfolio, maximum-Sharpe portfolio, efficient frontier with long-only and weight-cap constraints, risk-parity weights.
- Rebalancing simulation with transaction cost assumption.

---

## 11. Concurrency Model

Go's concurrency is a core reason to build this in Go. The design rules:

| Workload | Pattern |
|----------|---------|
| Monte Carlo (valuation and VaR) | Bounded worker pool; simulations split into fixed-size **chunks**, one RNG stream per chunk |
| Sensitivity grids | Fan-out across grid cells, fan-in into a pre-sized result slice (no mutex needed) |
| Multi-ticker runs | `errgroup` with a concurrency limit |
| Data fetching | Per-host rate limiter, retry with exponential backoff and jitter |

**Determinism with concurrency.** Monte Carlo results must not depend on how many workers ran. The approach:

1. Derive a **per-chunk seed** from `(master seed, chunk index)` using a splittable generator (PCG / SplitMix).
2. Each chunk is computed independently and written to its own slot in a results array.
3. Final aggregation happens in chunk order.

Result: `--workers 1` and `--workers 16` produce identical outputs.

**Other rules**

- Every long-running function honors `ctx.Done()`.
- No shared mutable state between workers; results are returned by value or written to disjoint slice indices.
- A single bad input (one failing ticker) must not cancel the rest of a batch unless `--fail-fast` is set.
- The entire test suite runs under `go test -race`.

---

## 12. Numerical Considerations

- **Floating point:** `float64` throughout the models. Money values are formatted for display at the report layer, not computed in decimals. Rationale is recorded in `docs/adr/0002-float64-vs-decimal.md`.
- **Summation:** Kahan (compensated) summation for long series.
- **Variance:** Welford's online algorithm for numerical stability.
- **Covariance matrices:** checked for symmetry and positive semi-definiteness; nearest-PSD repair or shrinkage applied when a Cholesky factorization fails, with a warning.
- **Tolerances:** comparison helpers with documented absolute and relative tolerances, never raw `==` on floats in tests.
- **Edge cases handled explicitly:** zero or negative cash flows, WACC ≤ g, empty or one-point series, constant series (zero variance), NaN/Inf propagation, negative book values.

---

## 13. Configuration

Analysis runs and server deployments are defined in YAML so every configuration is versioned, validated, and reproducible.

```yaml
# examples/config.valuation.yaml
run:
  name: "ACME Corp valuation"
  valuation_date: 2026-12-31
  currency: TRY
  seed: 42
  workers: 8

company:
  ticker: ACME
  fundamentals: ./testdata/fundamentals/acme.json

cost_of_capital:
  risk_free: 0.30
  equity_risk_premium: 0.065
  country_risk_premium: 0.04
  beta: { source: peers, relever_to_target: true }
  pre_tax_cost_of_debt: 0.38
  tax_rate: 0.25
  capital_structure: { mode: target, debt_to_capital: 0.30 }

dcf:
  forecast_years: 5
  fade_years: 5
  mid_year_convention: true
  drivers:
    revenue_growth: [0.35, 0.30, 0.25, 0.20, 0.18]
    ebit_margin: { start: 0.14, end: 0.17, path: linear }
    capex_to_sales: 0.06
    nwc_to_sales: 0.10
  terminal:
    method: gordon            # gordon | exit_multiple | both
    growth: 0.20              # nominal, local currency
    exit_multiple: 6.5

relative:
  peers: ./testdata/fundamentals/peers.csv
  multiples: [pe, ev_ebitda, pb]
  statistic: median

sensitivity:
  grids:
    - { x: wacc, y: terminal_growth, x_step: 0.01, y_step: 0.005, steps: 5 }
  tornado: { assumptions: [wacc, terminal_growth, ebit_margin, revenue_growth], flex: 0.10 }

monte_carlo:
  simulations: 100000
  distributions:
    wacc: { dist: normal, mean: 0.34, sd: 0.02 }
    terminal_growth: { dist: triangular, min: 0.15, mode: 0.20, max: 0.25 }
  correlations:
    - { a: wacc, b: terminal_growth, rho: -0.3 }

output:
  formats: [table, json, html]
  directory: ./out
```

```yaml
# examples/config.risk.yaml
run: { seed: 7, workers: 8 }

portfolio:
  base_currency: TRY
  positions:
    - { ticker: AAA, weight: 0.40 }
    - { ticker: BBB, weight: 0.35 }
    - { ticker: CCC, weight: 0.25 }
  benchmark: INDEX

risk:
  window: { start: 2023-01-02, end: 2026-11-30 }
  confidence_levels: [0.95, 0.99]
  horizon_days: 1
  volatility: { method: ewma, lambda: 0.94, trading_days: 252 }
  covariance: { estimator: ledoit_wolf }
  var_methods: [historical, parametric, cornish_fisher, monte_carlo]
  monte_carlo: { simulations: 200000, innovations: student_t, dof: 5 }
  risk_free: 0.30
  stress:
    - { name: "Equity -20%", shocks: { INDEX: -0.20 } }
  backtest: { enabled: true, estimation_window: 500 }
```

```yaml
# examples/server.yaml
server:
  addr: ":8080"
  serve_ui: true
  auth:
    mode: "oidc" # "none" for local mode (127.0.0.1), "oidc" for enterprise server mode
    oidc:
      issuer_url: "[https://login.microsoftonline.com/](https://login.microsoftonline.com/)<tenant-id>/v2.0"
      audience: "api://equilens"
      role_claim: "roles"
    api_keys:
      - name: "excel-addin-prod"
        key_hash: "sha256:9f86d081884c7d659a2feaa0c55ad015a3bf4f1b2b0b822cd15d6c15b0f00a08"
        org_id: "acme-capital"
        role: "analyst"
  audit:
    enabled: true
    sink: "./out/audit.jsonl" # or PostgreSQL / object store in production
```

Validation: unknown keys are rejected, ranges are checked (e.g. weights sum to 1 ± tolerance), and errors point to the exact YAML line.

---

## 14. Deployment Modes & Web UI

Financial analysts rarely work in terminals or hand-edit YAML files. Equilens bridges the gap between quantitative engineering and day-to-day financial workflows by packaging a React/TypeScript SPA directly inside the Go binary via `go:embed` and supporting two distinct operating modes:

### 14.1 Local-First Mode (`equilens ui`) — For Individual Analysts

- **Zero-setup launch:** Running `equilens ui` (or double-clicking the compiled binary on Windows/macOS) starts the Go engine on `127.0.0.1` and automatically opens the interactive Web UI in the user's default browser.
- **No terminal or YAML required:** Analysts drag-and-drop CSV/JSON financial statements, adjust WACC, growth drivers, or portfolio weights via interactive forms and sliders, and inspect live football field charts, sensitivity heatmaps, and Monte Carlo distributions.
- **Full privacy & native CPU speed:** Company projections and portfolio positions never leave the user's machine, while 100k+ simulation runs utilize all local CPU cores directly via Go worker pools.
- **No login friction:** Authentication is disabled (`auth.mode: none`) because the server binds strictly to loopback (`127.0.0.1`).

### 14.2 Enterprise Server Mode (`equilens serve`) — For Institutions

- **Centralized deployment:** IT/DevOps deploys the stateless container image (`equilens serve --config server.yaml`) behind corporate HTTPS (e.g., `https://risk.company.com`).
- **Web Portal for PMs & Risk Committees:** Analysts and portfolio managers sign in via corporate SSO in their browser and use the exact same interactive Web UI backed by `/v1/...` endpoints.
- **Excel & Python/Jupyter Bridge:** Because analysts rely heavily on spreadsheets, thin Excel add-ins (Office.js / custom functions) or Python notebooks can call the HTTP API directly using scoped API keys to pull DCF or VaR metrics into cells.
- **Scheduled Batch Jobs:** End-of-day (EOD) portfolio risk, stress tests, and rolling VaR backtests run automatically via Airflow or Kubernetes CronJobs invoking the CLI or async API endpoints.

| User Persona | Primary Interface | Execution Mode | Auth Mechanism |
| :--- | :--- | :--- | :--- |
| **Individual Financial Analyst** | Local browser (`http://127.0.0.1:8080`) | `equilens ui` (Local-First) | Disabled (`none`) |
| **Corporate Analyst / PM** | Corporate Web Portal & Excel Add-in | `equilens serve` (Server) | Enterprise SSO (OIDC) / API Key |
| **Quantitative Analyst (Quant)** | Python / Jupyter or Terminal | CLI or HTTP API | API Key / Local |
| **Scheduled EOD Pipeline** | Headless CronJob / Airflow | CLI (`equilens risk ...`) | Scoped API Key |

---

## 15. CLI Usage

```bash
# Build (embeds pre-built Web UI assets into single binary)
make build            # produces ./bin/equilens

# Interactive Web UI (Local-First Mode, auto-opens browser on 127.0.0.1)
equilens ui
equilens ui --addr 127.0.0.1:8080 --no-open

# Enterprise Server Mode (HTTP API + Web Portal with OIDC / API Key auth)
equilens serve --addr :8080 --config examples/server.yaml

# Headless Valuation (CLI)
equilens value --config examples/config.valuation.yaml
equilens value --config cfg.yaml --method dcf --format json --out ./out
equilens value --config cfg.yaml --sensitivity --monte-carlo

# Headless Risk (CLI)
equilens risk --config examples/config.risk.yaml
equilens risk var     --config cfg.yaml --method historical --confidence 0.99
equilens risk backtest --config cfg.yaml --method parametric
equilens risk stress  --config cfg.yaml --scenario "Equity -20%"

# Utilities
equilens data validate --provider csv --path ./testdata/prices
equilens explain --run ./out/run-2026-12-05.json   # prints the calculation trace
equilens version
```

**Global flags:** `--config`, `--format {table,json,csv,md,html}`, `--out`, `--seed`, `--workers`, `--timeout`, `--verbose`, `--fail-fast`.

**Illustrative output** (synthetic data, values shown only to demonstrate the format):

```
Valuation: ACME Corp                          Currency: TRY   Date: 2026-12-31
────────────────────────────────────────────────────────────────────────────
Method              Low        Base       High       vs. Market
DCF (Gordon)        ...        ...        ...        ...
DCF (Exit multiple) ...        ...        ...        ...
EV/EBITDA (peers)   ...        ...        ...        ...
P/E (peers)         ...        ...        ...        ...
Monte Carlo (P5/P50/P95)  ... / ... / ...

Terminal value share of EV: ..%     Implied exit multiple: ..x
Warnings: 1  (terminal growth exceeds configured ceiling)
```

---

## 16. HTTP API

The HTTP API powers the embedded Web UI, Excel add-ins, Python notebooks, and automated pipelines.

| Method | Endpoint | Description |
|--------|----------|-------------|
| `GET`  | `/` | Serves the embedded Web UI SPA (when `serve_ui: true`) |
| `POST` | `/v1/valuations` | Run a valuation from a JSON body (same schema as YAML) |
| `POST` | `/v1/risk/var` | Compute VaR/ES for a portfolio |
| `POST` | `/v1/risk/backtest` | Run VaR backtest |
| `POST` | `/v1/risk/stress` | Run stress scenarios |
| `GET`  | `/v1/runs/{id}` | Fetch a stored result and its calculation trace |
| `GET`  | `/healthz` | Liveness probe (unauthenticated) |
| `GET`  | `/readyz` | Readiness probe (unauthenticated) |
| `GET`  | `/metrics` | Prometheus metrics |

Design notes:

- Long jobs (large Monte Carlo) return `202 Accepted` with a run ID; clients poll `/v1/runs/{id}`.
- In server mode, all `/v1/*` endpoints require either `Authorization: Bearer <OIDC_JWT>` or `X-API-Key: <KEY>`.
- Request timeouts and body size limits enforced; per-client rate limiting middleware.
- Structured error responses with machine-readable codes.
- OpenAPI 3.0 specification in `docs/openapi.yaml`.

Example request:

```bash
curl -X POST localhost:8080/v1/risk/var \
  -H 'Content-Type: application/json' \
  -H 'X-API-Key: eql_live_example_key' \
  -d '{
        "positions": [{"ticker":"AAA","weight":0.6},{"ticker":"BBB","weight":0.4}],
        "confidence_levels": [0.95, 0.99],
        "methods": ["historical","parametric"],
        "horizon_days": 1
      }'
```

---

## 17. Authentication, Authorization & Audit

Equilens avoids embedding a custom password database or self-signup flow. Security adapts cleanly to the deployment mode:

### 17.1 Authentication Modes

1. **Local Mode (`auth.mode: "none"`):** Used automatically by `equilens ui` and local CLI runs. Binds strictly to `127.0.0.1` and injects an implicit `"local-user"` identity into `context.Context`. The operating system user session is the security boundary.
2. **Enterprise SSO (`auth.mode: "oidc"`):** Used in `equilens serve` deployments. Human users authenticate against their institution's Identity Provider (**Microsoft Entra ID**, **Okta**, **Google Workspace**, or **Keycloak**) via OpenID Connect (OIDC). The Web UI attaches the short-lived JWT (`Authorization: Bearer <token>`), and Go middleware verifies signatures statelessly against the IdP's JWKS endpoint.
3. **Machine-to-Machine (`X-API-Key`):** Non-interactive clients (Excel add-ins, Python scripts, Airflow/CronJobs) authenticate with scoped API keys. Only **SHA-256 hashes** of keys are stored in configuration or storage—never plaintext secrets.

### 17.2 Authorization & Data Isolation

In multi-user and institutional environments, authorization is enforced across two dimensions:

- **Tenant Isolation (`org_id`):** Every authenticated principal carries an organization identifier (`org_id`), isolating stored runs, cached datasets, and configurations between tenants.
- **Role-Based Access Control (RBAC) & Portfolio Scope:** Permissions restrict both actions and accessible portfolios/desks:

| Role | Permitted Actions | Data Access Scope |
| :--- | :--- | :--- |
| **Quant / Risk Analyst** | Run valuations and VaR, edit assumptions/shocks, trigger Monte Carlo | Assigned desks and company datasets |
| **Portfolio Manager (PM)** | Inspect component risk attribution and valuation ranges, run stress tests | Managed portfolios/funds only |
| **Risk Committee / Auditor** | Read-only access to completed runs, assumptions, and calculation traces | All approved runs (no mutation rights) |
| **System Admin** | Manage data providers, API keys, OIDC settings, and role mappings | System configuration |

### 17.3 Immutable Audit Trail

To meet institutional governance and regulatory audit standards, every `/v1/*` calculation request records an immutable audit entry containing:

- Principal identity (`user_id`, `org_id`, auth method) and timestamp.
- SHA-256 hashes of the input configuration and underlying price/fundamental datasets.
- Random seed, worker count, and software version.
- The full `Trace` output so any valuation or VaR figure can be independently verified after the fact.

---

## 18. Reports & Output Formats

While the embedded Web UI provides live interactive exploration, Equilens also exports self-contained artifacts for sharing, version control, and offline review:

| Format | Use |
|--------|-----|
| `table` | Terminal-friendly summary |
| `json` | Machine-readable, includes full trace, audit metadata, and hashes |
| `csv` | Grids and time series for direct import into Excel |
| `md` | Paste into Obsidian notes, documentation, or pull requests |
| `html` | Self-contained static report with embedded charts |

The static HTML report contains:

1. Executive summary and football field chart
2. Assumptions table (with source of each)
3. DCF breakdown by year
4. Sensitivity heatmap and tornado chart
5. Monte Carlo histogram with percentile markers
6. Risk dashboard: VaR/ES by method, drawdown chart, correlation heatmap, risk contribution bars
7. Backtest results with exception markers
8. Data quality warnings and model limitations
9. Reproducibility footer: config hash, data hashes, seed, version, timestamp

---

## 19. Testing & Validation

Testing is a first-class feature here, because financial code that is "probably right" is not acceptable.

### 19.1 Test layers

| Layer | Approach |
|-------|----------|
| **Unit** | Table-driven tests for every formula, including edge cases |
| **Closed-form checks** | Compare numerical results with analytic ones: Gordon growth value, perpetuity PV, normal-distribution VaR, GBM moments |
| **Golden files** | Full-run outputs on synthetic datasets stored in `testdata/golden`; changes must be reviewed deliberately |
| **Cross-validation** | Independent Python (NumPy/SciPy) scripts in `examples/notebook-crosscheck` reproduce key numbers; agreement within documented tolerance |
| **Property-based** | Invariants such as: VaR is monotonic in confidence level; ES ≥ VaR; component risks sum to total; value falls when WACC rises; covariance matrices are symmetric PSD |
| **Statistical** | Monte Carlo estimates converge to analytic values within confidence bounds; seeds give identical output across worker counts |
| **Fuzz** | Parsers (CSV, JSON, YAML config) fuzzed with `go test -fuzz` |
| **Concurrency** | Entire suite under `-race`; stress tests with many goroutines and cancellation mid-run |
| **Integration** | End-to-end CLI, HTTP API, OIDC/API-key middleware, and embedded UI asset tests |
| **Backtest self-test** | Simulate returns from a known distribution, confirm the VaR backtest accepts a correct model and rejects a wrong one |

### 19.2 Coverage and quality gates

- Target: **≥ 85% statement coverage** on `valuation/` and `risk/`.
- CI fails on: lint errors, data races, coverage regressions, benchmark regressions beyond a threshold.

### 19.3 Validation report

`docs/validation.md` lists, per module: what was verified, against what reference, the tolerance used, and known discrepancies. This is the evidence that the numbers can be trusted.

---

## 20. Performance Targets & Benchmarks

Targets on a typical laptop (to be confirmed and recorded in `docs/benchmarks.md` once measured):

| Workload | Target |
|----------|--------|
| Single DCF valuation | < 1 ms |
| 10×10 sensitivity grid | < 10 ms |
| 100k-path valuation Monte Carlo | a few seconds, near-linear scaling with cores |
| Historical VaR, 50 assets × 5 years | < 50 ms |
| 200k-path portfolio Monte Carlo VaR | a few seconds |
| Memory | Streaming aggregation: no storing all simulated paths when only quantiles are needed |

Tooling:

- `go test -bench` suites for each hot path, with `benchstat` comparisons in CI.
- `pprof` CPU and allocation profiles committed for the Monte Carlo core.
- Reported scaling curve: runtime vs. worker count.

---

## 21. Observability & Error Handling

- **Logging:** structured logging with `log/slog`; log levels and JSON output for server mode.
- **Errors:** wrapped with context (`fmt.Errorf("...: %w", err)`), typed sentinel errors for domain failures (`ErrWACCBelowGrowth`, `ErrInsufficientData`, `ErrNonPSDCovariance`).
- **Warnings are data, not logs:** model warnings are returned in the result struct and surface in every report format and UI view.
- **Metrics (server mode):** request latency histograms, simulation counts, cache hit rate, run durations.
- **Panics:** recovered at worker boundaries and converted into errors with stack traces; they never crash a batch.

---

## 22. Development Workflow

### Requirements

- Go 1.23+
- `make`, `golangci-lint`
- Optional: Node.js 20+ (only when modifying `web/` frontend assets; Go builds use committed/pre-built assets), Docker, Python 3.11+ (for cross-validation scripts)

### Common tasks

```bash
make build          # compile single binary (with embedded UI) to ./bin
make build-ui       # build React/TypeScript SPA into internal/ui/dist
make test           # go test ./...
make test-race      # go test -race ./...
make cover          # coverage report (HTML)
make lint           # golangci-lint run
make bench          # run benchmarks
make fuzz           # short fuzzing session
make crosscheck     # run Python reference comparisons
make docker         # build container image
make docs           # regenerate OpenAPI and methodology index
```

### CI pipeline (`.github/workflows/ci.yml`)

1. Lint and `go vet`
2. Build Web UI assets and verify `go:embed` bundle
3. Unit and integration tests with `-race` on Linux, macOS, and Windows
4. Coverage threshold check
5. Benchmark comparison against the main branch
6. Build multi-platform binaries
7. Build and scan Docker image
8. On tag: publish release artifacts

### Docker

Multi-stage build producing a small static binary image (`CGO_ENABLED=0`) with the Web UI embedded, run as a non-root user.

---

## 23. Roadmap

A suggested build order, each milestone shippable on its own.

### v0.1: Foundations
- [ ] Repository, CI, linting, Makefile
- [ ] `fin` core types and `mathx` (stats, RNG streams, linear algebra wrappers)
- [ ] CSV/JSON provider, data validation, caching
- [ ] Config loading and validation

### v0.2: Core valuation
- [ ] WACC and CAPM, including beta relevering
- [ ] FCFF DCF with Gordon and exit-multiple terminal values
- [ ] DDM models
- [ ] Calculation trace and warnings framework
- [ ] Closed-form tests and first golden files

### v0.3: Risk basics
- [ ] Returns, volatility (historical and EWMA), beta, covariance
- [ ] Historical and parametric VaR, Expected Shortfall
- [ ] Drawdown and performance ratios

### v0.4: Analysis tooling
- [ ] Sensitivity grids and tornado analysis
- [ ] Scenario analysis
- [ ] Relative valuation with peer statistics
- [ ] Residual income model

### v0.5: Monte Carlo and concurrency
- [ ] Deterministic parallel Monte Carlo engine
- [ ] Valuation Monte Carlo with correlated assumptions
- [ ] Portfolio Monte Carlo VaR, Cornish-Fisher VaR
- [ ] Scaling benchmarks and profiling

### v0.6: Validation and decomposition
- [ ] VaR backtesting (Kupiec, Christoffersen)
- [ ] Marginal and component risk decomposition
- [ ] Stress testing
- [ ] Python cross-validation suite and `docs/validation.md`

### v0.7: Interfaces, Web UI & Enterprise Auth
- [ ] Full CLI (`value`, `risk`, `data`, `explain`)
- [ ] HTTP API with async runs (`202 Accepted`), OpenAPI spec, Prometheus metrics
- [ ] Embedded React/TypeScript Web UI (`go:embed`) + local browser launcher (`equilens ui`)
- [ ] Two-mode security middleware (`none` for local mode; OIDC SSO + SHA-256 API keys, RBAC, and audit log for `equilens serve`)
- [ ] Static HTML report export with charts

### v0.8: Emerging-market features
- [ ] Inflation and currency consistency checks
- [ ] Discount-rate conversion via inflation differentials
- [ ] Inflation-adjusted statement handling

### v1.0: Release
- [ ] Documentation pass (methodology, ADRs, tutorials)
- [ ] Worked examples with synthetic and user-supplied data
- [ ] Performance targets confirmed and published
- [ ] Tagged release with multi-platform binaries and Docker image

### Future ideas
- Thin Excel add-in (Office.js) and official Python SDK wrapping `/v1/*` endpoints
- Persistent PostgreSQL storage backend for multi-user enterprise run history
- Portfolio optimization (efficient frontier, risk parity)
- Factor models (multi-factor beta, Fama-French style)
- GARCH volatility
- Options pricing for hedging context

---

## 24. Limitations & Model Risk

Honesty about limits is part of the design.

- **Models are simplifications.** A DCF is only as good as its assumptions; terminal value often dominates the result. Equilens reports the terminal value share precisely so you can see this.
- **Garbage in, garbage out.** Data validation catches obvious problems, not subtle ones.
- **VaR is not a worst case.** It says nothing about losses beyond the threshold; that is why ES and stress tests accompany it.
- **Historical risk is backward-looking.** Regime changes, such as currency shocks, are poorly captured by past data.
- **Normality is a convenience, not a fact.** Parametric methods understate tail risk; alternatives are provided and backtested.
- **Estimation error.** Betas, covariances, and growth rates are estimated with noise; confidence intervals are shown where meaningful.
- **High-inflation environments** amplify all of the above; the inflation module reduces, but does not eliminate, the risk of inconsistent inputs.
- **Not investment advice.** Outputs are analytical aids, not recommendations.

---

## 25. Contributing & License

Contributions are welcome. Please:

1. Open an issue describing the change before large PRs.
2. Add tests (including a closed-form or reference check for any new formula).
3. Document the methodology in `docs/methodology.md` with references.
4. Run `make lint test-race` before submitting.

Licensed under the **MIT License**. See [`LICENSE`](LICENSE).

---

## 26. References

- Damodaran, A. *Investment Valuation* (Wiley), valuation methods, cost of capital, country risk, high-inflation valuation.
- Koller, T., Goedhart, M., Wessels, D. *Valuation: Measuring and Managing the Value of Companies* (McKinsey/Wiley).
- Hull, J. *Risk Management and Financial Institutions* (Wiley), VaR, ES, backtesting.
- Jorion, P. *Value at Risk* (McGraw-Hill).
- Glasserman, P. *Monte Carlo Methods in Financial Engineering* (Springer).
- J.P. Morgan / Reuters, *RiskMetrics Technical Document* (EWMA volatility).
- Ledoit, O., Wolf, M. (2004). "A well-conditioned estimator for large-dimensional covariance matrices."
- Kupiec, P. (1995). "Techniques for verifying the accuracy of risk measurement models."
- Christoffersen, P. (1998). "Evaluating interval forecasts."
- Basel Committee on Banking Supervision, *Supervisory framework for the use of backtesting*.
- Gonum documentation: https://www.gonum.org