#!/usr/bin/env bash
# End-to-end tests: starts the real API, worker and chaos receiver against a
# throwaway database, builds the dashboard, and runs the Playwright tests.
# Used by `make e2e` locally and by CI. Needs Postgres running (make db-up),
# Go, Node 20.9+, and (first time) `npx playwright install chromium` in web/.
set -euo pipefail
cd "$(dirname "$0")/.."

API_PORT=18080
WEB_PORT=13001
RCV_PORT=19000
DB_NAME=firewebhook_e2e
ADMIN_URL="${E2E_ADMIN_URL:-postgres://firewebhook:firewebhook@localhost:5432/postgres?sslmode=disable}"
DB_URL="${ADMIN_URL%/*}/${DB_NAME}?sslmode=disable"

say() { printf '==> %s\n' "$*"; }

# psql from the host if installed, otherwise through the compose container.
psql_run() { # db, then SQL on stdin
  if command -v psql >/dev/null 2>&1; then
    psql "${ADMIN_URL%/*}/$1?sslmode=disable" -v ON_ERROR_STOP=1 -q
  else
    docker compose exec -T db psql -U "${POSTGRES_USER:-firewebhook}" -d "$1" -v ON_ERROR_STOP=1 -q
  fi
}

say "fresh database $DB_NAME"
printf 'DROP DATABASE IF EXISTS %s WITH (FORCE);\nCREATE DATABASE %s;\n' "$DB_NAME" "$DB_NAME" | psql_run postgres
for f in migrations/*.up.sql; do psql_run "$DB_NAME" < "$f"; done # globs expand in sorted order

say "building API, worker and test receiver"
EXE=""; [ "$(go env GOOS)" = "windows" ] && EXE=".exe"
mkdir -p bin/e2e
go build -o "bin/e2e/api$EXE" ./cmd/api
go build -o "bin/e2e/worker$EXE" ./cmd/worker
go build -o "bin/e2e/testreceiver$EXE" ./cmd/testreceiver

PIDS=()
cleanup() { for p in "${PIDS[@]:-}"; do [ -n "$p" ] && kill "$p" 2>/dev/null || true; done; }
trap cleanup EXIT

# Settings for the processes under test. Local destinations are allowed because
# the receiver runs on localhost; metrics servers are off to avoid port clashes.
export DATABASE_URL="$DB_URL" APP_ENV=dev LOG_LEVEL=warn HTTP_ADDR=":$API_PORT" \
  JWT_SECRET="e2e-jwt-secret-0123456789abcdef0123456789" \
  SECRETS_ENCRYPTION_KEY="MDEyMzQ1Njc4OWFiY2RlZjAxMjM0NTY3ODlhYmNkZWY=" \
  ALLOW_LOCAL_DESTINATIONS=true API_METRICS_ADDR='' WORKER_METRICS_ADDR='' \
  WORKER_POLL_INTERVAL=200ms RATE_LIMIT_RPS=0 TRUSTED_PROXIES=''

mkdir -p web/test-results
"bin/e2e/testreceiver$EXE" -addr ":$RCV_PORT" > web/test-results/receiver.log 2>&1 & PIDS+=($!)
"bin/e2e/api$EXE" > web/test-results/api.log 2>&1 & PIDS+=($!)
"bin/e2e/worker$EXE" > web/test-results/worker.log 2>&1 & PIDS+=($!)

say "waiting for the API"
for _ in $(seq 1 50); do
  curl -sf "http://localhost:$API_PORT/readyz" >/dev/null && break
  sleep 0.2
done
curl -sf "http://localhost:$API_PORT/readyz" >/dev/null || { echo "API did not start; see web/test-results/api.log"; exit 1; }

cd web
[ -d node_modules ] || { say "installing dashboard dependencies"; npm ci; }
say "building the dashboard"
npm run build

say "running Playwright"
E2E_API_URL="http://localhost:$API_PORT" E2E_RECEIVER_URL="http://localhost:$RCV_PORT" E2E_WEB_PORT="$WEB_PORT" \
  npx playwright test "$@"
