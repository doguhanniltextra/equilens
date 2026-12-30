# Contributing to Equilens

Thanks for your interest in contributing. Equilens is an MVP under active development, so please open an issue to discuss larger changes before you start.

## Setup

Requires Go 1.23 or later. Node.js/npm is only needed if you change the web UI.

```sh
git clone https://github.com/doguhanniltextra/Equilens.git
cd Equilens
go build ./cmd/equilens
```

## Before opening a pull request

```sh
gofmt -l .      # should print nothing
go vet ./...
go test ./...
```

If you changed anything under `web/`, rebuild the embedded bundle and commit the result in `internal/ui/dist`:

```sh
make build
```

## Guidelines

- Keep pull requests small and focused on one change.
- Add or update tests for behavior changes, especially in valuation and risk calculations.
- For formula changes, explain the method and update `docs/methodology.md`.
- Start new source files with `// SPDX-License-Identifier: Apache-2.0` and a copyright line.
- Do not commit secrets, credentials, or market data you are not allowed to redistribute.
- When adding or updating a distributed dependency, check its license and update `THIRD_PARTY_LICENSES`.

## Reporting bugs

Open an issue with the steps to reproduce, the expected and actual results, and your Go version and OS.

Please do not report security vulnerabilities in public issues. Use GitHub's private vulnerability reporting on the repository's Security tab.

## License

Unless you state otherwise, contributions you submit are licensed under the Apache License 2.0, as described in section 5 of the license.