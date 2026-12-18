# ──────────────────────────────────────────────────────────────────────────────
# notification-api — Makefile
# Mirrors iam-org-membership's Makefile structure exactly.
# ──────────────────────────────────────────────────────────────────────────────

-include .env

APP_NAME      ?= notification-api
APP_ENV       ?= development
GO            ?= go
BUILD_VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)

# Private modules resolved via SSH key registered with BCBP-SOLUTIONS-FZC-LLC.
export GOPRIVATE  ?= github.com/BCBP-SOLUTIONS-FZC-LLC/*
export GONOSUMDB  ?= github.com/BCBP-SOLUTIONS-FZC-LLC/*

# Docker socket — testcontainers-go needs this on Mac Docker Desktop.
DOCKER_SOCKET     := $(shell [ -S /Users/$(USER)/.docker/run/docker.sock ] && \
                       echo unix:///Users/$(USER)/.docker/run/docker.sock || \
                       echo unix:///var/run/docker.sock)
export DOCKER_HOST ?= $(DOCKER_SOCKET)

export APP_NAME APP_ENV BUILD_VERSION

# ── Test package groups ────────────────────────────────────────────────────────
# Black-box unit tests in test/unit/ — external package, test only public APIs.
# Mirrors iam-org-membership's TEST_UNIT_PKGS := ./test/unit/...
TEST_UNIT_PKGS     := ./test/unit/...

# White-box tests in internal/ — same package, access unexported symbols.
# Mirrors iam-org-membership's TEST_INTERNAL_PKGS := ./internal/adapter/... etc.
TEST_INTERNAL_PKGS := ./internal/...

# Postgres integration tests: test/postgres/ files tagged //go:build postgres.
# They spin one testcontainers Postgres per test; cap parallelism to avoid
# too many containers at once on a dev machine.
# DB integration tests in test/postgres/ and white-box handler tests tagged //go:build postgres
TEST_POSTGRES_PKGS := ./test/postgres/... ./internal/adapter/inbound/http/handler/...

TEST_POSTGRES_PARALLEL ?= 4

# Build tags present in the test tree (used for vet/lint second pass so
# CI's quality gate catches errors in tagged files too).
ALL_TEST_TAGS := postgres

# ── Coverage package list ──────────────────────────────────────────────────────
# Only instrument internal/ (application code). Adapts to whatever packages
# exist without hardcoding, exactly like iam-org-membership.
COVER_PKG_LIST := $(shell $(GO) list ./internal/... 2>/dev/null | tr '\n' ',' | sed 's/,$$//')

# ── Build metadata ─────────────────────────────────────────────────────────────
BUILD_DIR   := bin
LDFLAGS     := -s -w -X main.buildVersion=$(BUILD_VERSION)
IMAGE_NAME  ?= notification-api
IMAGE_TAG   ?= $(BUILD_VERSION)

.DEFAULT_GOAL := help

# ── Help ──────────────────────────────────────────────────────────────────────

.PHONY: help
help:
	@echo "Available commands:"
	@echo ""
	@echo "  make setup             - copy .env-example to .env if missing; install git hooks"
	@echo "  make install-hooks     - (re)install .githooks: pre-commit (.env, tidy, fmt-check, lint, guards),"
	@echo "                           pre-push (make trivy). Re-run whenever .githooks/ changes."
	@echo "  make tidy              - go mod tidy"
	@echo "  make fmt               - gofmt -w ./..."
	@echo "  make fmt-check         - verify gofmt formatting (mirrors CI)"
	@echo "  make vet               - go vet (default + postgres build tag)"
	@echo "  make lint              - golangci-lint (default + postgres build tag)"
	@echo "  make guards            - NOT-OPS-1 (pgcommon), NOT-OPS-2 (repo table access)"
	@echo "  make arch-lint         - go-arch-lint: validate Clean Architecture dependency rules"
	@echo "  make metrics-lint      - Enterprise Platform Observability Standard: .metricslint.yaml"
	@echo "  make dependency-check  - OWASP Dependency-Check (requires NVD_API_KEY + java)"
	@echo "  make swag              - regenerate docs/swagger/{docs.go,swagger.json,swagger.yaml} from"
	@echo "                           handler annotations (requires handler @Summary/@Router annotation)"
	@echo "  make swag-check        - fail if swagger files are stale (mirrors CI)"
	@echo ""
	@echo "  make seed              - seed manual-testing data (requires docker-up + migrate; run before curl tests)"
	@echo "  make test-runner       - run scripts/test_runner.py against the live service on :8080"
	@echo "  make test              - all tests: unit + postgres (requires Docker)"
	@echo "  make test-ci           - unit + postgres in parallel, merge coverage (CI gate)"
	@echo "  make test-unit         - unit tests only, no Docker required"
	@echo "  make test-postgres     - Postgres integration tests (requires Docker)"
	@echo "  make test-race         - all unit tests with -race flag"
	@echo ""
	@echo "  make cover             - test-ci then open HTML coverage report"
	@echo "  make cover-func        - test-ci then print per-function coverage summary"
	@echo ""
	@echo "  make build             - compile server binary to bin/notification-api"
	@echo "  make run               - build then run the server locally"
	@echo "  make ci                - fmt-check + vet + lint + guards + arch-lint + test-ci + build"
	@echo ""
	@echo "  make docker-build      - build Docker image (requires go_private_token)"
	@echo "  make docker-push       - push Docker image"
	@echo "  make docker-up         - start dependencies: Postgres, Valkey, OpenBao, Floci, iam-audit-log, iam-user-profile"
	@echo "  make docker-down       - stop local containers"
	@echo "  make trivy             - build the image and Trivy-scan it (CRITICAL/HIGH/UNKNOWN, fixed only);"
	@echo "                           run by .githooks/pre-push"
	@echo ""
	@echo "  make mod-verify        - go mod verify"
	@echo "  make vuln-check        - govulncheck on internal/"
	@echo "  make clean             - remove bin/, .coverage/, coverage.out/html"

# ── Setup ─────────────────────────────────────────────────────────────────────

.PHONY: setup
setup:
	@test -f .env || (cp .env-example .env 2>/dev/null && echo ".env created from .env-example") || \
	  echo "No .env-example found — create .env manually"
	@$(MAKE) --no-print-directory install-hooks
	@echo "Environment ready (.env, git hooks). Next: make docker-up && make run"

# install-hooks: copy .githooks/* into the repository's hooks directory
# (pre-commit: .env, tidy, fmt-check, lint, guards;
# pre-push: make trivy). Re-run whenever .githooks/ changes.
.PHONY: install-hooks
install-hooks:
	@hooks=$$(git rev-parse --git-path hooks) && mkdir -p "$$hooks" && \
	 for h in pre-commit pre-push; do cp .githooks/$$h "$$hooks/$$h" && chmod +x "$$hooks/$$h"; done && \
	 echo "Installed git hooks (pre-commit, pre-push) into $$hooks"

# ── Go basics ─────────────────────────────────────────────────────────────────

.PHONY: tidy
tidy:
	$(GO) mod tidy

.PHONY: fmt
fmt:
	gofmt -l -w .

.PHONY: fmt-check
fmt-check:
	@unformatted=$$(gofmt -l . 2>/dev/null); \
	if [ -n "$$unformatted" ]; then \
	  echo "FAIL: unformatted files:"; echo "$$unformatted"; exit 1; \
	fi
	@echo "gofmt: all files formatted"

.PHONY: vet
vet:
	$(GO) vet ./...
	$(GO) vet -tags=$(ALL_TEST_TAGS) ./...

.PHONY: mod-verify
mod-verify:
	$(GO) mod verify

.PHONY: vuln-check
vuln-check:
	$(GO) run golang.org/x/vuln/cmd/govulncheck@latest ./internal/...

# arch-lint: validate Clean Architecture dependency rules.
# Requires go-arch-lint: go install github.com/fe3dback/go-arch-lint@latest
# Same scope as iam-org-membership's arch-lint target.
.PHONY: arch-lint
arch-lint:
	go-arch-lint check --project-path .

# dependency-check: run OWASP Dependency-Check locally (requires NVD_API_KEY).
# Same script CI runs; needs Docker+internet for NVD download on first run.
.PHONY: dependency-check
dependency-check:
	@command -v java >/dev/null || { echo "java not found (brew install openjdk)"; exit 1; }
	NVD_API_KEY=$${NVD_API_KEY:?set NVD_API_KEY} bash .github/scripts/dependency-check.sh

# ── Lint ─────────────────────────────────────────────────────────────────────

.PHONY: lint
lint:
	$(GO) tool golangci-lint run ./...
	$(GO) tool golangci-lint run --build-tags=$(ALL_TEST_TAGS) ./...

# guards: invariants an import-level check cannot see — NOT-OPS-1 (SQLSTATE
# literals / hand-rolled SQLState interfaces / session settings must go through
# platform-pgcommon) and NOT-OPS-2 (raw SQL on notification data model tables
# only in internal/repo; migrations and tests are exempt).
.PHONY: guards
guards:
	bash .github/scripts/check-pgcommon.sh
	bash .github/scripts/check-repo-access.sh

# metrics-lint: Enterprise Platform Observability Standard (LLD §11.2).
# Scans monitoring files and runbooks for stale/unregistered platform_* metric
# references using metricslint refs (metricslint v2.11+ CLI — the --config flag
# was removed; refs replaces the source-scan mode for non-running services).
.PHONY: metrics-lint
metrics-lint:
	metricslint refs ./deploy/monitoring/ ./docs/

# swag: regenerate docs/swagger/{docs.go,swagger.json,swagger.yaml} from the
# handler annotations (cmd/server/swagger_info.go global + per-handler @Router).
# Same as commercial-billing. Run after adding @Summary / @Router to handlers.
.PHONY: swag
swag:
	$(GO) tool swag init \
	  -g swagger_info.go \
	  -d cmd/server,internal/adapter/inbound/http/handler \
	  --output docs/swagger \
	  --parseDependency \
	  --parseInternal
	@python3 scripts/patch-swagger-extensions.py
	@echo "docs/swagger/{docs.go,swagger.json,swagger.yaml} regenerated"

# swag-check: fail when handler annotations diverge from the checked-in files.
.PHONY: swag-check
swag-check:
	bash .github/scripts/check-swagger-stale.sh

# seed: insert deterministic manual-testing data into the local Postgres.
# Prerequisites: make docker-up && make migrate.
# Run with the service up (make run) to also seed push devices via API.
.PHONY: seed
seed:
	@bash scripts/seed-master.sh

# test-runner: runs scripts/test_runner.py against the live service.
# Prerequisites: make docker-up && make run (service on :8080, schema migrated).
# Output: Testing/notification-api-results.xlsx (created next to this repo).
# Mirrors iam-org-membership's scripts/test_runner.py pattern.
.PHONY: test-runner
test-runner:
	@python3 scripts/test_runner.py

# ── Tests — private suite targets (write per-suite .coverage/*.out) ──────────

# Ensure the .coverage directory exists before writing profiles.
.coverage:
	@mkdir -p .coverage

# _test-unit: white-box unit tests in internal/ — no Docker required.
# -race + -coverpkg instruments every internal/ package so the postgres suite
# can add incremental coverage on top.
.PHONY: _test-unit
_test-unit: | .coverage
	$(GO) test $(TEST_UNIT_PKGS) $(TEST_INTERNAL_PKGS) \
	  -race -count=1 -timeout 120s \
	  -coverpkg=$(COVER_PKG_LIST) \
	  -coverprofile=.coverage/unit.out

# _test-postgres: Postgres integration tests via testcontainers-go.
# Each test file is tagged //go:build postgres.
# Error reporting mirrors iam-org-membership: captures stdout, prints failing
# test names and exits with the original exit code.
.PHONY: _test-postgres
_test-postgres: | .coverage
	{ $(GO) test $(TEST_POSTGRES_PKGS) \
	  -tags=postgres -race -count=1 -timeout 1500s \
	  -parallel $(TEST_POSTGRES_PARALLEL) \
	  -coverpkg=$(COVER_PKG_LIST) \
	  -coverprofile=.coverage/postgres.out \
	  2>&1; echo $$? >.coverage/postgres.exitcode; } | tee .coverage/postgres.raw; \
	_exit=$$(cat .coverage/postgres.exitcode 2>/dev/null || echo 1); \
	[ "$$_exit" = "0" ] || { \
	  printf '\n\n=== FAILING POSTGRES TESTS ===\n'; \
	  grep '^--- FAIL:' .coverage/postgres.raw || \
	    printf '(no --- FAIL lines — check for DATA RACE or panic above)\n'; \
	  printf '==============================\n\n'; \
	}; \
	exit "$$_exit"

# _merge-coverage: merge per-suite profiles into a single coverage.out.
# Uses scripts/merge_coverage.py (max-count strategy): any block covered by
# at least one suite counts as covered.
.PHONY: _merge-coverage
_merge-coverage:
	@python3 scripts/merge_coverage.py \
	  .coverage/unit.out .coverage/postgres.out \
	  > coverage.out
	@echo "==> coverage.out merged from all suites (max-count strategy)"

# ── Tests — public targets ────────────────────────────────────────────────────

# test-unit: quick iteration without Docker — just unit tests, plain output.
.PHONY: test-unit
test-unit:
	$(GO) test $(TEST_UNIT_PKGS) $(TEST_INTERNAL_PKGS) -count=1 -timeout 60s -v

# test-postgres: run only the Postgres integration suite (requires Docker).
.PHONY: test-postgres
test-postgres:
	$(GO) test $(TEST_POSTGRES_PKGS) \
	  -tags=postgres -count=1 -timeout 900s \
	  -parallel $(TEST_POSTGRES_PARALLEL) -v

# test-race: unit tests with the race detector, plain output (no coverage).
.PHONY: test-race
test-race:
	$(GO) test -race $(TEST_UNIT_PKGS) $(TEST_INTERNAL_PKGS) -count=1 -timeout 120s

# test: all suites in sequence (simpler than test-ci; no coverage merging).
.PHONY: test
test:
	$(MAKE) _test-unit
	$(MAKE) _test-postgres

# test-ci: CI gate — both suites in parallel, then merge coverage.
# Same as iam-org-membership's test-ci.
.PHONY: test-ci
test-ci: | .coverage
	$(MAKE) -j2 _test-unit _test-postgres
	$(MAKE) _merge-coverage

# ── Coverage reporting ────────────────────────────────────────────────────────

# cover: run test-ci then open an HTML coverage report in the browser.
.PHONY: cover
cover: test-ci
	$(GO) tool cover -html=coverage.out

# cover-func: run test-ci then print per-function coverage summary.
# This is the primary CI coverage gate target — mirrors iam-org-membership's
# `make cover-func` exactly.
.PHONY: cover-func
cover-func: test-ci
	$(GO) tool cover -func=coverage.out

# ── Build ─────────────────────────────────────────────────────────────────────

.PHONY: build
build:
	@mkdir -p $(BUILD_DIR)
	CGO_ENABLED=0 $(GO) build -trimpath \
	  -ldflags="$(LDFLAGS)" \
	  -o $(BUILD_DIR)/$(APP_NAME) ./cmd/server
	@echo "Built $(BUILD_DIR)/$(APP_NAME) (version=$(BUILD_VERSION))"
	@# Verify all internal/ packages compile cleanly too.
	$(GO) build ./internal/...

.PHONY: run
run:
	@-lsof -ti :$${PORT:-8080} | xargs kill -9 2>/dev/null; true
	bash -c 'set -a && source .env 2>/dev/null; set +a && BUILD_VERSION=$(BUILD_VERSION) $(GO) run ./cmd/server'

# ── Docker ────────────────────────────────────────────────────────────────────

.PHONY: docker-build
docker-build:
	docker build \
	  --secret id=go_private_token,src=.go_private_token \
	  --build-arg BUILD_VERSION=$(BUILD_VERSION) \
	  -t $(IMAGE_NAME):$(IMAGE_TAG) .

.PHONY: docker-push
docker-push:
	docker push $(IMAGE_NAME):$(IMAGE_TAG)

.PHONY: docker-up
docker-up:
	@echo "Starting Postgres + Valkey + OpenBao + Floci (SNS/SQS/S3) + IAM dependencies..."
	docker compose up -d postgres redis openbao floci floci-ui iam-audit-log iam-user-profile

.PHONY: migrate
migrate:
	@echo "Running notification schema migrations..."
	@set -a && source .env 2>/dev/null; set +a && \
	  MIGRATION_DATABASE_URL=$${MIGRATION_DATABASE_URL:-postgres://notification_migrator:devpassword@localhost:5535/notification?sslmode=disable} \
	  go run github.com/BCBP-SOLUTIONS-FZC-LLC/notification-common/cmd/migrate@v1.0.0-rc.1

.PHONY: docker-down
docker-down:
	docker compose down

# ── Trivy ─────────────────────────────────────────────────────────────────────

# trivy: mirrors ci.yml exactly — CRITICAL/HIGH/UNKNOWN, fixed only, .trivyignore
# applied. Builds the Docker image first, so Docker must be running and
# .go_private_token present. Run by .githooks/pre-push; skip with SKIP_TRIVY=1.
.PHONY: trivy
trivy: docker-build
	@command -v trivy >/dev/null || { echo "trivy not found (brew install trivy)"; exit 1; }
	trivy image --severity CRITICAL,HIGH,UNKNOWN --ignore-unfixed --exit-code 1 \
	  --ignorefile .trivyignore --skip-version-check $(IMAGE_NAME):$(IMAGE_TAG)

# ── CI ────────────────────────────────────────────────────────────────────────

# ci: full quality gate — fmt-check + vet + lint + guards + arch-lint + test-ci + build.
# Mirrors billing's make ci: arch-lint validates Clean Architecture rules.
.PHONY: ci
ci: fmt-check vet lint guards arch-lint test-ci build

# ── Clean ─────────────────────────────────────────────────────────────────────

.PHONY: clean
clean:
	rm -rf $(BUILD_DIR) .coverage coverage.out coverage.html
