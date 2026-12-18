# Methodology and model boundaries

This page is the index and concise contract for the implemented quantitative methods. Package-level notes remain the detailed source of truth; where an implementation detail changes, update that package note and link here.

## Conventions

Rates and returns are decimal fractions (`0.10` means 10%). Cash flows and market values use the currency supplied by the input. Annual valuation periods use year indices; daily risk annualization uses 252 trading days unless configured otherwise. Prices, weights, rates, and dates are validated at package boundaries. Invalid domains return errors rather than silently substituting values.

Each implemented formula is documented in its package methodology with: symbols and units; period convention; mathematical definition; assumptions and validity; boundary/error behavior; and source or derivation. See [valuation methodology](../internal/valuation/METHODOLOGY.md), [DCF](../internal/valuation/DCF.md), [extensions](../internal/valuation/VALUATION_EXTENSIONS.md), [Monte Carlo](../internal/valuation/MONTE_CARLO.md), [sensitivity](../internal/valuation/SENSITIVITY.md), [risk methodology](../internal/risk/METHODOLOGY.md), and [portfolio methodology](../internal/portfolio/METHODOLOGY.md).

## Implemented methods

| Area | Implemented methods | Detailed contract |
|---|---|---|
| Cost of capital | CAPM, Blume beta adjustment, Hamada relevering, WACC | [METHODOLOGY.md](../internal/valuation/METHODOLOGY.md) |
| Valuation | FCFF/FCFE DCF, Gordon and exit-multiple terminal value, mid-year discounting, DDM, residual income, relative multiples | [DCF.md](../internal/valuation/DCF.md), [extensions](../internal/valuation/VALUATION_EXTENSIONS.md) |
| Uncertainty | Scenario, sensitivity, tornado and seeded Monte Carlo with streaming summaries | [SENSITIVITY.md](../internal/valuation/SENSITIVITY.md), [MONTE_CARLO.md](../internal/valuation/MONTE_CARLO.md) |
| Risk | Return alignment, volatility, beta, covariance, VaR/ES, drawdown, performance ratios, backtests, attribution and stress | [risk methodology](../internal/risk/METHODOLOGY.md) |
| Portfolio | Validated weights/shares, portfolio returns and transaction-cost rebalancing | [portfolio methodology](../internal/portfolio/METHODOLOGY.md) |

## Numerical policy

Core analytics use IEEE-754 `float64`; see [ADR 0001](adr/0001-float64.md). Monte Carlo streams are deterministic by seed and chunk, and streaming quantiles trade precision for bounded memory; see [ADR 0002](adr/0002-deterministic-monte-carlo.md). Input data and calculation cores remain separated; see [ADR 0003](adr/0003-data-and-core-boundaries.md). Deployment modes and their security boundary are recorded in [ADR 0004](adr/0004-api-auth-deployment.md).

## Deferred roadmap

GARCH, multi-factor Fama-French models, efficient-frontier/risk-parity optimization, option pricing, PostgreSQL persistence, Excel add-in and Python SDK are roadmap items. They are not implemented methods and must not be inferred from current reports.

## Sources

The implementation notes cite Damodaran and Koller et al. for valuation, Hull and Jorion for risk measures, RiskMetrics for EWMA, Glasserman for simulation, Ledoit and Wolf (2004) for covariance shrinkage, Kupiec (1995) and Christoffersen (1998) for VaR backtesting, Basel (1996) for traffic-light interpretation, and Gonum for numerical linear algebra. Bibliographic details and links are maintained in the package-level methodology notes.
