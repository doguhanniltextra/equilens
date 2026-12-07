.PHONY: help build test lint race coverage coverage-report ui benchmark fuzz crosscheck docker docs clean

GO ?= go
BIN_DIR ?= bin

help:
	@echo "Equilens development targets:"
	@echo "  build             Build the CLI binary"
	@echo "  test              Run all Go tests"
	@echo "  lint              Run golangci-lint (install it first)"
	@echo "  race              Run tests with the race detector"
	@echo "  coverage          Run tests and write coverage.out"
	@echo "  coverage-report   Print the coverage summary"
	@echo "  ui                Build the web UI (requires web/package.json)"
	@echo "  benchmark         Run Go benchmarks"
	@echo "  fuzz              Run available Go fuzz targets"
	@echo "  crosscheck        Run independent numeric cross-checks"
	@echo "  docker            Build the container image"
	@echo "  docs              Check Go package documentation"
	@echo "  clean             Remove generated build and coverage files"

build:
	@mkdir -p $(BIN_DIR)
	$(GO) build -trimpath -o $(BIN_DIR)/ ./cmd/equilens

test:
	$(GO) test ./...

lint:
	@command -v golangci-lint >/dev/null 2>&1 || { echo "golangci-lint is required; install it from https://golangci-lint.run/welcome/install/"; exit 1; }
	golangci-lint run ./...

race:
	$(GO) test -race ./...

coverage:
	$(GO) test -coverprofile=coverage.out ./...

coverage-report: coverage
	$(GO) tool cover -func=coverage.out

ui:
	@test -f web/package.json || { echo "UI source is not present yet (expected web/package.json)."; exit 1; }
	@command -v npm >/dev/null 2>&1 || { echo "npm is required to build the UI."; exit 1; }
	cd web && npm ci && npm run build

benchmark:
	$(GO) test -run '^$$' -bench . -benchmem ./...

fuzz:
	@found=0; for package in $$($(GO) list ./...); do \
		for fuzz in $$($(GO) test -list '^Fuzz' $$package | grep '^Fuzz'); do \
			found=1; $(GO) test -fuzz "^$$fuzz$$" -fuzztime 30s $$package || exit $$?; \
		done; \
	done; \
	if [ $$found -eq 0 ]; then echo "No Go fuzz targets are defined yet."; exit 1; fi

crosscheck:
	@test -f examples/notebook-crosscheck/run.py || { echo "Independent numeric cross-check runner is not present yet (expected examples/notebook-crosscheck/run.py)."; exit 1; }
	@command -v python3 >/dev/null 2>&1 || { echo "python3 is required to run numeric cross-checks."; exit 1; }
	python3 examples/notebook-crosscheck/run.py

docker:
	docker build -t equilens:local .

docs:
	$(GO) doc ./internal/fin >/dev/null
	$(GO) doc ./internal/valuation >/dev/null
	@echo "Go package documentation checks passed."

clean:
	$(GO) clean
	@rm -rf $(BIN_DIR)
	@rm -f coverage.out
