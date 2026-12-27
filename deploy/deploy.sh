#!/usr/bin/env bash
# Deploys one build on the server. Run from the deployment folder (where
# compose.prod.yml and .env.prod live), usually by the GitHub Actions deploy
# workflow, or by hand:
#
#   bash deploy.sh <image-tag>     deploy a build (a commit SHA)
#   bash deploy.sh                 redeploy the tag in .env.prod
#
# (Run it with bash: scp and Windows checkouts do not keep the executable bit.)
#
# Steps: pull images, start the database, apply migrations, start or restart
# everything and wait until every health check passes.
set -euo pipefail
cd "$(dirname "$0")"

[ -f .env.prod ] || { echo "deploy: .env.prod not found in $(pwd); run server-setup.sh first" >&2; exit 1; }

# Record the tag in .env.prod so restarts and reboots keep running this build.
if [ -n "${1:-}" ]; then
  tag="$1"
  case "$tag" in *[!A-Za-z0-9._-]*) echo "deploy: invalid image tag '$tag'" >&2; exit 1 ;; esac
  previous=$(sed -n 's/^IMAGE_TAG=//p' .env.prod | tail -n 1)
  if grep -q '^IMAGE_TAG=' .env.prod; then
    sed -i "s/^IMAGE_TAG=.*/IMAGE_TAG=$tag/" .env.prod
  else
    printf 'IMAGE_TAG=%s\n' "$tag" >> .env.prod
  fi
  if grep -q '^PREVIOUS_IMAGE_TAG=' .env.prod; then
    sed -i "s/^PREVIOUS_IMAGE_TAG=.*/PREVIOUS_IMAGE_TAG=$previous/" .env.prod
  else
    printf 'PREVIOUS_IMAGE_TAG=%s\n' "$previous" >> .env.prod
  fi
fi

compose() { docker compose --env-file .env.prod -f compose.prod.yml "$@"; }

echo "deploy: image tag $(sed -n 's/^IMAGE_TAG=//p' .env.prod | tail -n 1)"
mkdir -p backups

echo "deploy: pulling images"
compose --profile tools pull --quiet

echo "deploy: starting the database"
compose up -d --wait db

echo "deploy: applying migrations"
compose --profile tools run --rm migrate

echo "deploy: starting the application"
compose up -d --remove-orphans --wait --wait-timeout 180

echo "deploy: removing images older than a week"
docker image prune -af --filter "until=168h" >/dev/null || true

compose ps
echo "deploy: done"
