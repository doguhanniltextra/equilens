# Valuation model extensions

This document records the calculation and compatibility rules used by the
valuation APIs added after DCF.

## Dividend and residual income models

- Gordon DDM uses `D1 = D0(1+g)` and `P0 = D1/(r-g)`.
- Two-stage DDM discounts explicit `D1..Dn` annually and discounts
  `Dn+1/(r-g)` at period `n`.
- H-model uses `[D0(1+gL)+D0 H(gS-gL)]/(r-gL)`, where the high growth rate
  fades linearly to stable growth over `2H` years.
- Residual income uses `RI_t = NI_t-r BV_(t-1)`, clean-surplus book value
  roll-forward `BV_t=BV_(t-1)+NI_t-dividends_t`, and a Gordon terminal value.
  Reported book value differences are warnings; inputs are not silently fixed.

## Relative valuation

Peer EV is market capitalization plus debt, minority and preferred claims,
less cash. Peer multiples with non-positive or undefined denominators are
excluded with a reason. Currency mismatches are excluded without implicit FX.
Median is the default statistic; winsorization and regression are explicit.
Regression requires at least three usable peers and rejects a constant or
ill-conditioned driver rather than falling back to an unadjusted multiple.
P25/P50/P75 are implied per-share values after the target equity bridge.

## Sensitivity, scenarios and simulation

Sensitivity axes retain caller order; cells retain errors as status values.
Scenario assumptions are applied to deep copies, and weights must sum to one
within `1e-6`. Monte Carlo uses sorted assumption names, Gaussian-copula
correlation, fixed-size chunks, and chunk-derived random streams, making
results independent of worker scheduling. Correlation matrices must be
positive semidefinite; singular matrices are supported by an eigenvalue square-root factor. Rejected draws are
reported and exceeding the configured limit returns an error without summary
statistics.

## Inflation basis and currency

Annual Fisher conversions use `(1+nominal)=(1+real)(1+inflation)`. Currency
rate conversion uses `(1+rT)=(1+rS)(1+piT)/(1+piS)` and does not estimate
inflation, convert cash flows, or include country risk premium. Explicit
cash-flow and discount-rate inflation bases must match. Missing metadata stays
missing and produces warnings where the valuation method supports warnings.

## Football field

The football field is a renderer-neutral collection of method-specific
low/base/high values with range meaning, assumptions, provenance and warnings.
It does not recalculate or average model values. Market comparison is available
only for exact currency and valuation-date matches; incompatible comparisons
carry a status instead of an implied upside.
