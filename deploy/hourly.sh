#!/usr/bin/env bash
set -euo pipefail
export HOME=/root
[ -f /app/env ] && . /app/env
LOG=/var/lib/fx_monitor/cron.log
exec >> "$LOG" 2>&1

echo "[$(date -u +%FT%TZ)] hourly start"
python3 /app/bot/src/hourly.py --db /var/lib/fx_monitor/market.db || echo "hourly exited non-zero"
echo "[$(date -u +%FT%TZ)] hourly done"
