# DCF conventions

`CalculateDCF` is a pure calculation over caller-supplied base-year data and
`config.DCFConfig`. All monetary inputs and outputs use the supplied currency;
share counts are absolute shares. Tax, growth, margins, and sales ratios use
decimal fractions (`0.25` means 25%). The discount rate is WACC for FCFF and
cost of equity for FCFE. Rates must exceed `-1`; a Gordon terminal requires
the selected discount rate to be strictly greater than terminal growth.

## Forecast drivers and cash flows

Driver inputs support a scalar, one value per explicit forecast year, or a
start/end ramp. Linear ramps include both endpoints; a step ramp switches to
its end value in the final explicit forecast year; a constant ramp uses its
start value. Revenue is rolled forward from base revenue. During fade years,
revenue growth moves linearly from the final explicit rate to terminal growth,
while EBIT margin, D&A/sales, capex/sales, and NWC/sales retain their final
explicit-year values. If D&A/sales is omitted, it is zero.

The prior-year NWC level is base revenue times `BaseNWCToSales`; when omitted,
the first forecast year's NWC/sales ratio is used. Each forecast change is the
difference between current and prior NWC levels. FCFF is
`EBIT × (1 - tax) + D&A - capex - change NWC`. FCFE is
`FCFF - interest × (1 - tax) + net borrowing`; interest schedules are
non-negative, and negative net borrowing represents repayment.

Annual discount exponents are `t`; mid-year exponents are `t - 0.5`. Terminal
value is discounted at `N` or `N - 0.5` respectively. Zero or negative FCFF is
allowed, so Gordon terminal value may be zero or negative. Exit-multiple value
requires non-negative terminal EBITDA. `both` selects Gordon for the primary
result and reports the exit-multiple valuation independently as an alternative.

## Equity value and diagnostics

FCFF enterprise value includes forecast and terminal present values, then the
equity bridge is applied once: subtract debt, minority interest, preferred
equity; add cash and non-operating assets. FCFE directly produces equity value
and does not apply that bridge; consequently its enterprise-value field is
zero. FCFE only supports Gordon terminal value because the configured EBITDA
multiple represents enterprise value and no terminal debt bridge is supplied.

Per-share value divides equity value by positive diluted shares. The trace
preserves forecast order and records each cash-flow component, discount
exponent, terminal value, and present value. Diagnostics include present-value
terminal concentration (warning above 75% of positive EV), implied exit
multiple, and implied growth from an exit multiple where defined. Optional
long-run GDP growth and ROIC/reinvestment inputs add warnings when terminal
growth exceeds the proxy or differs from `ROIC × reinvestment rate` by more
than the tolerance (default 2 percentage points). These warnings do not alter
the valuation.
