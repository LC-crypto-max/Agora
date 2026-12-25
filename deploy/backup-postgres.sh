#!/usr/bin/env bash
set -euo pipefail
umask 077

# Daily PostgreSQL logical backup for Agora.
# Usage:
#   BACKUP_DIR=/var/backups/agora DB_NAME=agora RETENTION_DAYS=14 ./backup-postgres.sh

BACKUP_DIR="${BACKUP_DIR:-/var/backups/agora}"
DB_NAME="${DB_NAME:-agora}"
DB_USER="${DB_USER:-agora}"
DB_HOST="${DB_HOST:-/var/run/postgresql}"
DB_PORT="${DB_PORT:-5432}"
RETENTION_DAYS="${RETENTION_DAYS:-14}"

mkdir -p "$BACKUP_DIR"
STAMP="$(date -u +%Y%m%dT%H%M%SZ)"
OUT_FILE="${BACKUP_DIR}/${DB_NAME}-${STAMP}.dump"

pg_dump \
  --host="$DB_HOST" \
  --port="$DB_PORT" \
  --username="$DB_USER" \
  --dbname="$DB_NAME" \
  --format=custom \
  --compress=6 \
  --no-owner \
  --no-privileges \
  --file="$OUT_FILE"

sha256sum "$OUT_FILE" > "${OUT_FILE}.sha256"

# Verify archive readability immediately after creation.
pg_restore --list "$OUT_FILE" >/dev/null

# Prune backups older than retention window.
find "$BACKUP_DIR" -type f \( -name "${DB_NAME}-*.dump" -o -name "${DB_NAME}-*.dump.sha256" \) -mtime "+${RETENTION_DAYS}" -delete

echo "Backup complete: ${OUT_FILE}"
