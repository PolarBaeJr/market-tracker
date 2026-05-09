#!/usr/bin/env bash
set -euo pipefail

# Cron strips environment. Persist the vars we care about so cron.sh / tick.sh
# can source them at the top of each run.
{
  echo "export TZ=${TZ:-UTC}"
} > /app/env
chmod 0644 /app/env

exec /usr/bin/supervisord -c /etc/supervisor/supervisord.conf
