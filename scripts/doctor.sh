#!/usr/bin/env sh
# Checks everything the Makefile needs and says what to fix.
cd "$(dirname "$0")/.." || exit 1

fail=0
ok()   { printf '  [ok]   %s\n' "$*"; }
bad()  { printf '  [FAIL] %s\n' "$*"; fail=1; }
warn() { printf '  [warn] %s\n' "$*"; }

echo "Tools"
for t in go docker make openssl perl; do
  if command -v "$t" >/dev/null 2>&1; then ok "$t"; else bad "$t is not installed"; fi
done
if docker compose version >/dev/null 2>&1; then ok "docker compose"; else bad "docker compose plugin missing (Docker Desktop or docker-compose-plugin)"; fi
if command -v golangci-lint >/dev/null 2>&1; then ok "golangci-lint"; else warn "golangci-lint not installed (only needed for 'make lint'): https://golangci-lint.run/welcome/install/"; fi

echo "Project"
if [ -f go.mod ]; then
  mod="$(awk '/^module /{print $2; exit}' go.mod)"
  ok "go.mod ($mod)"
  if [ "$mod" = "github.com/Munna-Git/firewebhook" ]; then warn "module path is still the placeholder; fine for local work, change it before publishing"; fi
else
  bad "go.mod missing -> make setup MODULE=github.com/<you>/firewebhook"
fi
if [ -f go.sum ]; then ok "go.sum"; else warn "go.sum missing -> make setup (needed for Docker builds)"; fi

if [ -f .env ]; then
  ok ".env"
  for k in DATABASE_URL JWT_SECRET SECRETS_ENCRYPTION_KEY; do
    if grep -Eq "^${k}=.+" .env; then ok "$k is set"; else bad "$k is empty in .env -> make setup"; fi
  done
else
  bad ".env missing -> make setup"
fi

if ls migrations/*.up.sql >/dev/null 2>&1; then ok "migrations present"; else bad "no migrations in migrations/"; fi

echo "Database"
if docker compose exec -T db pg_isready >/dev/null 2>&1; then
  ok "Postgres container is up"
else
  warn "Postgres is not running -> make db-up"
fi

echo
if [ "$fail" -eq 0 ]; then echo "All required checks passed."; else echo "Fix the [FAIL] items above, then run make doctor again."; fi
exit "$fail"
