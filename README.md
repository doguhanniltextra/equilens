# Equilens

Equilens is an equity valuation and portfolio risk engine written in Go.

## Development

The project requires Go 1.23 or newer within the Go 1.23 compatibility line.
Use the Make targets below for local development and maintenance checks.

Build and inspect the current CLI placeholder:

```sh
make build
./bin/equilens --help
./bin/equilens version
```

On Windows, run `.\bin\equilens.exe` with `--help` or `version`.

The current executable provides version/help output while valuation features
are consumed through Go packages. Run `make test` and `make lint` when changing
the code and before preparing a release. Optional UI and independent cross-check
targets explain which source/tooling is missing when invoked before those
projects exist.

GitHub Actions runs on a self-hosted Windows x64 runner. Install Go 1.23 or
newer and golangci-lint v2 there, and preload the modules in `go.sum` once.
CI disables Go proxy and checksum network access, uses the installed toolchain,
and fails quickly with setup guidance when a dependency is missing from the
runner cache. Docker image builds remain an explicit local Make target so CI
does not pull a Go base image during verification.

