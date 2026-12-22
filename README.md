# Equilens

Equilens is an open-source Go project for company valuation and portfolio risk analysis. It includes calculation packages, a command-line interface, report generation, an HTTP API, and an embedded web interface.

> **Development status:** Equilens is an MVP under active development; features and interfaces may change. The bundled Web UI supports DCF valuation, price and fundamentals file import, portfolio risk calculations, and browser OIDC/API-key login when configured. The API supports RS256 OIDC bearer tokens, hashed API keys, role-based access, optional JSONL audit events, and pluggable run/dataset persistence (`storage.mode: memory` or durable `storage.mode: file`). For high-throughput multi-node deployments, replace the file-backed adapter with a database/object-storage implementation of `internal/store.Store`.

Equilens is an analytical tool, not investment advice. Results depend on the data and assumptions provided and should be reviewed accordingly.

## What is included

- Valuation methods including DCF, DDM, residual income, and comparable multiples
- Risk and portfolio calculations including returns, volatility, VaR/expected shortfall, drawdown, stress analysis, and backtesting
- CSV and JSON price/fundamentals input, validation, and provider interfaces
- CLI workflows and table, JSON, CSV, Markdown, and HTML report output
- HTTP endpoints for DCF valuation runs, imported datasets, risk dashboard/VaR, stress analysis, and backtesting
- Embedded web interface for DCF valuation, data import, portfolio risk workflows, and configured OIDC/API-key sign-in
- Optional role-based API access, health/readiness probes, metrics, and JSONL audit events

The calculation libraries are usable independently of the CLI and API. The exact available commands and options may change while development continues.

## Build

Requires Go 1.23 or later.

```sh
go build ./cmd/equilens
```

The checked-in `internal/ui/dist` bundle is embedded during the Go build, so Node.js is not needed to build the binary. To rebuild the SPA from `web/` sources, install Node.js/npm and run `make build-ui`; start the local UI with `equilens ui` (`--no-open` skips browser launch). The local UI binds to loopback only.

For enterprise server configuration, container hardening, health probes, and data-license boundaries, see [Deployment](docs/deployment.md). Quantitative assumptions and reproducibility evidence are documented in [Methodology](docs/methodology.md) and [Validation](docs/validation.md).

## Project status

The valuation, risk, portfolio, data, reporting, API authentication, core Web UI flows, and a pluggable `memory`/`file` persistence layer are implemented. Work remains on a managed DB/object-storage adapter for large multi-node deployments, broader production validation, observability, and continued quality improvements. OIDC issuer and signing-key discovery URLs must use HTTPS.

## Architecture

Equilens is organized around transport-neutral calculation packages. The CLI and HTTP server translate external inputs into typed configuration or request structures, call the same valuation, portfolio, and risk code, then pass results to the report package where applicable. Data providers are kept outside the calculation core: they load and validate prices or fundamentals, while the math packages operate on supplied values. The web application is a Vite/React SPA embedded into the Go binary from `internal/ui/dist`.

### Component map

```mermaid
flowchart TB
    subgraph Clients[Clients]
        CLI[CLI: value, risk, data, explain]
        Browser[Browser]
        APIClient[HTTP API client]
    end

    subgraph Transport[Go transport and orchestration]
        Commands[internal/cli]
        Server[internal/api]
        WebUI[Embedded SPA: internal/ui]
        Config[internal/config\nYAML load, defaults, validation]
        Auth[internal/auth\nlocal, API key, OIDC]
        Audit[internal/audit\nJSONL events]
    end

    subgraph Data[Data boundary]
        Provider[internal/data.DataProvider]
        CSV[CSV provider]
        HTTP[HTTP provider]
        Cache[Provider cache]
        Validation[Price and fundamentals validation]
    end

    subgraph Core[Calculation core]
        Fin[internal/fin\nshared financial types]
        Portfolio[internal/portfolio\nweights, returns, rebalancing]
        Valuation[internal/valuation\nDCF, DDM, residual income, multiples]
        Risk[internal/risk\nreturns, VaR/ES, stress, backtests, attribution]
        Math[internal/mathx\nstats, distributions, RNG, linalg, parallel]
    end

    Report[internal/report\ncanonical model and renderers]
    Output[table / JSON / CSV / Markdown / HTML]

    CLI --> Commands
    Browser --> WebUI
    WebUI --> Server
    APIClient --> Server
    Commands --> Config
    Commands --> Provider
    Commands --> Portfolio
    Commands --> Valuation
    Commands --> Risk
    Commands --> Report
    Server --> Auth
    Server --> Config
    Server --> Audit
    Server --> Provider
    Server --> Portfolio
    Server --> Valuation
    Server --> Risk
    Server --> Report
    Provider --> CSV
    Provider --> HTTP
    Provider --> Cache
    Provider --> Validation
    CSV --> Fin
    HTTP --> Fin
    Portfolio --> Fin
    Valuation --> Fin
    Risk --> Fin
    Portfolio --> Math
    Valuation --> Math
    Risk --> Math
    Report --> Output
```

