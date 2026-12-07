# Monte Carlo DCF valuation

`CalculateMonteCarloDCF` varies named DCF assumptions, evaluates each draw,
and summarizes valid per-share values. Supported marginals are normal,
truncated normal, uniform, triangular, lognormal (arithmetic mean and standard
deviation), and beta (optional finite support). Parameters are validated before
workers start; beta and lognormal parameters outside stable numeric ranges are
rejected.

When correlations are supplied, pair names must identify distinct configured
assumptions, pairs cannot be duplicated, and coefficients must lie in
`[-1,1]`. Names are sorted before constructing the correlation matrix. The
matrix must be positive semidefinite; an eigenvalue square-root factor supports
both positive-definite and singular PSD matrices. Materially negative
eigenvalues are rejected. Draws use a Gaussian copula to preserve the selected
marginal distributions.

Random streams derive from the input seed and fixed chunk index.
Worker count changes scheduling only, so sample order and results stay stable
across worker counts. The simulation count is capped at 1,000,000. Samples are
omitted from the returned result unless `RetainSamples` is enabled. In that
mode, count/mean/stddev use mergeable streaming accumulators and the exact
quantiles use a deterministic second pass into a fixed 8,192-bin histogram.
The result reports `quantile_method: histogram` and a maximum half-bin-width
absolute error bound. If `RetainSamples` is enabled, exact quantiles are
computed from retained samples and the method is `exact`.

Invalid WACC/growth combinations and invalid model draws are counted by reason.
If the rejected fraction exceeds `MaxRejectionRate` (default 5%), the function
returns an error and no summary. A market price, expressed in the DCF currency,
adds the fraction of valid intrinsic values strictly above that price. Without
one, the probability field is absent.
