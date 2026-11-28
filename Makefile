# SPDX-License-Identifier: Apache-2.0

VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
LDFLAGS  = -s -w -X github.com/tessaly-dev/tessaly/internal/version.Version=$(VERSION)
BIN     := bin/tess

.PHONY: setup ui build dev test test-go test-ui test-install test-scripts e2e lint check snapshot clean

setup: ## Check for Go, Node and pnpm, then install UI dependencies from the lockfile
	sh scripts/check_tools.sh
	cd web && COREPACK_ENABLE_DOWNLOAD_PROMPT=0 pnpm install --frozen-lockfile

ui: ## Build the React UI into web/dist
	cd web && pnpm run build

build: ui ## Build bin/tess with the UI embedded
	CGO_ENABLED=0 go build -trimpath -ldflags "$(LDFLAGS)" -o $(BIN) ./cmd/tess

dev: build ## Build and run the server on 127.0.0.1:7777
	$(BIN) serve

test: test-go test-ui test-install test-scripts ## Run Go, UI and script tests

test-go:
	go test -race ./...

test-ui:
	cd web && pnpm test

test-install:
	sh scripts/install_test.sh

test-scripts:
	sh scripts/check_case_test.sh
	sh scripts/check_tools_test.sh

# The update check test needs a release version, and checks only run in
# builds that have one.
e2e: VERSION = v0.0.0-e2e
e2e: build ## Run the browser end-to-end tests against bin/tess
	cd web && pnpm run e2e

lint: ## Run Go and UI linters and type checks
	sh scripts/check_case.sh
	golangci-lint run ./...
	go vet ./...
	shellcheck scripts/*.sh
	cd web && pnpm run typecheck

check: lint test build ## Everything CI runs

snapshot: ## Build release archives into dist/ without publishing or signing
	goreleaser release --snapshot --clean --skip=sign,sbom

clean:
	rm -rf bin
	find web/dist -mindepth 1 ! -name .gitkeep -delete
