# fx-monitor

Daily and intraday monitor for HKD-to-CAD conversion timing. Tracks USD/CAD, HKD/CAD, WTI, Brent, a live Wise transfer quote, and relevant news headlines. Deployed as a Docker container on a Raspberry Pi; can also run standalone.

## Why this exists

The user has HKD funds in HSBC HK and is converting to CAD over several months via Wise. The bot provides a daily snapshot plus 15-minute Wise/oil ticks of the relevant macro variables to inform conversion timing without needing to manually check rates each day. A static dashboard at `https://market.polardev.org/` visualizes the data; Discord alerts fire on new highs/lows.

## Architecture

Stdlib-only Python (no `pip install`). Sources:

- **FX rates**: Bank of Canada Valet API. Authoritative daily noon rates published ~16:30 ET each business day. (`https://www.bankofcanada.ca/valet/observations/FXUSDCAD,FXHKDCAD/json?recent=1`)
- **Oil**: FRED daily series via `https://api.stlouisfed.org/fred/series/observations` (DCOILWTICO for WTI, DCOILBRENTEU for Brent). Requires `FRED_API_KEY` env var. Has a few-day lag.
- **Wise**: `https://wise.com/gateway/v3/comparisons` (HKD→CAD, 10000 HKD bank-transfer quote). Falls back to `/rates/live` for mid-only on parse failure.
- **News**: Google News RSS for 6 predefined macro queries.

Persistence:
- **SQLite database** at `~/fx_monitor/market.db` (mounted volume in the container). Tables: `snapshots` (one row per day), `news`, `wise_ticks` (intraday Wise quote captures), `alerts_state` (Discord dedupe).
- Rolling log: `~/fx_monitor/fx_check.log` and `~/fx_monitor/cron.log`.

`bot/src/snapshot_store.py` is the SQLite layer. `bot/src/fx_check.py` is the main bot. `bot/src/alerts.py` handles Discord pings. `bot/src/backfill.py` and `bot/src/migrate_to_sqlite.py` are one-shot utilities. `website/build_data.py` reads the DB and writes `snapshots.json` for the dashboard.

## Deployment

The production deploy is **Docker** on the Pi at `/mnt/ssd/deploy/market-tracker/`. The container image bakes `bot/`, `website/dist/`, and `website/build_data.py` together, runs an internal cron (9 AM Toronto daily full run + `*/15` ticks), serves the dashboard via nginx on `127.0.0.1:3020`, and the host's nginx proxies `market.polardev.org` to it.

The SSH alias for the Pi is `pi` (configured in `~/.ssh/config`); user `polarbaejr` on `Polars-Raspberrypi`. Don't use `pi@raspberrypi.local`.

Typical workflow when modifying:

1. Edit locally.
2. `rsync -av bot/ pi:/mnt/ssd/deploy/market-tracker/bot/ --exclude __pycache__`
3. `ssh pi 'cd /mnt/ssd/deploy/market-tracker/deploy && docker compose build && docker compose --env-file .env up -d'`

For a website dist update, also `npm run build` in `website/` and rsync `website/dist/`.

The Pi's `.env` (mode 600, gitignored) holds `FRED_API_KEY`, `DISCORD_BOT_TOKEN`, `DISCORD_CHANNEL_ID`. Don't paste tokens into git.

## Common tasks / feature requests

- **Threshold alerts** beyond the existing high/low detection: extend `bot/src/alerts.py`.
- **Weekly digest**: aggregate snapshots from SQLite into a Sunday post.
- **Trend chart**: the dashboard already does this via Chart.js. ASCII charts in Discord would need new code.
- **Additional FX pairs**: extend the BoC Valet URL with `FXGBPCAD` etc. and add columns to the SQLite schema.

## Configuration

- Constants in `bot/src/fx_check.py`: `LOG_DIR`, `DISCORD_WEBHOOK` (legacy daily-report webhook, separate from the bot-token alerts), `NEWS_QUERIES`, `WISE_SEND_AMOUNT_HKD`.
- Env vars (provided via the container): `FRED_API_KEY`, `DISCORD_BOT_TOKEN`, `DISCORD_CHANNEL_ID`, `TZ`.

## Things to keep in mind

- Stay stdlib-only. Simplicity is part of the design.
- BoC publishes the previous day's noon rate, so a 9 AM cron run sees yesterday's official rate. The dashboard's HKD/CAD is the BoC daily; intraday movement comes from Wise quotes.
- Wise quote endpoint is unofficial; can break. Code falls back gracefully.
- Yahoo's chart endpoint is no longer used (rate-limits Pi-class IPs); we switched to FRED.
- Google News RSS sometimes returns empty for individual queries. The script handles this.
- Discord alerts dedupe by day for HKD/CAD scopes and by hour for the Wise effective scope.
- The user prefers prose over bullet points and dislikes em dashes in chat output. This applies to any reports or notifications the script generates that the user will read.

## Testing

```bash
# Dry run locally (writes to ~/fx_monitor/market.db)
python3 bot/src/fx_check.py

# CLI quote
python3 bot/src/fx_check.py --quote 5000

# Inspect the DB
sqlite3 ~/fx_monitor/market.db 'SELECT date, hkd_cad, wise_effective_rate FROM snapshots ORDER BY date DESC LIMIT 10;'

# Tail the rolling log on the Pi
ssh pi 'docker exec market-tracker tail -f /var/lib/fx_monitor/cron.log'
```
