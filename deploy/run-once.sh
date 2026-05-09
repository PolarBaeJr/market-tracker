#!/usr/bin/env bash
# One-shot bootstrap: produce snapshots.json on container start so the
# dashboard has data immediately rather than waiting until 9 AM cron fires.
set -euo pipefail

DB=/var/lib/fx_monitor/market.db
SNAPS=/var/lib/fx_monitor/snapshots

if [ ! -f "$DB" ] && [ -d "$SNAPS" ] && [ -n "$(ls -A "$SNAPS" 2>/dev/null || true)" ]; then
  echo "[$(date -u +%FT%TZ)] migrating legacy JSON snapshots into $DB"
  python3 /app/bot/src/migrate_to_sqlite.py --snapshots "$SNAPS" --db "$DB"
fi

exec /app/cron.sh
