#!/usr/bin/env bash
set -euo pipefail
export HOME=/root
[ -f /app/env ] && . /app/env
LOG=/var/lib/fx_monitor/cron.log
exec >> "$LOG" 2>&1

echo "[$(date -u +%FT%TZ)] digest start"
python3 /app/bot/src/digest.py --db /var/lib/fx_monitor/market.db || echo "digest exited non-zero"
echo "[$(date -u +%FT%TZ)] digest done"
