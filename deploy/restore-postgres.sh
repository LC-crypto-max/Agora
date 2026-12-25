#!/usr/bin/env bash
set -euo pipefail

# Verify and restore an Agora PostgreSQL custom-format dump.
# Usage:
#   ./restore-postgres.sh /var/backups/agora/agora-20261225T000000Z.dump agora_restore_test
# To restore into the live database, stop agora.service first and pass --confirm-live.

if [[ $# -lt 2 ]]; then
  echo "Usage: $0 <dump-file> <target-db> [--confirm-live]" >&2
  exit 2
fi

DUMP_FILE="$1"
TARGET_DB="$2"
CONFIRM_LIVE="${3:-}"
DB_USER="${DB_USER:-agora}"
DB_HOST="${DB_HOST:-/var/run/postgresql}"
DB_PORT="${DB_PORT:-5432}"

if [[ ! -f "$DUMP_FILE" ]]; then
  echo "Dump file not found: $DUMP_FILE" >&2
  exit 1
fi

if [[ -f "${DUMP_FILE}.sha256" ]]; then
  sha256sum -c "${DUMP_FILE}.sha256"
fi

if [[ "$TARGET_DB" == "agora" && "$CONFIRM_LIVE" != "--confirm-live" ]]; then
  echo "Refusing to overwrite live database 'agora' without --confirm-live." >&2
  echo "Stop agora.service first: sudo systemctl stop agora" >&2
  exit 1
fi

pg_restore \
  --host="$DB_HOST" \
  --port="$DB_PORT" \
  --username="$DB_USER" \
  --dbname="$TARGET_DB" \
  --clean \
  --if-exists \
  --no-owner \
  --no-privileges \
  --single-transaction \
  "$DUMP_FILE"

echo "Restore complete into database: ${TARGET_DB}"
