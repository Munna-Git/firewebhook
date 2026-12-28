# FireWebhook developer commands. Run `make help`.
-include .env
export

.DEFAULT_GOAL := help
.PHONY: help setup doctor fmt fmt-check vet lint test test-integration test-race check \
        build tidy run-api run-worker run-receiver db-up db-down db-reset db-psql \
        migrate-up migrate-down migrate-new up-app down-app openapi-lint \
        up-observability loadtest check-monitoring \
        web-install web-dev web-check web-build e2e check-deploy

help: ## Show this help
	@grep -hE '^[a-zA-Z_-]+:.*## ' $(firstword $(MAKEFILE_LIST)) | awk 'BEGIN {FS = ":.*## "}; {printf "  %-18s %s\n", $$1, $$2}'

setup: ## First-time setup (make setup MODULE=github.com/you/firewebhook); re-run after each batch
	sh scripts/setup.sh

doctor: ## Check that your machine and repo are ready
	sh scripts/doctor.sh

fmt: ## Format code
	gofmt -w .

fmt-check: ## Fail if any file needs gofmt (what CI runs)
	@test -z "$$(gofmt -l .)" || (echo "needs gofmt:"; gofmt -l .; exit 1)

vet: ## go vet
	go vet ./...

lint: ## golangci-lint (install: https://golangci-lint.run/welcome/install/)
	golangci-lint run

test: ## Unit tests (no database needed)
	go test ./internal/...

test-integration: ## Integration tests (needs `make db-up`)
	go test -count=1 ./test/...

test-race: ## Every test, with the race detector when available (needs `make db-up`; what CI runs)
	@if go test -race -count=1 -run '^$$' ./internal/obs >/dev/null 2>&1; then \
		go test -race -count=1 ./... ; \
	else \
		echo "NOTE: the race detector is not available here (it needs cgo and a C compiler; on Windows"; \
		echo "      install gcc via MSYS2, or run inside WSL). Running the tests WITHOUT -race;"; \
		echo "      CI on Linux still runs them with -race."; \
		go test -count=1 ./... ; \
	fi

check: fmt-check vet test-race ## Everything CI checks except lint

build: ## Build the binaries into ./bin
	go build -o bin/api ./cmd/api
	go build -o bin/worker ./cmd/worker
	go build -o bin/testreceiver ./cmd/testreceiver
	go build -o bin/loadtest ./cmd/loadtest

tidy: ## Sync go.mod and go.sum
	go mod tidy

run-api: ## Run the API locally (needs `make db-up` and `make migrate-up`)
	go run ./cmd/api

run-worker: ## Run the worker locally
	go run ./cmd/worker

run-receiver: ## Run the chaos test receiver on :9000 (paths: /ok /flaky/3 /status/500 /hang ...)
	go run ./cmd/testreceiver

db-up: ## Start Postgres and wait until it is healthy
	docker compose up -d --wait db

db-down: ## Stop Postgres (keeps data)
	docker compose stop db

db-reset: ## Delete all local data and start a fresh Postgres
	docker compose down -v
	docker compose up -d --wait db

db-psql: ## Open a psql shell
	docker compose exec db psql -U $${POSTGRES_USER:-firewebhook} -d $${POSTGRES_DB:-firewebhook}

migrate-up: ## Apply all pending migrations
	docker compose --profile tools run --rm migrate up

migrate-down: ## Roll back the last migration
	docker compose --profile tools run --rm migrate down 1

migrate-new: ## Create a migration: make migrate-new name=add_something
	@test -n "$(name)" || (echo "usage: make migrate-new name=add_something" && exit 1)
	docker compose --profile tools run --rm --user $$(id -u):$$(id -g) migrate create -ext sql -dir /migrations -seq $(name)

up-app: ## Build and run db + api + worker in containers
	docker compose --profile app up --build -d

down-app: ## Stop everything
	docker compose --profile app --profile observability down

up-observability: ## Run the app plus Prometheus (:9090) and Grafana (:3000) in containers
	docker compose --profile app --profile observability up --build -d

loadtest: ## Load test a running API + worker (e.g. make loadtest ARGS="-events 5000 -concurrency 50")
	go run ./cmd/loadtest $(ARGS)

check-monitoring: ## Validate the Prometheus config and run the alert rule tests (uses Docker)
	docker run --rm -v "$(CURDIR)/deploy/prometheus":/etc/prometheus --entrypoint promtool prom/prometheus:v3.17.0 check config /etc/prometheus/prometheus.yml
	docker run --rm -v "$(CURDIR)/deploy/prometheus":/p -w /p --entrypoint promtool prom/prometheus:v3.17.0 check rules alerts.yml
	docker run --rm -v "$(CURDIR)/deploy/prometheus":/p -w /p --entrypoint promtool prom/prometheus:v3.17.0 test rules alerts_test.yml

web-install: ## Install the dashboard's dependencies (Node 20.9+)
	cd web && npm ci

web-dev: ## Run the dashboard on http://localhost:3001 (needs make run-api)
	cd web && npm run dev

web-check: ## Dashboard checks: API types up to date, typecheck, lint
	cd web && npm run check:api && npm run typecheck && npm run lint

web-build: ## Production build of the dashboard
	cd web && npm run build

e2e: ## End-to-end tests: real API + worker + dashboard in a browser (needs make db-up)
	bash scripts/e2e.sh

check-deploy: ## Validate deploy/compose.prod.yml, the Caddyfile and scripts (uses Docker; same as CI)
	sed 's/^POSTGRES_PASSWORD=.*/POSTGRES_PASSWORD=x/; s/^JWT_SECRET=.*/JWT_SECRET=x/; s/^SECRETS_ENCRYPTION_KEY=.*/SECRETS_ENCRYPTION_KEY=x/' deploy/.env.prod.example > .env.check-deploy
	docker compose --env-file .env.check-deploy -f deploy/compose.prod.yml --profile tools config --quiet; status=$$?; rm -f .env.check-deploy; exit $$status
	docker run --rm -e SITE_ADDRESS=example.com -e ACME_EMAIL=ci@example.com -v "$(CURDIR)/deploy/Caddyfile:/etc/caddy/Caddyfile:ro" caddy:2.11.9-alpine caddy validate --config /etc/caddy/Caddyfile --adapter caddyfile
	docker run --rm -v "$(CURDIR):/mnt" -w /mnt koalaman/shellcheck:stable deploy/*.sh scripts/*.sh

openapi-lint: ## Lint docs/openapi.yaml
	docker run --rm -v "$(CURDIR)":/spec redocly/cli lint docs/openapi.yaml
