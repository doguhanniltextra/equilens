# ADR 0004: API, auth modes and deployment boundary

- **Status:** Accepted
- **Context:** Local analysis should be simple while shared deployments need explicit identity and audit controls.
- **Options:** One public unauthenticated mode; separate binaries; one binary with explicit local and enterprise modes.
- **Decision:** Ship one binary with embedded UI. `equilens ui` binds loopback with auth disabled; `equilens serve` loads explicit server configuration and rejects unauthenticated non-loopback binds. OIDC and SHA-256 API-key modes provide authenticated access; asynchronous runs are bounded in-memory resources.
- **Trade-off:** The service does not provide durable job storage; deployments must manage OIDC secrets, API-key hashes, TLS termination and audit sink storage.
- **Consequences:** Container/release artifacts contain no runtime secrets. Local and enterprise modes have separate documented setup and trust boundaries.
