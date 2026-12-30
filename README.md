# Equilens

Equilens is an open-source Go project for company valuation and portfolio risk analysis. It includes calculation packages, a command-line interface, report generation, an HTTP API, and an embedded web interface.

> **Status:** MVP under active development; features and interfaces may change. Equilens is an analytical tool, not investment advice.

## Quick start

Requires Go 1.23 or later.

```sh
git clone https://github.com/doguhanniltextra/Equilens.git
cd Equilens
go build ./cmd/equilens
./equilens ui
```

The local UI binds to loopback only. Use `--no-open` to skip the browser launch.

## Features

- Valuation: DCF, DDM, residual income, and comparable multiples
- Risk and portfolio: returns, volatility, VaR/expected shortfall, drawdown, stress analysis, and backtesting
- Data: CSV and JSON price/fundamentals input, validation, and provider interfaces
- Reports: table, JSON, CSV, Markdown, and HTML output
- HTTP API: DCF valuation runs, imported datasets, risk dashboard/VaR, stress analysis, and backtesting
- Web UI: DCF valuation, data import, portfolio risk workflows, and OIDC/API-key sign-in when configured
- Security and operations: RS256 OIDC bearer tokens, hashed API keys, role-based access, health/readiness probes, metrics, and optional JSONL audit events

The calculation libraries can be used independently of the CLI and API.

## Development

```sh
go test ./...
```

The checked-in `internal/ui/dist` bundle is embedded during the Go build, so Node.js is not needed to build the binary. To rebuild the web app from `web/`, install Node.js/npm and run `make build-ui`.

## Project status

Valuation, risk, portfolio, data, reporting, API authentication, core web UI flows, and pluggable persistence (`storage.mode: memory` or `file`) are implemented.

Work remains on a database/object-storage adapter for large multi-node deployments (implementing `internal/store.Store`), broader production validation, and observability.

OIDC issuer and signing-key discovery URLs must use HTTPS.

## Documentation

- [Architecture](docs/architecture.md)
- [Server quickstart](docs/server-quickstart.md)
- [Deployment](docs/deployment.md): server configuration, container hardening, health probes, and data-license boundaries
- [Methodology](docs/methodology.md)
- [Validation](docs/validation.md)
- [OpenAPI](docs/openapi.yaml)

## License

Licensed under the Apache License 2.0. See [LICENSE](LICENSE) and [NOTICE](NOTICE).