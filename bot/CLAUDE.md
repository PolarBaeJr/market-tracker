# fx-monitor

Daily monitor for HKD-to-CAD conversion timing. Tracks USD/CAD, CAD/HKD, WTI, and Brent crude prices, plus relevant news headlines. Runs as a cron job on a Raspberry Pi.

## Why this exists

The user has HKD funds in HSBC HK and is converting to CAD over several months via Wise. This script provides a daily snapshot of the relevant macro variables to inform conversion timing without needing to manually check rates each day.

## Architecture

Single-file Python script, standard library only (no `pip install` required, runs on stock Raspberry Pi OS). Three data sources, all free and unauthenticated:

- **FX rates**: Bank of Canada Valet API (`https://www.bankofcanada.ca/valet/observations/FXUSDCAD,FXHKDCAD/json?recent=1`). Authoritative daily noon rates published ~16:30 ET each business day.
- **Oil**: Yahoo Finance public chart API (`https://query1.finance.yahoo.com/v8/finance/chart/CL=F` and `BZ=F`). Real-time futures.
- **News**: Google News RSS for 6 predefined queries. Headlines only, no full article fetching.

Outputs:
- Rolling log: `~/fx_monitor/fx_check.log`
- Daily JSON snapshot: `~/fx_monitor/snapshots/snapshot_YYYYMMDD.json` (used to compute day-over-day deltas). Keys: `timestamp`, `rates`, `oil`, `news`, `wise` (Wise comparisons quote with mid rate, fee, received CAD, effective rate), `windows` (rolling 7/30/90/365-day rank stats for HKD/CAD).
- Optional Discord webhook posting (commented out by default; set `DISCORD_WEBHOOK` constant in the script)

Snapshot loading and rolling-window math live in `src/snapshot_store.py`. Both `fx_check.py` and `website/build_data.py` import from it.

## Deployment target

Raspberry Pi (any model) running Raspberry Pi OS or similar Debian-based Linux. Python 3.10+ required (uses `dict | None` syntax). The Pi already exists and is reachable; the user has SSH access set up.

## Common tasks

When asked to deploy or modify, prefer doing the work over SSH against the Pi rather than copying files manually. Typical workflow:

1. `scp fx_check.py pi@raspberrypi.local:~/fx_monitor/fx_check.py`
2. `ssh pi@raspberrypi.local "python3 ~/fx_monitor/fx_check.py"` to test
3. `ssh pi@raspberrypi.local "crontab -l"` to inspect existing cron, then update if needed

When asked to add features, common requests are likely to be:
- **Threshold alerts**: post to Discord only when CAD/HKD crosses a target value
- **Weekly summary**: aggregate the daily snapshots into a Sunday digest
- **Trend chart**: render saved snapshots as a chart (matplotlib would require pip install; prefer ASCII or generated SVG to stay stdlib-only)
- **Additional pairs**: GBP, EUR, JPY are easy to add (extend the BoC Valet URL with `FXGBPCAD`, etc.)

## Configuration points

All in `fx_check.py` near the top:
- `LOG_DIR`: where logs and snapshots live (default `~/fx_monitor`)
- `DISCORD_WEBHOOK`: leave blank to skip Discord posting
- `NEWS_QUERIES`: list of Google News search terms

## Things to keep in mind

- Stay stdlib-only unless there's a strong reason to add a dependency. The Pi may not have pip easily available, and the simplicity is part of the design.
- The BoC API publishes the previous day's noon rate, so a 9 AM cron run sees yesterday's official rate. For intraday spot, swap to Frankfurter API (`https://api.frankfurter.app/latest?from=CAD&to=USD,HKD`) or Yahoo Finance.
- Yahoo's chart endpoint occasionally 429s if hit hard. Once-daily is fine.
- Google News RSS sometimes returns empty for individual queries. The script handles this gracefully.
- The user prefers prose over bullet points and dislikes em dashes in chat output. This applies to any reports or notifications the script generates that the user will read.

## Testing

```bash
# Dry run (no Discord post even if webhook is set)
python3 fx_check.py

# Inspect today's snapshot
cat ~/fx_monitor/snapshots/snapshot_$(date +%Y%m%d).json | python3 -m json.tool

# Tail the rolling log
tail -f ~/fx_monitor/fx_check.log
```
