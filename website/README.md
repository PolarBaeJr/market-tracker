# Market Tracker dashboard

Local-only dashboard for the snapshots produced by `bot/src/fx_check.py`. No auth, no build step. Stdlib Python plus a single CDN script tag for Chart.js.

## Refresh the data

```bash
python3 build_data.py
```

Reads from `~/fx_monitor/snapshots/` (override with `--snapshots PATH`) and writes `public/data/snapshots.json`. Run it after the bot's daily cron, or whenever you want the dashboard to catch up.

## Serve

```bash
python3 -m http.server 8000 -d public
```

Then open <http://localhost:8000>.

## Notes

Local-only, no auth. Pulls snapshots from `~/fx_monitor/snapshots/`. The dashboard renders whatever `build_data.py` produced, so it works offline once the JSON is on disk.
