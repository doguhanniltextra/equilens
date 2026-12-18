# Cost of capital conventions

The shared methodology index, numeric conventions and roadmap boundary are documented in [`docs/methodology.md`](../../docs/methodology.md); validation evidence is summarized in [`docs/validation.md`](../../docs/validation.md).

`CalculateCostOfCapital` accepts annual rates as decimal fractions: `0.10` is
10% per year. Currency conversion and annualization are outside this function.
Risk-free rates may be negative; premiums, beta, peer debt/equity, debt cost,
and capital values must be finite and non-negative. Tax rates are in `[0,1]`.

Cost of equity is `rf + beta × ERP + country premium + size premium`; after-tax
debt cost is `rd × (1 - tax)`. WACC is the weighted sum of those two costs.
Target debt-to-capital is a weight in `[0,1]`. Market weights are derived from
non-negative market debt and equity values with a positive combined value;
either component may be zero. These weights are not normalized or inferred.

Raw beta is passed through. Blume beta is `0.67 × raw beta + 0.33`. Peer beta
is interpreted as levered: it is unlevered as
`peer beta / (1 + (1 - peer tax) × peer D/E)`. When requested, it is relevered
as `unlevered beta × (1 + (1 - target tax) × target D/E)`. Target D/E is
`debt-to-capital / (1 - debt-to-capital)`; market D/E is market debt divided
by market equity. Relevering therefore requires a finite target ratio with
positive equity (target debt weight below 100%, or positive market equity).

Trace steps are appended in formula order and include the beta treatment,
equity and debt costs, capital weights, and final WACC. Terminal-value callers
must call `ValidateTerminalSpread`, which rejects non-finite inputs and requires
strictly `WACC > terminal growth`.

The shared `ValuationResult` contract uses `fin.Currency`, `fin.TraceStep`, and
`fin.Warning`. Trace and warning order is preserved; the contract does not
apply model-specific enterprise-to-equity bridges.
