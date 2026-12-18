# ACME <script>alert(1)</script> Report

> Schema `1.0.0` | Version `0.1.0-test` | Generated `2026-12-15T01:00:00Z`

## Executive Summary

| Metric | Value | Unit |
|---|---|---|
| Fair Value | 123.45 | per_share |

## Football Field Valuation

## DCF Breakdown

_Unavailable: data not provided for this run_

## Sensitivity & Scenario Analysis

_Unavailable: data not provided for this run_

## Monte Carlo Distribution

_Unavailable: data not provided for this run_

## Risk Dashboard (VaR / ES / Drawdown / Attribution)

_Unavailable: data not provided for this run_

## VaR Backtest

_Unavailable: data not provided for this run_

## Assumptions

| Name | Value | Unit | Source |
|---|---|---|---|
| WACC | 0.095 | ratio | CAPM |

## Data Quality Warnings

- **`[warn]` `SQRT_TIME_SCALING_CAVEAT`**: assumes i.i.d. returns

## Model Limitations

- VaR is not worst-case loss.

## Calculation Trace

| # | Name | Value | Unit | Formula |
|---|---|---|---|---|
| 1 | cost_of_equity | 0.11 | ratio | `rf + beta*erp` |
| 2 | wacc | 0.095 | ratio | `wE*kE + wD*kD*(1-t)` |

---

## Reproducibility

- **Config Hash:** `cfg_abc123`
- **Seed:** `42`
- **Workers:** `4`
- **Version:** `0.1.0-test`
- **Timestamp:** `2026-12-15T01:00:00Z`
- **Data Hash (`fundamentals`):** `sha_f1`
- **Data Hash (`prices`):** `sha_p1`
