# Inflation basis and currency consistency

`fin.InflationBasis` identifies statement values as `nominal`,
`inflation_adjusted`, or `ias29_adjusted`. Financial fundamentals, DCF/DDM and
residual-income results, relative valuation results, and renderer-neutral
valuation ranges carry basis information. DCF cash-flow and discount-rate
bases must match when supplied. Both omitted remain supported for older
callers and produce a warning; supplying only one or conflicting labels is an
error. Historical DCF basis is validated and compared with forecast basis.
Differences and missing historical labels produce warnings; historical values
are never restated implicitly.

Relative valuation excludes peers with a different or missing basis when the
target basis is known. If the target basis is missing, the result says that
comparability cannot be confirmed. Mixed peer bases are called out in a result
warning. Currency mismatches are excluded and no FX conversion is inferred.

## Annual effective rates

Fisher helpers use annual effective decimal rates, not continuous rates:

```text
(1 + nominal) = (1 + real) × (1 + annual inflation)
```

The inverse divides by `1 + inflation`. The currency-rate helper converts an
annual effective nominal rate with:

```text
(1 + target rate) = (1 + source rate) × (1 + target inflation) / (1 + source inflation)
```

Its result preserves source and target currency, both inflation inputs, the
converted rate, and an ordered trace. It does not convert cash flows, estimate
missing inflation, or add country risk premium. Periodic or continuous rates
must be converted by the caller before these annual helpers are used.

## Country risk premium and missing inputs

CAPM includes the country risk premium in cost of equity and WACC while also
returning it as a separate result field and trace step. The conversion helper
does not include this premium.

Unknown currency and basis values are rejected. Missing basis metadata is
warned about; no inflation or FX rate is filled in by a default. This layer
checks caller-supplied assumptions and labels but does not choose an IAS 29
index or generate an inflation forecast.
