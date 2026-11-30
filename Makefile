# File metadata (manifest mirror):
# Purpose: Provides the repository command interface for setup, local lifecycle, verification, and deployment targets including .PHONY, help, setup, db-up, db-down, infra-up, infra-down, infra-smoke; it delegates implementation to the owned scripts and Make dependencies.
# Author: Bai Junhao <baijunhao@cq.chinamobile.com>
# Contact: +86 13617696321
# Created: 2026-10-25
# Updated: 2026-11-28
# Revision: r4
# Copyright: See LICENSE
# End file metadata.

.PHONY: help setup db-up db-down dev worker tool-gateway migrate web web-client web-admin web-portal test-unit test-functional test-core-e2e check-fast verify acceptance browser-distributed test-live evaluate browser-install infra-up infra-down infra-smoke app-bootstrap app-config app-preflight app-images-offline apps-up apps-up-fixture apps-down agent-demo rule-shadow decision-baseline decision-baseline-jev generate-openapi check-openapi-generated check-openapi-schema check-openapi-wire metadata-refresh
PYTHON ?= python3
GO ?= go
BUN ?= bun
DATABASE_TARGET ?= development
PLANNER_MODE ?=
BASE_REF ?= $(if $(CAW_FAST_BASE),$(CAW_FAST_BASE),origin/main)

help:
	@echo "setup             install locked Go/web dependencies"
	@echo "infra-up          start PostgreSQL + RustFS + NATS and preserve volumes"
	@echo "infra-down        stop local infrastructure, preserving volumes"
	@echo "infra-smoke       real SQL/S3 round-trip checks (requires running Docker)"
	@echo "app-bootstrap     generate private per-service DB and bearer credentials"
	@echo "app-config        validate both local Compose files without starting services"
	@echo "app-preflight     check ports, isolated SQL/S3, OIDC, toolchain and app images"
	@echo "app-images-offline package current Go binaries and three web entrypoints from cached bases"
	@echo "apps-up           migrate and start one replica of each service, real model profile"
	@echo "apps-up-fixture   migrate and start the explicitly labeled local model fixture"
	@echo "DATABASE_TARGET=development|test selects the isolated app database"
	@echo "PLANNER_MODE=fixed_chain|deterministic|fixture|live overrides the app review planner"
	@echo "dev / web         run API / Vite in separate terminals"
	@echo "worker / tool-gateway  run independent execution and read-only tool processes"
	@echo "                  (need SERVICE_ROLE, the service *_DATABASE_URL, HEALTH_ADDR for the worker, and GATEWAY_ROLE_TOKEN for the tool gateway)"
	@echo "migrate           one-shot schema and service-role migration"
	@echo "web-client / web-admin / web-portal  build independent static entry artifacts"
	@echo "test-unit         discover safe no-database Go tests and run them with race detection"
	@echo "check-fast        scoped PR checks from BASE_REF (default origin/main; CAW_FAST_BASE also works)"
	@echo "metadata-refresh  update existing header mirrors and manifest from committed Git history"
	@echo "verify            format, vet, race, coverage, HTTP system tests, web build, evaluator"
	@echo "acceptance        verify plus real Chromium user journey (release gate)"
	@echo "browser-distributed  drive the running distributed stack (client+admin+portal) in Edge"
	@echo "test-core-e2e     real core browser journeys and OIDC ledger profile"
	@echo "test-functional   complete or filtered functional browser suite"
	@echo "test-live         opt-in external model test, requires configured endpoint"
	@echo "evaluate          generate deterministic synthetic evaluation JSON"
	@echo "agent-demo        run six synthetic Eino control-regression scenarios"
	@echo "rule-shadow       synthetic Eino RulePack experiment, decision disabled by default"
	@echo "decision-baseline real configured chat model on fixed Chinese synthetic decisions"

setup:
	$(GO) mod download
	cd web && $(BUN) install --frozen-lockfile

db-up:
	$(PYTHON) deploy/scripts/infra.py up

db-down:
	$(PYTHON) deploy/scripts/infra.py stop

infra-up:
	$(PYTHON) deployments/local.py infra-up --database-target $(DATABASE_TARGET) $(if $(IDENTITY),--identity,)

infra-down:
	$(PYTHON) deployments/local.py infra-down --database-target $(DATABASE_TARGET) $(if $(IDENTITY),--identity,)

infra-smoke:
	$(PYTHON) deploy/scripts/infra.py smoke

