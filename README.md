# Equilens

Equilens is an open-source Go project for company valuation and portfolio risk analysis. It includes calculation packages, a command-line interface, report generation, and an HTTP API that is still being developed.

> **Development status:** Equilens is under active development. Features and interfaces may change, and the project is not yet a complete application. The Web UI is not bundled. The HTTP API supports loopback local auth, RS256 OIDC bearer tokens, hashed API keys, and JSONL request audit events; calculation provenance is not yet populated in those events.

Equilens is an analytical tool, not investment advice. Results depend on the data and assumptions provided and should be reviewed accordingly.

## What is included

- Valuation methods including DCF, DDM, residual income, and comparable multiples
- Risk and portfolio calculations, including returns, volatility, VaR, expected shortfall, drawdown, and backtesting
- CSV and JSON data input, with provider interfaces for other sources
- CLI workflows and report output
- A partially implemented HTTP API, including valuation and risk endpoints

The calculation libraries are usable independently of the CLI and API. The exact available commands and options may change while development continues.

## Build

Requires Go 1.23 or later.

```sh
go build ./cmd/equilens
```

## Project status

The valuation, risk, portfolio, data, and reporting code is substantially present. Work remains on completing the API and its security features, adding a Web UI, improving observability and quality checks, and preparing release and deployment workflows.

See [`.agents/tasks`](.agents/tasks) for development notes and planned work. Those notes may lag behind the current code.

## License

Equilens is licensed under the MIT License. See [LICENSE](LICENSE).
