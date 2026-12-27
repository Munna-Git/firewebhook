#!/bin/sh
# Runs inside the backup container: one compressed pg_dump now, then once a
# day. Dumps older than KEEP_DAYS are deleted. Restore with:
#   gunzip -c backups/<file>.sql.gz | docker compose ... exec -T db psql -U firewebhook -d firewebhook
set -eu
BACKUP_DIR="${BACKUP_DIR:-/backups}"
KEEP_DAYS="${KEEP_DAYS:-14}"
INTERVAL="${BACKUP_INTERVAL_SECONDS:-86400}"

backup_once() {
  stamp=$(date -u +%Y%m%dT%H%M%SZ)
  tmp="$BACKUP_DIR/.firewebhook-$stamp.sql.gz.partial"
  # --clean --if-exists makes the dump restorable over an existing database.
  if pg_dump --clean --if-exists --no-owner | gzip -9 > "$tmp"; then
    mv "$tmp" "$BACKUP_DIR/firewebhook-$stamp.sql.gz"
    echo "backup: wrote firewebhook-$stamp.sql.gz ($(du -h "$BACKUP_DIR/firewebhook-$stamp.sql.gz" | cut -f1))"
  else
    rm -f "$tmp"
    echo "backup: FAILED at $stamp" >&2
  fi
  find "$BACKUP_DIR" -name 'firewebhook-*.sql.gz' -mtime +"$KEEP_DAYS" -delete
}

mkdir -p "$BACKUP_DIR"
while true; do
  backup_once
  [ "${BACKUP_ONCE:-}" = "1" ] && exit 0
  sleep "$INTERVAL"
done