app-bootstrap:
	$(PYTHON) deployments/local.py bootstrap --database-target $(DATABASE_TARGET)

app-config:
	$(PYTHON) deployments/local.py config --database-target $(DATABASE_TARGET)

app-preflight:
	$(PYTHON) deployments/local.py preflight --database-target $(DATABASE_TARGET)

app-images-offline:
	$(PYTHON) -I deployments/scripts/package-app-images.py

apps-up:
	$(PYTHON) deployments/local.py apps-up --database-target $(DATABASE_TARGET) $(if $(PLANNER_MODE),--planner-mode $(PLANNER_MODE),) $(if $(OFFLINE_IMAGES),--offline-images,)

apps-up-fixture:
	$(PYTHON) deployments/local.py apps-up-fixture --database-target $(DATABASE_TARGET) $(if $(PLANNER_MODE),--planner-mode $(PLANNER_MODE),) $(if $(OFFLINE_IMAGES),--offline-images,)

apps-down:
	$(PYTHON) deployments/local.py apps-down --database-target $(DATABASE_TARGET)

dev:
	$(GO) run ./cmd/server

worker:
	$(GO) run ./cmd/worker

tool-gateway:
	$(GO) run ./cmd/toolgateway

migrate:
	$(GO) run ./cmd/migrate

generate-openapi:
	$(GO) generate ./internal/apidocs
	BUN="$(BUN)" $(PYTHON) scripts/generate_openapi_types.py

check-openapi-generated: check-openapi-schema check-openapi-wire

check-openapi-schema:
	$(GO) run ./cmd/openapi-gen --check

check-openapi-wire:
	BUN="$(BUN)" $(PYTHON) scripts/generate_openapi_types.py --check

web-client:
	cd web && $(BUN) run build:client

web-admin:
	cd web && $(BUN) run build:admin

web-portal:
	cd web && $(BUN) run build:portal

web:
	cd web && $(BUN) run dev --host 127.0.0.1

test-unit:
	GO="$(GO)" $(PYTHON) scripts/go_test_scope.py

check-fast:
	GO="$(GO)" BUN="$(BUN)" $(PYTHON) scripts/check_fast.py --base "$(BASE_REF)"

metadata-refresh:
	$(PYTHON) scripts/file_metadata/manifest_tool.py refresh --repo . --base "$(BASE_REF)" --subject HEAD --apply

verify:
	$(PYTHON) scripts/verify.py

acceptance:
	$(PYTHON) scripts/verify.py --browser

browser-distributed:
	$(GO) test -tags "browser distributed" -count=1 -timeout=900s -v ./e2e -run '^TestBrowserDistributed'

# Opt-in real model + real PostgreSQL + standard Playwright functional suite.
test-functional:
	$(GO) test -tags "browser live" -count=1 -timeout=1800s -v ./e2e -run '^TestBrowserFunctionalLive$$'

test-core-e2e:
	@run_id="core-$$(date +%s)-$$$$"; status=0; \
	  E2E_RUN_ID="$$run_id" E2E_REPORT_PROFILE=ordinary $(MAKE) test-functional E2E_FUNCTIONAL_GREP="@core-live" || status=1; \
	  E2E_RUN_ID="$$run_id" E2E_REPORT_PROFILE=oidc $(GO) test -tags "browser live" -count=1 -timeout=1800s -v ./e2e -run '^TestBrowserCoreLedgerOIDC$$' || status=1; \
	  exit $$status

browser-install:
	cd web && $(BUN) x playwright install chromium

test-live:
	$(GO) test -tags live -count=1 -v ./internal/httpapi -run '^TestLive'

evaluate:
	$(GO) run ./cmd/eval -out artifacts/evaluation.json

agent-demo:
	$(GO) run ./cmd/agentdemo -out artifacts/agent-demo.json

rule-shadow:
	$(GO) run ./cmd/ruleshadow -publish-demo -out artifacts/ruleshadow-disabled.json

decision-baseline:
	$(GO) run ./cmd/ruleshadow -publish-demo -mode shadow -backend chat -chat-url http://127.0.0.1:3425/v1 -out artifacts/ruleshadow-chat.json

decision-baseline-jev:
	@test -n "$$TYPESAFE_API_KEY" || (echo "TYPESAFE_API_KEY is required for the Jev shadow benchmark; run: set -a; source .env; set +a" >&2; exit 2)
	$(GO) run ./cmd/ruleshadow -publish-demo -mode shadow -backend jev -out artifacts/ruleshadow-jev.json
