# Alder Motor Auctions: developer and CI tasks. `make` lists them.
#
# Prerequisites: Go, sqlc and (for the web application) Node with pnpm; PostgreSQL
# 16 at the address in .env, for example from `make up`.

SHELL := /usr/bin/env bash
.SHELLFLAGS := -euo pipefail -c
.DEFAULT_GOAL := help

# The domain packages under internal/.
DOMAINS := identity media vehicles auctions bidding settlement notifications admin
# The packages under internal/ that have sqlc queries: every domain, and the
# public projection they share.
SQLC_PACKAGES := $(DOMAINS) lotview
# Directories that hold Go code (listed so that formatting never walks node_modules).
GO_DIRS := cmd config db internal tools
# The web application. Its targets are skipped when the directory does not exist.
WEB := web
BIN := bin/alder
VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)

# web runs a pnpm script in the web application, when there is one.
define web
	@if [ -f $(WEB)/package.json ]; then \
		echo "pnpm --dir $(WEB) $(1)"; pnpm --dir $(WEB) $(1); \
	else \
		echo "no $(WEB)/ directory: skipped pnpm $(1)"; \
	fi
endef

##@ Getting started

.PHONY: help
help: ## List the targets
	@awk 'BEGIN {FS = ":.*## "} \
		/^##@ / {printf "\n%s\n", substr($$0, 5)} \
		/^[a-zA-Z0-9_-]+:.*## / {printf "  %-15s %s\n", $$1, $$2}' $(MAKEFILE_LIST)
	@printf '\nFirst time: make setup, make up (or your own PostgreSQL), make migrate bootstrap, make dev-api.\n'

.PHONY: setup
setup: ## Download dependencies and create .env
	go mod download
	$(call web,install --frozen-lockfile)
	@$(MAKE) --no-print-directory env

.PHONY: env
env: ## Create .env with fresh random keys, unless it exists
	@if [ -f .env ]; then echo ".env exists and was left as it is"; else scripts/gen-env.sh; fi

.PHONY: up
up: ## Start PostgreSQL, MinIO and Mailpit (docker compose)
	docker compose up -d --wait

.PHONY: down
down: ## Stop the docker compose services (their data is kept)
	docker compose down

##@ Database

.PHONY: migrate
migrate: ## Apply the pending schema migrations
	go run ./cmd/alder migrate up

.PHONY: bootstrap
bootstrap: ## Publish the fee schedules and legal documents of config/market.json
	go run ./cmd/alder bootstrap

.PHONY: seed
seed: ## Load the demo data (APP_ENV=local and DEMO_MODE=true only)
	go run ./cmd/alder seed

# Refused for every host but localhost and 127.0.0.1, and for every APP_ENV but local.
.PHONY: demo-reset
demo-reset: ## Recreate the LOCAL database of DATABASE_URL, then migrate, bootstrap and seed it
	go run ./cmd/alder seed -reset

##@ Running

.PHONY: dev-api
dev-api: ## Run the API on HTTP_ADDR (with the workers when RUN_WORKERS_IN_API=true)
	go run ./cmd/alder api

.PHONY: dev-worker
dev-worker: ## Run the job runner and background loops as their own process
	go run ./cmd/alder worker

.PHONY: dev-web
dev-web: ## Run the web application on port 3000 against the local API
	APP_ENV=local DEMO_MODE=true pnpm --dir $(WEB) dev

##@ Generated code

.PHONY: sqlc
sqlc: ## Regenerate the query code of every domain and of lotview (internal/<package>/store)
	@for package in $(SQLC_PACKAGES); do \
		echo "sqlc generate -f internal/$$package/sqlc.yaml"; \
		sqlc generate -f internal/$$package/sqlc.yaml; \
	done

.PHONY: api
api: ## Bundle api/src into api/openapi.yaml and regenerate the web client types
	go run ./tools/apibundle
	$(call web,api:types)

##@ Quality

.PHONY: fmt
fmt: ## Format the Go code and the web application
	gofmt -w $(GO_DIRS)
	$(call web,format)

.PHONY: fmt-check
fmt-check: ## Fail if anything is not formatted
	@unformatted="$$(gofmt -l $(GO_DIRS))"; \
	if [ -n "$$unformatted" ]; then echo "not gofmt-formatted:"; echo "$$unformatted"; exit 1; fi
	$(call web,format:check)

.PHONY: vet
vet: ## go vet
	go vet ./...

.PHONY: lint
lint: ## golangci-lint (when installed) and the web application's linter
	@if command -v golangci-lint >/dev/null 2>&1; then \
		echo "golangci-lint run ./..."; golangci-lint run ./...; \
	else \
		echo "golangci-lint is not installed: skipped"; \
	fi
	$(call web,lint)

.PHONY: test
test: test-go test-web ## Every unit and integration test

.PHONY: test-go
test-go: contract-check ## Go tests against real PostgreSQL, with the race detector
	go test -race -count=1 ./...

.PHONY: test-web
test-web: ## The web application's unit and component tests
	$(call web,test)

.PHONY: e2e
e2e: ## End-to-end suite: starts the API and the web application, runs Playwright
	scripts/e2e.sh

##@ Build and CI

.PHONY: build
build: ## Build bin/alder and the web application
	go build -trimpath -ldflags "-X main.version=$(VERSION)" -o $(BIN) ./cmd/alder
	$(call web,build)

.PHONY: contract-check
contract-check: ## Fail if api/openapi.yaml is not what api/src bundles to
	go run ./tools/apibundle -check

.PHONY: sqlc-check
sqlc-check: sqlc ## Fail if the committed query code is not what sqlc generates
	git diff --exit-code -- $(addsuffix /store,$(addprefix internal/,$(SQLC_PACKAGES)))

.PHONY: vuln
vuln: ## Known vulnerabilities in the Go dependencies (needs govulncheck)
	@if command -v govulncheck >/dev/null 2>&1; then \
		echo "govulncheck ./..."; govulncheck ./...; \
	else \
		echo "govulncheck is not installed: skipped (go install golang.org/x/vuln/cmd/govulncheck@latest)"; \
	fi

.PHONY: check-web
check-web: ## What CI runs for the web application
	$(call web,api:types)
	@if [ -f $(WEB)/package.json ]; then git diff --exit-code -- $(WEB)/src/lib/api; fi
	$(call web,format:check)
	$(call web,lint)
	$(call web,typecheck)
	$(call web,test)
	$(call web,build)
	$(call web,audit --prod --audit-level high)

.PHONY: check
check: fmt-check vet sqlc-check contract-check test-go vuln check-web ## Everything CI runs except the end-to-end suite
	go build ./...
