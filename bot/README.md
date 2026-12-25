# market-tracker bot

Watches HKD to CAD conversion timing, plus stocks, crypto and oil. One Go binary (using [discordgo](https://github.com/bwmarrin/discordgo)) collects the data, runs the schedule, talks to Discord and serves the dashboard at `https://market.polardev.org/`.

## Schedule

All times are America/Toronto (override with `TZ`).

| When | What |
|---|---|
| On start and 9:00 daily | Full run: BoC rates, FRED oil, Wise quote, news. If it fails it retries every 15 minutes. |
| Every 15 minutes | Refresh prices, Wise and oil, then check for new highs and lows |
| Every hour | Update the hourly message, only in servers that ran `/digest hourly state:on` |
| 16:00 Mon to Fri | Update the market-close digest message |

## How duplicate posts are prevented

- **One message each**: every channel has one live message, and one digest and one hourly message if used. Each is edited forever, across days and restarts. A new one is created only if Discord says the old one was deleted. If an edit fails for any other reason, the bot waits for the next run.
- **Unclear sends**: if a send times out, the next run searches the channel for the message before posting. This needs the Read Message History permission.
- **Pages**: longer content uses Prev/Next buttons on the same message.
- **One process**: jobs run one after another, and a file lock covers CLI commands run at the same time.
- **Previous days**: the History button on the live message opens a private view, with a menu and Older/Newer buttons. It adds nothing to the channel.
- **Old copies**: buttons on a leftover live message point to the current one and change nothing.

## Configuration

| Variable | Purpose |
|---|---|
| `DISCORD_BOT_TOKEN` | Bot token. Without it only the dashboard runs. |
| `DISCORD_CHANNEL_ID` | Optional. Sends alerts and digests for every server to this one channel. Does not turn on hourly posts. |
| `DISCORD_APPLICATION_ID` | Optional. Looked up from the token when empty. |
| `DISCORD_GUILD_ID` | Optional. Registers commands to one server (instant) instead of globally. |
| `DISCORD_PUBLIC_KEY` | Only needed if the app has an Interactions Endpoint URL (see below). |
| `FRED_API_KEY` | Oil prices |
| `TWELVEDATA_API_KEY` | Optional extra quote source |
| `DATA_DIR` | Database location (default `~/fx_monitor`, `/var/lib/fx_monitor` in Docker) |
| `WEB_ROOT`, `LISTEN_ADDR` | Dashboard files and listen address |

**Slash commands** work two ways. If the Discord Developer Portal has an Interactions Endpoint URL set, Discord sends commands to `/interactions` and `DISCORD_PUBLIC_KEY` is required. If that field is empty, commands arrive over the gateway and nothing else is needed.

**Bot permissions**: View Channel, Send Messages, Embed Links, Read Message History.

## Deployment

Pushing to `main` builds `ghcr.io/polarbaejr/market-tracker` for arm64. To build on the Pi instead:

```bash
cd /mnt/ssd/deploy/market-tracker/deploy
docker compose build && docker compose --env-file .env up -d
```

The database schema is the same as the Python version's, so the existing volume works unchanged.

## CLI

```bash
docker exec market-tracker market-tracker help
docker exec market-tracker market-tracker quote 5000
docker exec market-tracker market-tracker probe AAPL   # is Yahoo working?
docker exec market-tracker market-tracker digest --dry-run
docker exec market-tracker market-tracker instrument list
docker exec market-tracker sqlite3 /var/lib/fx_monitor/market.db 'SELECT date, hkd_cad FROM snapshots ORDER BY date DESC LIMIT 10;'
docker logs -f market-tracker
```

## Development

```bash
cd bot
go test ./...
DATA_DIR=/tmp/market WEB_ROOT=../website/dist go run ./cmd/market-tracker
```

## Notes

- BoC publishes the previous business day's rate, so the 9:00 run sees yesterday's. Wise provides intraday movement. FRED lags 1 to 3 days.
- The Wise comparison and Yahoo chart endpoints are unofficial and can break. A failed source is logged and skipped. If Yahoo fails, US, Hong Kong, Tokyo and Shanghai symbols are fetched from Stooq instead.
- A price that has not updated for 40 minutes is marked ⚪ with "Last updated 3h ago". A closed market does not count as old.
- Instruments with source `yfinance` are fetched from Yahoo's chart API directly, with a Chrome-style TLS handshake (`sources/chrome.go`) like the Python library used. The name is kept so existing rows keep working.