### Analysis and report flow

The CLI workflows read YAML or explicit command inputs. A configured provider loads market data and fundamentals where needed; validation happens at the data boundary. The requested analytics then produce typed results and, for report-oriented commands, a canonical `report.Report`. Rendering is a final formatting step and does not perform financial calculations.

```mermaid
flowchart LR
    Input[CLI arguments and YAML] --> Load[Config load, defaults, validation]
    Load --> Provider[CSV / HTTP provider]
    Provider --> Check[Validate dates, prices, fundamentals]
    Check --> Choice{Requested workflow}
    Choice -->|value| Val[Valuation methods]
    Choice -->|risk| Risk[Portfolio and risk methods]
    Choice -->|data validate| DataCheck[Validation result]
    Val --> Model[Typed result, trace, assumptions, warnings]
    Risk --> Model
    DataCheck --> Model
    Model --> Canonical[Canonical report model]
    Canonical --> Render[table / JSON / CSV / Markdown / HTML]
    Render --> Destination[stdout or atomic output file]
```

### HTTP request lifecycle

The API middleware assigns a request ID, records request metrics, authenticates and authorizes protected routes, applies rate limits to state-changing API calls, and writes audit events when configured. Valuations run as bounded in-memory jobs and can be polled or deleted through the run endpoints. Risk endpoints compute and return their results directly. `/healthz` and `/readyz` are available for probes; `/metrics` is protected by the configured API authentication path.

```mermaid
sequenceDiagram
    actor Client
    participant M as API middleware
    participant H as HTTP handler
    participant C as Calculation packages
    participant S as In-memory run store
    participant A as Audit sink

    Client->>M: HTTP request
    M->>M: Request ID, metrics, body hash
    alt Protected API or metrics route
        M->>M: Authenticate and authorize
        M->>M: Apply write-operation rate limit
    end
    M->>H: Dispatch request
    alt POST valuation
        H->>S: Create bounded pending run
        H-->>Client: Run ID and status
        S->>C: Execute valuation asynchronously
        C-->>S: Result or error
        Client->>M: GET /v1/runs/{id}
        M->>H: Dispatch status request
        H->>S: Read run record
        H-->>Client: Status and result/report
    else Risk or import request
        H->>C: Calculate risk or validate/import data
        C-->>H: Result
        H-->>Client: JSON response
    else Health or readiness probe
        H-->>Client: Health/readiness response
    end
    opt API auditing enabled
        M->>A: JSONL event with identity, outcome, hashes
    end
```

### Runtime and build boundary

`cmd/equilens` is the executable entry point. The local `ui` command serves the embedded SPA and binds to loopback. The `serve` command builds the configured API server; auth mode `none` is restricted to loopback, while OIDC or API-key modes are intended for a protected deployment. The container packages the same Go binary and embedded assets; it does not bundle market data or provider credentials.

```mermaid
flowchart TB
    WebSource[web/src\nReact and TypeScript] --> Vite[Vite build]
    Vite --> Assets[internal/ui/dist]
    Assets --> Embed[Go embed]
    GoSource[cmd/equilens and internal packages] --> Build[go build]
    Embed --> Build
    Build --> Binary[equilens binary]
    Binary --> Local[ui: loopback API and SPA]
    Binary --> Enterprise[serve: configured HTTP API]
    Binary --> Container[Hardened container image]
    Local --> Browser[Local browser]
    Enterprise --> Proxy[TLS reverse proxy / ingress]
```

For formula assumptions and validation evidence, see [Methodology](docs/methodology.md), [Validation](docs/validation.md), and [Deployment](docs/deployment.md). The route contract is described in [OpenAPI](docs/openapi.yaml).

## License

Equilens is licensed under the Apache License 2.0. See [LICENSE](LICENSE) and [NOTICE](NOTICE).
