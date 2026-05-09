# fx-monitor

Daily Raspberry Pi cron job that tracks USD/CAD, CAD/HKD, WTI, Brent, and relevant FX news. Stdlib-only Python.

## Quick start

```bash
git clone <this-repo> ~/fx-monitor
cd ~/fx-monitor
./install.sh
```

The installer copies the script to `~/fx_monitor/`, runs a smoke test, and offers to add a crontab entry.

## What it does

Once a day, fetches:

1. **Exchange rates** from the Bank of Canada (USD/CAD, HKD/CAD, derived CAD/HKD)
2. **Oil prices** from Yahoo Finance (WTI front-month CL=F, Brent BZ=F)
3. **Wise quote** for a 10000 HKD to CAD bank-funded transfer, including the effective rate after fees
4. **News headlines** from Google News RSS across 6 macro topics

Each snapshot also records rolling-window context (best, worst, or median HKD/CAD across the last 7, 30, 90, and 365 days) so you can tell at a glance whether today is a good day to convert.

Outputs a plain-text report to a rolling log, saves a JSON snapshot for trend tracking, and optionally posts to a Discord webhook.

See `../website/` for a local dashboard that visualizes the snapshots.

## Configuration

Edit the constants near the top of `fx_check.py`:

| Constant | Default | Purpose |
|---|---|---|
| `LOG_DIR` | `~/fx_monitor` | Where logs and snapshots live |
| `DISCORD_WEBHOOK` | `""` | Discord webhook URL for notifications (optional) |
| `NEWS_QUERIES` | 6 macro topics | Google News RSS search terms |

## Files

```
bot/
├── CLAUDE.md           Context for Claude Code when iterating on this
├── README.md           This file
├── src/
│   └── fx_check.py     The script
├── install.sh          One-shot installer for Raspberry Pi
└── crontab.example     Sample cron entry
```

## Manual install

If you don't want to use `install.sh`:

```bash
mkdir -p ~/fx_monitor
cp src/fx_check.py ~/fx_monitor/
chmod +x ~/fx_monitor/fx_check.py
python3 ~/fx_monitor/fx_check.py    # smoke test
crontab -e                          # paste line from crontab.example
```

## Adding Discord notifications

1. In your Discord server, go to a channel's settings, Integrations, Webhooks, New Webhook
2. Copy the webhook URL
3. Edit `~/fx_monitor/fx_check.py` and set `DISCORD_WEBHOOK = "https://discord.com/api/webhooks/..."`
4. Test with `python3 ~/fx_monitor/fx_check.py`

## Quote tool

Convert a specific HKD amount using today's BoC rate and Wise's effective rate, in one prose paragraph. No snapshot is written and Discord is not pinged.

```bash
python3 src/fx_check.py --quote 5000
```

If today's snapshot already exists it is reused; otherwise the BoC and Wise endpoints are called directly.

## Inspecting output

```bash
tail -f ~/fx_monitor/fx_check.log                                  # live logs
ls ~/fx_monitor/snapshots/                                         # all snapshots
cat ~/fx_monitor/snapshots/snapshot_$(date +%Y%m%d).json | jq .    # today's data
```

## Notes

- Requires Python 3.10+ for type union syntax (`dict | None`).
- All data sources are free and unauthenticated. No API keys.
- BoC publishes the previous day's noon rate around 16:30 ET, so 9 AM cron sees yesterday's official rate. Use Frankfurter or Yahoo Finance if you need intraday spot.
- Snapshots accumulate forever. Add a `find ~/fx_monitor/snapshots -mtime +365 -delete` cron entry if you care.
