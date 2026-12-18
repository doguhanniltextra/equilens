# Validation evidence

This report distinguishes executable checks from intended tolerances. No result is claimed for a command that has not been run in the current environment. Fixtures under `testdata/fixtures` are synthetic.

## Policy and tolerances

| Check | Acceptance rule |
|---|---|
| Closed-form and hand-computed values | Tests use absolute tolerances appropriate to the formula, generally `1e-12` (WACC can use `1e-14`); values are `float64`. |
| Seeded parallel Monte Carlo | Identical seed and chunking must produce bit-identical output across worker counts. |
| Streaming Monte Carlo quantiles | With samples not retained, quantiles are histogram estimates; error is bounded by the configured half-bin bound, not exact equality. |
| Independent Python cross-check | Deferred until `examples/notebook-crosscheck/run.py` exists; deterministic targets should use `1e-10`–`1e-12`, stochastic comparisons a stated confidence band. |

## Module evidence matrix

| Module | Property / fixture | Independent reference | Tolerance | Command / evidence | Limitation |
|---|---|---|---|---|---|
| `fin` | value types and units | hand-authored unit cases | exact or `1e-12` | `go test ./internal/fin` | no external market data |
| `mathx/*` | distributions, matrices, stats, RNG and chunking | analytic cases and seeded repeatability | formula-specific | `go test ./internal/mathx/...` | stochastic convergence is not a substitute for a second RNG |
| `data/*` | parser, provider, cache and validation; synthetic CSV/JSON | fixture invariants and parser round trips | exact fields | `go test ./internal/data/...` | provider network integration depends on external services |
| `valuation` | WACC, DCF, DDM, residual income, multiples; reference company fixtures | manually calculated references in `independent_reference_test.go` and provider integration case | generally `1e-12` | `go test ./internal/valuation` | Monte Carlo summary oracle uses generated paths from the implementation RNG |
| `risk` | VaR/ES, volatility, beta, drawdown, backtest and attribution | analytic/synthetic return sequences | formula-specific | `go test ./internal/risk` | synthetic returns do not model regime changes |
| `portfolio` | weight validation, FX/share values and rebalance | hand-calculated portfolio cases | `1e-12` | `go test ./internal/portfolio` | no brokerage/exchange execution model |
| `report` | JSON/CSV/Markdown/table rendering | schema and deterministic content tests | exact text/schema | `go test ./internal/report` | presentation output is not an audit of input truth |
| `config` | strict YAML validation, bounds and auth bind restrictions | example configs and invalid synthetic inputs | exact rejection | `go test ./internal/config` | fuzzing supplements, but does not prove, parser safety |
| `cli` / API / auth / UI | exit behavior, request validation, authorization, embedded SPA and shutdown | `httptest` and synthetic requests | status/schema exact | `go test ./internal/cli ./internal/api ./internal/auth ./internal/ui` | live OIDC provider/browser E2E is not run in unit CI |

## Known differences and controls not yet run

- `examples/notebook-crosscheck/run.py` and golden render snapshots are not present yet; independent Python comparisons and report golden comparisons are therefore not claimed.
- Fuzz targets should be exercised with `make fuzz`; a bounded fuzz run is evidence only for the tested duration and corpus.
- The current local environment may not provide Docker, Node, `golangci-lint`, `gosec`, `govulncheck`, or network access. Such checks must be reported as skipped with the concrete reason.
- A Monte Carlo summary test can validate aggregation independently while still sharing the production RNG-generated paths; it is not an independent RNG oracle.

## Model risk and intended use

Terminal value can dominate DCF value; growth and discount-rate assumptions require sensitivity review. VaR does not describe losses beyond its quantile, normal parametric VaR can understate tails, and historical VaR is sensitive to regime changes. Beta, covariance and forecast assumptions are estimates; short backtests have low power (notably fewer than 250 observations). Inflation-basis mismatches and poor inputs can materially distort outputs. Data validation catches defined anomalies, not all incorrect data. Outputs are for analytical and educational use, not investment advice.

Reproduce fixture checks with `go test ./...`; the tests read the synthetic inputs in `testdata/fixtures`.
