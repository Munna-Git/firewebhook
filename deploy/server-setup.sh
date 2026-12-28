#!/usr/bin/env bash
# One-time setup of a fresh Ubuntu server (22.04 or 24.04) for FireWebhook.
#
#   sudo bash server-setup.sh --site 203-0-113-10.sslip.io --email you@example.com \
#        --registry ghcr.io/your-github-user
#
# It installs Docker, adds swap (small servers need it), opens only SSH, HTTP
# and HTTPS in the firewall, caps container log sizes, turns on automatic
# security updates, and creates /opt/firewebhook/.env.prod with fresh secrets.
# Safe to run again: existing secrets are never replaced.
set -euo pipefail

SITE="" EMAIL="" REGISTRY="" APP_DIR="/opt/firewebhook"
while [ $# -gt 0 ]; do
  case "$1" in
    --site) SITE="$2"; shift 2 ;;
    --email) EMAIL="$2"; shift 2 ;;
    --registry) REGISTRY="$(printf '%s' "$2" | tr '[:upper:]' '[:lower:]')"; shift 2 ;;
    --dir) APP_DIR="$2"; shift 2 ;;
    *) echo "unknown option: $1" >&2; exit 1 ;;
  esac
done
[ "$(id -u)" -eq 0 ] || { echo "run with sudo" >&2; exit 1; }
if [ -z "$SITE" ] || [ -z "$EMAIL" ] || [ -z "$REGISTRY" ]; then
  echo "usage: sudo bash server-setup.sh --site <domain or IP.sslip.io> --email <you@example.com> --registry ghcr.io/<github-user>" >&2
  exit 1
fi
DEPLOY_USER="${SUDO_USER:-ubuntu}"
say() { printf '\n==> %s\n' "$*"; }

say "installing Docker"
if ! command -v docker >/dev/null 2>&1; then
  apt-get update -q
  apt-get install -y -q ca-certificates curl
  curl -fsSL https://get.docker.com | sh
fi
usermod -aG docker "$DEPLOY_USER"

say "capping container log size"
if [ ! -f /etc/docker/daemon.json ]; then
  cat > /etc/docker/daemon.json <<'JSON'
{ "log-driver": "json-file", "log-opts": { "max-size": "10m", "max-file": "3" } }
JSON
  systemctl restart docker
fi

say "adding 2 GB of swap (if there is none)"
if [ -z "$(swapon --show --noheadings)" ]; then
  fallocate -l 2G /swapfile
  chmod 600 /swapfile
  mkswap /swapfile >/dev/null
  swapon /swapfile
  grep -q '^/swapfile ' /etc/fstab || echo '/swapfile none swap sw 0 0' >> /etc/fstab
fi

say "firewall: allow SSH, HTTP and HTTPS only"
apt-get install -y -q ufw unattended-upgrades
ufw allow OpenSSH >/dev/null
ufw allow 80/tcp >/dev/null
ufw allow 443/tcp >/dev/null
ufw allow 443/udp >/dev/null
ufw --force enable >/dev/null

say "automatic security updates"
dpkg-reconfigure -f noninteractive unattended-upgrades

say "creating $APP_DIR/.env.prod"
mkdir -p "$APP_DIR/backups"
ENV_FILE="$APP_DIR/.env.prod"
if [ ! -f "$ENV_FILE" ]; then
  cat > "$ENV_FILE" <<ENV
SITE_ADDRESS=$SITE
ACME_EMAIL=$EMAIL
IMAGE_REGISTRY=$REGISTRY
IMAGE_TAG=latest
POSTGRES_PASSWORD=$(openssl rand -hex 24)
JWT_SECRET=$(openssl rand -hex 32)
SECRETS_ENCRYPTION_KEY=$(openssl rand -base64 32)
GRAFANA_ADMIN_PASSWORD=$(openssl rand -hex 12)
RATE_LIMIT_RPS=50
ENV
  echo "created $ENV_FILE with new secrets"
else
  echo "$ENV_FILE already exists; secrets left unchanged"
fi
chmod 600 "$ENV_FILE"
chown -R "$DEPLOY_USER:$DEPLOY_USER" "$APP_DIR"

cat <<DONE

Server ready.
  - Back up $ENV_FILE somewhere safe (a password manager). Without
    SECRETS_ENCRYPTION_KEY, stored endpoint secrets cannot be decrypted.
  - Log out and back in so '$DEPLOY_USER' can use Docker without sudo.
  - Then deploy from GitHub Actions (docs/deployment.md).
DONE
