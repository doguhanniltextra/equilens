# Deployment

## Local UI

Build with `make build` (the checked-in SPA is embedded by `go:embed`) and run `equilens ui`. It binds to `127.0.0.1:8080`, uses unauthenticated local mode, and opens the browser unless `--no-open` is passed. The UI command rejects any non-loopback `--addr`; do not expose this mode through a tunnel or reverse proxy.

To rebuild the UI assets from source, use Node 20 and `make build-ui`, then rebuild the Go binary. The browser OIDC popup flow stores its access token only in memory; a real provider/browser E2E run is deployment-specific.

## Enterprise API

Run `equilens serve --config /etc/equilens/server.yaml` behind a TLS-terminating reverse proxy. Configure `auth.mode: oidc` or `api_key`, restrict the listener and network policy, and enable the audit sink. OIDC issuer and discovered JWKS URLs must use HTTPS; plain HTTP providers, including local development providers, are rejected. `auth.mode: none` is restricted to loopback by config validation and again by server construction. Health probes `GET /healthz` and `GET /readyz` are unauthenticated and return only service health/readiness.

Mount configuration and audit storage at runtime; do not bake issuer credentials, API keys, TLS keys, or customer data into the image. API key configuration accepts only a `sha256:` hash; deliver the original secret to clients through an approved secret manager and retain only its digest server-side. The container runs as UID/GID `65532`, has no shell, and can use a read-only root filesystem. Give the audit sink a dedicated writable volume; mount `/tmp` only when the deployment needs temporary files. Kubernetes probes can use HTTP GET `/healthz` and `/readyz`; set `allowPrivilegeEscalation: false`, drop all Linux capabilities, and set `readOnlyRootFilesystem: true`.

Example security context:

```yaml
securityContext:
  runAsNonRoot: true
  runAsUser: 65532
  runAsGroup: 65532
  readOnlyRootFilesystem: true
  allowPrivilegeEscalation: false
  capabilities:
    drop: ["ALL"]
```

The server handles SIGINT/SIGTERM with graceful HTTP shutdown and cancels active local jobs, with a configurable deadline (`--shutdown-timeout`). Configure `server.storage.mode: file` with a writable `server.storage.path` (for example `/var/lib/equilens/store`) to persist runs and imported datasets across restarts as a versioned atomic JSON snapshot (`state.json`, schema version `1`). On startup, any runs left in `pending` or `running` status from an unexpected stop are marked `failed` (`interrupted by server restart`). Multiple instances pointed at the same shared storage directory coordinate via a cross-process lockfile; for high-throughput multi-node deployments, implement `internal/store.Store` against a managed database and object store. Default `storage.mode: memory` is ephemeral and intended only for local development and tests.

To back up file-backed state, copy `state.json` from the configured storage directory to encrypted off-host storage while idle or via filesystem snapshot; to restore, stop the server, replace `state.json`, verify file permissions (`0600`, owned by UID/GID `65532`), and restart. `/readyz` checks storage health and returns `503` if the store is unavailable. The minimal `scratch` image has no shell-based Docker healthcheck; configure orchestrator HTTP probes against `/healthz` and `/readyz`.

Equilens is licensed under the Apache License 2.0. Container and release packages include the project `LICENSE`, `NOTICE`, and synthetic fixtures only. They do not include market data or provider licenses; operators are responsible for their data-provider agreements.
