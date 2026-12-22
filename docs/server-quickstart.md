# Server Mode Quickstart

Run your own self-hosted Equilens server on Linux or Windows with a single binary—no external database required.

## 1. Generate an API key hash

Equilens only stores the `sha256:` digest of your API key in configuration.

**Linux:**
```sh
printf '%s' 'replace-with-a-strong-secret' | sha256sum
```

**Windows (PowerShell):**
```powershell
$bytes = [System.Text.Encoding]::UTF8.GetBytes("replace-with-a-strong-secret")
$hash = [System.Security.Cryptography.SHA256]::HashData($bytes)
"sha256:" + (($hash | ForEach-Object { $_.ToString("x2") }) -join "")
```

## 2. Create `server.yaml`

Copy `configs/server.api_key.example.yaml` (bundled as `server.api_key.example.yaml` in release archives) to `server.yaml` and replace `key_hash` with `sha256:<your-64-char-hex-hash>`.

For company SSO (OIDC with RS256 + HTTPS issuer), use `configs/server.example.yaml` instead.

## 3. Start the server

**Linux:**
```sh
./equilens serve --config server.yaml
```

**Windows (PowerShell):**
```powershell
.\equilens.exe serve --config server.yaml
```

Expected output:
```text
equilens serve: listening on :8080
```

## 4. Verify

```sh
# Health & readiness (no auth required)
curl http://127.0.0.1:8080/healthz
curl http://127.0.0.1:8080/readyz

# Authenticated API calls
curl -H "X-API-Key: replace-with-a-strong-secret" http://127.0.0.1:8080/v1/me
curl -H "X-API-Key: replace-with-a-strong-secret" http://127.0.0.1:8080/v1/runs
```

Open `http://127.0.0.1:8080` in a browser and sign in with your plaintext API key.

## 5. Persistence & backups

With `storage.mode: file`, runs and imported datasets are saved atomically to `<storage.path>/state.json` (schema version `1`). Restarting the server preserves completed runs and uploaded datasets; any run interrupted mid-flight is marked `failed` (`interrupted by server restart`).

## 6. Exposing remotely

Always terminate TLS in front of Equilens (e.g., Caddy, Nginx, or Cloudflare Tunnel) before exposing it beyond your local network. See [deployment.md](deployment.md) for container hardening and [openapi.yaml](openapi.yaml) for the full API reference.
