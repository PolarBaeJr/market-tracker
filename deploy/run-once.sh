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

# First-boot seed: only sync the TOML when the instruments table is empty.
# After that, the DB is authoritative and the user manages via commands.
CFG=/var/lib/fx_monitor/instruments.toml
if [ ! -f "$CFG" ] && [ -f /app/bot/instruments.toml.example ]; then
  echo "[$(date -u +%FT%TZ)] seeding $CFG from example"
  cp /app/bot/instruments.toml.example "$CFG"
fi

INSTRUMENT_COUNT=$(python3 -c "import sqlite3; c=sqlite3.connect('$DB'); \
  print(c.execute('SELECT COUNT(*) FROM instruments').fetchone()[0])" 2>/dev/null || echo 0)
if [ "$INSTRUMENT_COUNT" = "0" ]; then
  echo "[$(date -u +%FT%TZ)] empty instruments table; seeding from $CFG"
  python3 /app/bot/src/instruments_pipeline.py --db "$DB" --config "$CFG" --sync || \
    echo "instruments seed failed (continuing)"
else
  echo "[$(date -u +%FT%TZ)] $INSTRUMENT_COUNT instruments already configured; skipping TOML sync"
fi

exec /app/cron.sh
