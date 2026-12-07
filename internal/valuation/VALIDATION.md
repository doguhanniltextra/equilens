# Independent valuation validation

The reference tests use small synthetic inputs and hard-coded arithmetic that
is documented beside each case in `independent_reference_test.go`. Expected
values are not calculated by calling production helpers.

## Hand-calculated cases

| Model | Reference arithmetic | Expected result |
|---|---|---|
| WACC | `Ke = 4% + 1.2*5% = 10%`; `Kd_after_tax = 6%*(1-25%) = 4.5%`; `WACC = 60%*10% + 40%*4.5%` | `7.8%` |
| One-year FCFF DCF | FCFF `= 100*20%*(1-25%) + 100*2% - 100*2%`; Gordon TV `= 15/10%`; annual PV `(15+150)/1.1`; bridge `-20 + 5`; 10 diluted shares | FCFF `15`, TV `150`, EV `150`, equity `135`, `$13.50/share` |
| Mid-year DCF | Same cash flow and TV, both discounted at exponent `0.5` | EV `165/sqrt(1.1)` |
| Gordon DDM | `D1=2*(1+4%)`; `P0=D1/(10%-4%)` | `$34.666666.../share` |
| Residual income | `RI1=12-10=2`; `BV1=110`; `RI2=14-11=3`; `TV=3*1.02/(.10-.02)`; add opening book and discount both years | Equity `100 + 2/1.1 + 3/1.1^2 + 38.25/1.1^2` |
| P/E | Peer market cap `20*10=200`; earnings `10`; apply `20x` to target earnings `10` and divide by 10 shares | `20x`, `$20/share` |
| EV/EBITDA | Peer EV `200+50+5+5-10=250`; multiple `250/20=12.5x`; target EV `250`, equity `250-30+10` | `12.5x`, `$23/share` |

Existing relative-valuation reference tests also check trailing and forward
P/E, P/B, EV/EBITDA, EV/EBIT, and EV/Sales, peer exclusions, winsorization,
percentiles, and regression rejection rules.

## Provider-to-valuation integration

`provider_integration_test.go` reads the same two-period synthetic fundamentals
from both `testdata/fixtures/reference_company.csv` and
`testdata/fixtures/reference_company.json`. It maps the latest reported values
to a one-year FCFF DCF and checks the independent reference:

- Forecast revenue `110`; FCFF `10.7`.
- Gordon terminal value `136.425`; enterprise value `133.75`.
- After debt/cash bridge, equity value `118.75`, or `$11.875/share`.
- CSV and JSON produce the same result.

The test deliberately lives in the valuation test package. Production
`internal/valuation` does not import the data-provider package.

## Monte Carlo summary check

The Monte Carlo reference test takes retained paths and independently computes
the arithmetic mean, two-pass sample standard deviation, Type 7 quantiles, and
market exceedance count using test-only operations. This validates summary
aggregation independently from the production Welford and histogram code.
Separate tests cover deterministic seeds across worker counts, distribution
support, correlation validity, rejection thresholds, and the reported
histogram quantile error bound. The paths themselves still come from the
project RNG; this check is an aggregation oracle, not a second RNG
implementation.

## Run

```sh
go test ./internal/valuation -run 'TestIndependent|TestMonteCarloSummaryAgainstIndependent|TestSyntheticCSVAndJSONFundamentalsReachIndependent' -count=1
go test ./...
```
