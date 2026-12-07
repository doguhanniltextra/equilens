# Sensitivity and scenario analysis

`CalculateSensitivityGrid` accepts any two supported numeric DCF assumptions,
including WACC/growth, WACC/exit multiple and revenue growth/EBIT margin. Each
axis is `base + offset × step`, ordered from `-Steps` to `+Steps`; the result
uses y-major rows and x-minor columns and carries the axis names and values.
Invalid valuations remain cells with `Status: error` and an explanatory
message. The grid has a 250,000-cell cap and evaluation is bounded and
context-aware.

`CalculateTornado` applies a relative flex of `±flex × |base|` to one named
assumption at a time. It reports the baseline and low/high per-share values,
preserves side-specific errors, and sorts by absolute low-to-high per-share
range, largest first. Zero-valued assumptions cannot use relative flex.

`CalculateScenarios` applies numeric overrides to independent copies of the
DCF inputs. Names must be unique and non-empty; weights must be non-negative
and sum to one within `1e-6`. Results retain input order. The weighted expected
per-share value is returned only when all scenarios are valid, with each
weighted contribution and the total recorded in the trace.
