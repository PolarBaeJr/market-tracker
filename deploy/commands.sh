#!/usr/bin/env bash
set -euo pipefail
export HOME=/root
[ -f /app/env ] && . /app/env
LOG=/var/lib/fx_monitor/cron.log
exec >> "$LOG" 2>&1

python3 /app/bot/src/discord_commands.py --db /var/lib/fx_monitor/market.db || \
  echo "[$(date -u +%FT%TZ)] discord_commands exited non-zero"
