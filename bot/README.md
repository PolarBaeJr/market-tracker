# fx-monitor

Daily and intraday monitor for HKD-to-CAD conversion timing. Stdlib-only Python. Production deploy is Docker on a Raspberry Pi; the dashboard at `https://market.polardev.org/` reads the same SQLite database.

## What it does

- **9 AM Toronto** (cron in container): full run. Pulls BoC FX, FRED oil, a Wise quote, and Google News headlines. Writes today's row to SQLite.
- **Every 15 minutes** (cron tick): refreshes Wise effective rate and oil. Appends to the intraday `wise_ticks` table when the quote moves. Tracks today's high water mark on Wise effective.
- **Discord bot** (alerts): pings on new HKD/CAD highs/lows across 7d / 30d / 90d / 365d / all-time scopes, and on new Wise effective extremes. Deduped per day for FX, per hour for Wise.

## Storage

Single SQLite database at `~/fx_monitor/market.db` (mounted volume in the container). Tables:
- `snapshots` — one row per day with FX, oil, Wise headline, news count.
- `news` — headlines per day.
- `wise_ticks` — intraday Wise quote captures.
- `alerts_state` — Discord dedupe.

WAL mode so tick writes don't block the dashboard's reads.

## Deployment

The production deploy is **Docker on the Pi**. From the repo root:

```bash
rsync -av bot/ pi:/mnt/ssd/deploy/market-tracker/bot/ --exclude __pycache__
ssh pi 'cd /mnt/ssd/deploy/market-tracker/deploy && docker compose build && docker compose --env-file .env up -d'
```

The Pi's `.env` holds `FRED_API_KEY`, `DISCORD_BOT_TOKEN`, `DISCORD_CHANNEL_ID`. Don't commit it.

## Configuration

Constants in `src/fx_check.py`:

| Constant | Purpose |
|---|---|
| `LOG_DIR` | Where logs live (default `~/fx_monitor`) |
| `DISCORD_WEBHOOK` | Optional webhook for the legacy daily report (separate from alert bot) |
| `NEWS_QUERIES` | Google News RSS search terms |
| `WISE_SEND_AMOUNT_HKD` | Sample amount for the Wise quote (default 10000) |

Required env vars (provided by `deploy/.env` on the Pi):

| Var | Purpose |
|---|---|
| `FRED_API_KEY` | St Louis Fed API key for oil |
| `DISCORD_BOT_TOKEN` | Bot token for alert pings |
| `DISCORD_CHANNEL_ID` | Channel to post alerts to |
| `TZ` | Container timezone (defaults to `America/Toronto`) |

## CLI

Quote conversion using today's rates:

```bash
python3 src/fx_check.py --quote 5000
```

Light tick-only run (oil + Wise refresh, no news, no daily snapshot rewrite):

```bash
python3 src/fx_check.py --tick
```

Full daily run:

```bash
python3 src/fx_check.py
```

## Inspecting data

On the Pi:

```bash
ssh pi 'docker exec market-tracker tail -f /var/lib/fx_monitor/cron.log'
ssh pi 'docker exec market-tracker sqlite3 /var/lib/fx_monitor/market.db "SELECT date, hkd_cad, wise_effective_rate FROM snapshots ORDER BY date DESC LIMIT 10;"'
```

The dashboard JSON is written to `/usr/share/nginx/html/data/snapshots.json` inside the container after every cron run.

## Notes

- Python 3.10+ required (uses `dict | None` syntax).
- BoC publishes the prior business day's noon rate, so a 9 AM cron run sees yesterday's official rate. Wise gives intraday movement.
- Yahoo's chart endpoint rate-limits Pi-class IPs; we use FRED instead. FRED's series have a 1-3 day publication lag.
- The Wise gateway endpoint is unofficial; the code degrades gracefully if it changes.
