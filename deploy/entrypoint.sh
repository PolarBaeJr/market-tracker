#!/usr/bin/env bash
set -euo pipefail

# Cron strips environment. Persist the vars we care about so cron.sh / tick.sh
# can source them at the top of each run.
{
  echo "export FRED_API_KEY=${FRED_API_KEY:-}"
  echo "export TWELVEDATA_API_KEY=${TWELVEDATA_API_KEY:-}"
  echo "export TZ=${TZ:-UTC}"
  echo "export DISCORD_BOT_TOKEN=${DISCORD_BOT_TOKEN:-}"
  echo "export DISCORD_CHANNEL_ID=${DISCORD_CHANNEL_ID:-}"
  echo "export DISCORD_PUBLIC_KEY=${DISCORD_PUBLIC_KEY:-}"
  echo "export DISCORD_APPLICATION_ID=${DISCORD_APPLICATION_ID:-}"
  echo "export DISCORD_GUILD_ID=${DISCORD_GUILD_ID:-}"
} > /app/env
chmod 0644 /app/env

exec /usr/bin/supervisord -c /etc/supervisor/supervisord.conf
