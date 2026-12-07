# Unified valuation ranges

`BuildFootballField` assembles method results into an ordered, renderer-neutral
model. Each available method provides finite low/base/high per-share values,
an explicit `RangeMeaning`, currency, and valuation date. Optional basis,
assumptions, warnings and provenance are preserved. The builder does not
recalculate values, convert currencies, or average methods with different
assumptions.

Methods with `unavailable` or `error` status carry no numeric values; this
keeps missing results distinct from a real zero. Method order is preserved for
consistent CLI, JSON, HTML and UI rendering. Assumptions must be JSON
serializable, and warnings are validated before returning the field.

An optional market quote is compared independently with each available method.
Upside is `base / market price - 1` and is computed only when currency and
valuation date match exactly and market price is positive. Currency mismatch,
date mismatch, and zero quote each produce an explicit comparison status.
Unavailable and failed methods have no market comparison.
