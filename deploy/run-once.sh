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

# Seed an instruments.toml if none exists on the persistent volume so the
# user has a known place to edit holdings.
CFG=/var/lib/fx_monitor/instruments.toml
if [ ! -f "$CFG" ] && [ -f /app/bot/instruments.toml.example ]; then
  echo "[$(date -u +%FT%TZ)] seeding $CFG from example"
  cp /app/bot/instruments.toml.example "$CFG"
fi

# Sync TOML -> DB on every container start.
echo "[$(date -u +%FT%TZ)] syncing instruments config"
python3 /app/bot/src/instruments_pipeline.py --db "$DB" --config "$CFG" --sync || \
  echo "instruments sync failed (continuing)"

exec /app/cron.sh
