# ADR 0002: deterministic parallel Monte Carlo summaries

- **Status:** Accepted
- **Context:** Results need to reproduce across worker counts without retaining every simulated path.
- **Options:** Shared concurrent RNG; per-worker streams; seed plus stable chunk index; retain all samples for exact quantiles.
- **Decision:** Derive independent streams from the master seed and chunk index; merge streaming moments and bounded histograms when `RetainSamples=false`.
- **Trade-off / error budget:** Stable chunk assignment gives worker-count-independent output. The 8192-bin quantile estimate has a half-bin bound; retaining samples is required for exact sample quantiles.
- **Consequences:** Chunking is part of reproducibility metadata and must not be changed silently.
