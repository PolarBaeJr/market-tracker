#!/usr/bin/env bash
set -euo pipefail
export HOME=/root
[ -f /app/env ] && . /app/env
LOG=/var/lib/fx_monitor/cron.log
exec >> "$LOG" 2>&1

echo "[$(date -u +%FT%TZ)] tick start"
# Tick instruments first so the combined alert check inside fx_check sees
# freshly-fetched stock/crypto prices alongside fresh Wise data.
python3 /app/bot/src/instruments_pipeline.py --tick || echo "instruments tick exited non-zero"
python3 /app/bot/src/fx_check.py --tick || echo "fx tick exited non-zero"
python3 /app/website/build_data.py \
  --db /var/lib/fx_monitor/market.db \
  --out /usr/share/nginx/html/data/snapshots.json
echo "[$(date -u +%FT%TZ)] tick done"
