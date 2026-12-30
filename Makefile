# Ahoy developer entry points. Run `make help`.
SHELL := /bin/sh
GO ?= go
# AHOY_EXTERNAL_IAM=1 in deploy/.env: use an existing iamkit, not the bundled one.
EXTERNAL_IAM := $(shell grep -s '^AHOY_EXTERNAL_IAM=1' deploy/.env)
# Bots run in this machine with their key, and have pages with an address for them.
BOTS := $(shell grep -s '^AHOY_RUNNER_KEY=.' deploy/.env >/dev/null && echo 1)
PAGES := $(shell grep -s '^AHOY_PAGES_URL=.' deploy/.env >/dev/null && echo 1)
COMPOSE := docker compose -f deploy/docker-compose.yml $(if $(EXTERNAL_IAM),-f deploy/docker-compose.external-iam.yml) $(if $(PAGES),-f deploy/docker-compose.pages.yml) --env-file deploy/.env $(if $(BOTS),--profile bots)

# Local Postgres for tests/dev. Override to point at your own.
AHOY_TEST_DATABASE_URL ?=
AHOY_DATABASE_URL ?= postgres://ahoy:ahoy@127.0.0.1:5432/ahoy?sslmode=disable
export AHOY_TEST_DATABASE_URL

.DEFAULT_GOAL := help
.PHONY: help dev dev-deps dev-server dev-web up down logs ps env keys migrate bootstrap \
        test test-server test-web test-e2e lint lint-server lint-web vet build build-server build-cli build-web fmt tidy

help: ## Show this help
	@grep -E '^[a-zA-Z_-]+:.*## ' $(MAKEFILE_LIST) | awk -F':.*## ' '{printf "  \033[1m%-14s\033[0m %s\n", $$1, $$2}'

# ---- Development -----------------------------------------------------------

dev: dev-deps ## Postgres+iamkit in docker, then Go server and Vite with hot reload
	@$(MAKE) -j2 dev-server dev-web

dev-deps: env keys ## Start only postgres + iamkit (+ management key) in docker
	$(COMPOSE) up -d postgres $(if $(EXTERNAL_IAM),,iamkit iamkit-init)

dev-server: ## Run the Go server; reads server/.env (copy server/.env.example)
	@test -f server/.env || { echo "missing server/.env: cp server/.env.example server/.env"; exit 1; }
	cd server && set -a && . ./.env && set +a && $(GO) run ./cmd/ahoy-server bootstrap --soft >/dev/null && $(GO) run ./cmd/ahoy-server serve

dev-web: ## Run the Vite dev server (proxies /api and /auth to :8080)
	cd web && npm run dev

migrate: ## Apply database migrations (needs AHOY_DATABASE_URL)
	cd server && AHOY_DATABASE_URL='$(AHOY_DATABASE_URL)' $(GO) run ./cmd/ahoy-server migrate

bootstrap: ## Provision iamkit idempotently (needs AHOY_IAMKIT_* env, see .env.example)
	cd server && $(GO) run ./cmd/ahoy-server bootstrap

# ---- Docker compose --------------------------------------------------------

env: ## Create deploy/.env with generated secrets (never overwrites)
	@# No `sed -i`: GNU and BSD (macOS) disagree on its syntax. The temp file means
	@# a failure never leaves a deploy/.env with placeholder secrets behind.
	@if test -f deploy/.env; then echo "deploy/.env already exists"; else \
	  set -eu; umask 077; \
	  tmp=deploy/.env.tmp; trap 'rm -f "$$tmp"' EXIT; \
	  rnd() { openssl rand -hex 24; }; \
	  sed \
	    -e "s|^POSTGRES_PASSWORD=.*|POSTGRES_PASSWORD=$$(rnd)|" \
	    -e "s|^AHOY_DB_PASSWORD=.*|AHOY_DB_PASSWORD=$$(rnd)|" \
	    -e "s|^IAMKIT_DB_PASSWORD=.*|IAMKIT_DB_PASSWORD=$$(rnd)|" \
	    -e "s|^AHOY_SESSION_SECRET=.*|AHOY_SESSION_SECRET=$$(rnd)$$(rnd)|" \
	    -e "s|^OIDC_HMAC_SECRET=.*|OIDC_HMAC_SECRET=$$(rnd)$$(rnd)|" \
	    -e "s|^IAMKIT_ENCRYPTION_KEY=.*|IAMKIT_ENCRYPTION_KEY=$$(openssl rand -base64 32)|" \
	    -e "s|^AHOY_BOOTSTRAP_OWNER_PASSWORD=.*|AHOY_BOOTSTRAP_OWNER_PASSWORD=Ahoy-$$(rnd)|" \
	    deploy/.env.example > "$$tmp"; \
	  mv "$$tmp" deploy/.env; \
	  echo "created deploy/.env (owner password is inside it)"; fi

keys: ## Create the iamkit JWT signing key (never overwrites)
	@mkdir -p deploy/secrets
	@test -f deploy/secrets/jwt.pem || { openssl genrsa -out deploy/secrets/jwt.pem 4096 && chmod 0644 deploy/secrets/jwt.pem; }

up: env keys ## Build and start the whole stack (http://localhost:8080)
	$(if $(EXTERNAL_IAM),$(COMPOSE) up -d --wait postgres)
	$(COMPOSE) up -d --build

down: ## Stop the stack (keeps data)
	$(COMPOSE) down

logs: ## Follow logs
	$(COMPOSE) logs -f --tail=100

ps: ## Show service status
	$(COMPOSE) ps

# ---- Quality ---------------------------------------------------------------

test: test-server test-web ## Run all tests (set AHOY_TEST_DATABASE_URL for the Postgres ones)

test-server: ## Go tests; Postgres tests are skipped unless AHOY_TEST_DATABASE_URL is set
	cd server && $(GO) test ./... -count=1
	cd connectors/whatsapp && $(GO) test ./... -count=1

test-web: ## Web tests (vitest)
	cd web && npm test

test-e2e: ## Ahoy against a real iamkit (AHOY_E2E_IAMKIT_BIN, AHOY_E2E_IAMKIT_DATABASE_URL, AHOY_TEST_DATABASE_URL)
	cd server && $(GO) test ./e2e/ -count=1 -v

lint: lint-server lint-web ## Lint, vet and typecheck everything

vet:
	cd server && $(GO) vet ./...

lint-server: vet
	cd server && golangci-lint run ./...
	cd connectors/whatsapp && $(GO) vet ./... && golangci-lint run -c ../../server/.golangci.yml ./...

lint-web:
	cd web && npm run lint && npm run typecheck

fmt: ## Format Go code
	cd server && gofmt -w .

tidy:
	cd server && $(GO) mod tidy

build: build-server build-cli build-web ## Build the server, the ahoy program and the web bundle

build-server:
	cd server && CGO_ENABLED=0 $(GO) build -trimpath -o ../bin/ahoy-server ./cmd/ahoy-server

build-cli: ## Build bin/ahoy, the program people install on their machine
	cd server && CGO_ENABLED=0 $(GO) build -trimpath -o ../bin/ahoy ./cmd/ahoy

build-web:
	cd web && npm run build
