#!/usr/bin/env sh
# One-time and re-runnable project setup. Safe to run again at any time:
# run it after every batch of new files.
#
#   make setup MODULE=github.com/<you>/firewebhook     (first time)
#   make setup                                          (afterwards)
#
# It (1) creates .env with generated secrets (and adds settings introduced by
# later batches), (2) initialises go.mod,
# (3) rewrites the placeholder import path in new files to your module path,
# and (4) runs `go mod tidy`.
set -eu
cd "$(dirname "$0")/.."

PLACEHOLDER="github.com/Munna-Git/firewebhook"
MODULE="${MODULE:-}"

say() { printf '==> %s\n' "$*"; }

# --- 1. .env -------------------------------------------------------------
if [ ! -f .env ]; then
  cp .env.example .env
  say "created .env from .env.example"
fi

# Windows editors may save .env with CRLF line endings; make would then pass a
# hidden carriage return into every value. Normalise to LF.
if grep -q "$(printf '\r')" .env 2>/dev/null; then
  tr -d '\r' < .env > .env.tmp && mv .env.tmp .env
  say "converted .env to LF line endings"
fi

# Settings added in later batches: append any key that .env.example has and
# .env lacks, with its example value. Existing values are never changed.
added=""
while IFS= read -r line || [ -n "$line" ]; do
  line=$(printf '%s' "$line" | tr -d '\r')
  case "$line" in ''|'#'*) continue ;; esac
  key=${line%%=*}
  [ "$key" = "$line" ] && continue
  if ! grep -Eq "^${key}=" .env; then
    printf '%s\n' "$line" >> .env
    added="$added $key"
  fi
done < .env.example
[ -n "$added" ] && say "added new settings to .env:$added"

set_if_empty() {
  key="$1"; val="$2"
  if grep -Eq "^${key}=.+" .env; then
    return 0
  fi
  if grep -Eq "^${key}=" .env; then
    awk -v k="$key" -v v="$val" 'BEGIN{FS=OFS="="} $1==k && $2=="" {print k "=" v; next} {print}' .env > .env.tmp
    mv .env.tmp .env
  else
    printf '%s=%s\n' "$key" "$val" >> .env
  fi
  say "generated $key"
}

if command -v openssl >/dev/null 2>&1; then
  set_if_empty JWT_SECRET "$(openssl rand -hex 32)"
  set_if_empty SECRETS_ENCRYPTION_KEY "$(openssl rand -base64 32)"
else
  say "openssl not found: fill JWT_SECRET and SECRETS_ENCRYPTION_KEY in .env yourself"
fi

# --- 2. go.mod -----------------------------------------------------------
if [ ! -f go.mod ]; then
  if [ -z "$MODULE" ]; then
    echo "go.mod is missing. Run: make setup MODULE=github.com/<you>/firewebhook" >&2
    exit 1
  fi
  go mod init "$MODULE"
  say "created go.mod for $MODULE"
fi
CURRENT="$(awk '/^module /{print $2; exit}' go.mod)"

# --- 3. import path ------------------------------------------------------
# Every file we hand you imports the placeholder path. Point them at yours.
if [ "$CURRENT" != "$PLACEHOLDER" ]; then
  FILES="$(grep -rl --include='*.go' "$PLACEHOLDER" . || true)"
  if [ -n "$FILES" ]; then
    # shellcheck disable=SC2086
    perl -pi -e "s#\Q$PLACEHOLDER\E#$CURRENT#g" $FILES
    say "rewrote import paths to $CURRENT"
  fi
fi

# --- 4. dependencies -----------------------------------------------------
if [ "${SKIP_TIDY:-}" = "1" ]; then
  say "skipping go mod tidy (SKIP_TIDY=1)"
else
  say "running go mod tidy"
  go mod tidy
fi

say "done. Next: make doctor, make db-up, make migrate-up, make check"
