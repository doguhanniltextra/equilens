# ADR 0003: provider boundary and calculation core isolation

- **Status:** Accepted
- **Context:** Calculation packages need deterministic inputs and should not own transport, persistence or CLI concerns.
- **Options:** Provider calls inside models; caller-supplied validated data; silent repair of missing/bad data.
- **Decision:** Keep data acquisition and validation in `internal/data`; pass typed inputs into valuation, risk and portfolio. Use typed errors and warnings for invalid or repaired conditions.
- **Trade-off:** Callers orchestrate acquisition and caching; calculations remain easier to test and reproduce.
- **Consequences:** Core packages must not import CLI, API or provider implementations. Cache key/TTL policy remains in the data layer.
