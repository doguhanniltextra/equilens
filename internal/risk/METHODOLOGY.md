# Risk Package Methodology

This document records the exact implementation contracts for `internal/risk`. Where a textbook or paper allows multiple conventions, the rules below describe what the code actually computes.

## 1. Conventions and defaults

- Returns are decimal fractions (`0.01` = 1%).
- `DefaultTradingDays = 252` for daily equity annualization (`internal/risk/volatility.go`).
- `DefaultEWMALambda = 0.94` (RiskMetrics daily decay factor).
- VaR and Expected Shortfall (ES) are reported as **positive loss fractions** (e.g., `VaR = 0.03` represents a 3% loss threshold exceeded with probability `alpha = 1 - confidence`).
- Monetary outputs (`VaRMonetary`, `ESMonetary`) equal `VaR * PortfolioValue` and `ES * PortfolioValue` when `PortfolioValue > 0`.
- Non-finite inputs or invalid domains return explicit sentinel errors (`ErrInvalidInput`, `ErrInsufficientData`, `ErrNonFinite`) rather than silent fallbacks or `NaN`/`Inf`.

## 2. Volatility (`volatility.go`)

- **Historical volatility:** Sample standard deviation (`n - 1` divisor via `stats.SampleStdDev`) scaled by `sqrt(tradingDays)`. Requires at least 2 returns. Constant series returns `0`.
- **EWMA volatility:** Recursion `sigma_t^2 = lambda * sigma_{t-1}^2 + (1 - lambda) * r_{t-1}^2` for `t = 1..n-1`. Requires `0 < lambda < 1` and `len(returns) >= 2`. Initial variance `sigma_0^2` is `r_0^2` when `InitWindow == 1` (default) or `stats.SampleVariance(returns[:InitWindow])` when `InitWindow >= 2`.
- **Rolling volatility:** Trailing window of length `window`; dates before `minObs` are emitted with `Valid = false` and `Value = 0`.

## 3. VaR and Expected Shortfall (`var.go`)

- **Overlapping horizon returns (`OverlappingHorizonReturns`):** For horizon `h >= 1`, produces `n - h + 1` overlapping returns. Simple returns compound as `prod(1 + r) - 1`; log returns sum using Kahan summation.
- **Historical VaR/ES (`HistoricalVaRES`):** Empirical quantile uses **Hyndman & Fan Type 7** linear interpolation via `stats.Quantile`. ES tail policy is **inclusive** (mean of all observations with `r <= -VaR`). For `h > 1`, emits `HISTORICAL_OVERLAPPING_WINDOWS` info warning.
- **Parametric Normal VaR/ES (`ParametricNormalVaRESFromParams`):** Uses `mu_h = mu * h`, `sigma_h = sigma * sqrt(h)`:
  - `VaR_alpha = -(mu_h + z_alpha * sigma_h)`
  - `ES_alpha = -mu_h + sigma_h * phi(z_alpha) / alpha`
  where `z_alpha = Phi^{-1}(alpha)` and `alpha = 1 - confidence`. For `h > 1`, emits a square-root-of-time caveat warning.
- **Cornish-Fisher VaR:** Adjusts the normal quantile using sample skewness and kurtosis; emits warnings if monotonicity breaks and does not claim closed-form ES from the expansion.
- **Monte Carlo VaR/ES:** Seeded, chunked (`DefaultMCChunkSize = 1024`), bounded (`MaxMCSimulations = 2_000_000`) multi-asset simulation over the provided covariance matrix with normal or Student-t innovations.

## 4. Covariance estimation (`covariance.go`)

- Aligns named `ReturnSeries` on common dates in deterministic sorted asset order (`AlignReturnSeries`).
- Supports sample covariance and Ledoit-Wolf (2004) linear shrinkage toward the **scaled identity target (`mu * I`)**.
- An optional `cfg.Shrinkage` in `[0, 1]` overrides the analytical intensity.
- Passes the estimated matrix through `linalg.RepairPSDWithFloor(est, 0)`. Any eigenvalue adjustment is reported via `PSDRepair` and emits a `COVARIANCE_PSD_REPAIRED` warning.

## 5. Performance ratios (`ratios.go`)

- All rate inputs (`ConstantRiskFree`, `RiskFreeSeries`, `DownsideTarget`) are **per-period** decimal rates matching the frequency of the portfolio series.
- `PeriodsPerYear` controls annualization (e.g., `252` daily, `12` monthly).
- Optional risk-free and benchmark series align via `AlignInner` (default) or diagnosed forward-fill (`AlignPolicy`).
- Zero denominators or missing optional series return `RatioValue{Available: false, Reason: ...}` rather than `NaN`/`Inf`.

## 6. VaR backtesting (`backtest.go`)

- Strictly out-of-sample rolling backtest (`RollingVaRBacktest`): at index `i >= estimationWindow`, the estimator receives a fresh copy of `returns.Points[i-estimationWindow : i]` (no lookahead).
- An exception occurs strictly when `-realizedReturn > varForecast`.
- Reports:
  - **Kupiec (1995) POF** unconditional coverage LR statistic and chi-square p-value.
  - **Christoffersen (1998)** independence LR statistic and conditional coverage (`LR_cc = LR_pof + LR_ind`, `dof = 2`).
  - **Basel (1996) traffic light** zone (`green`, `yellow`, `red`) computed via binomial cumulative probability (`ZoneSource = "basel_1996_binomial_cumulative"`). This is an analytical diagnostic, not regulatory capital certification.
- Emits `BACKTEST_LOW_SAMPLE_POWER` when `T < 250`.

## 7. References

- Bodie, Kane & Marcus, *Investments* (returns, volatility, beta, performance ratios).
- J.P. Morgan/Reuters, *RiskMetrics Technical Document*, 4th ed., 1996 (EWMA).
- Jorion, *Value at Risk*, 3rd ed.; Hull, *Options, Futures, and Other Derivatives* (VaR/ES, stress testing).
- Ledoit & Wolf (2004), "Honey, I Shrunk the Sample Covariance Matrix," *Journal of Portfolio Management* 30(4).
- Kupiec (1995), *Journal of Derivatives* 3(2); Christoffersen (1998), *International Economic Review* 39(4); Basel Committee (1996).
- Glasserman (2004), *Monte Carlo Methods in Financial Engineering*.
