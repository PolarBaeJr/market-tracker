# market-tracker bot

Go service that tracks HKD/CAD conversion timing and a watchlist, posts to Discord and serves the dashboard. See `README.md` for behaviour, configuration and CLI.

## Why this exists

The user has HKD funds in HSBC HK and is converting to CAD over several months via Wise. The bot shows when rates are good without manual checking. Higher HKD/CAD is better.

## Layout

- `cmd/market-tracker`: CLI and entry point
- `internal/app`: config, 15-minute scheduler, web server, HTTP interactions endpoint
- `internal/discord`: posting (`publish.go`), slash commands and buttons (`interactions.go`), channel choice (`bot.go`)
- `internal/market`: data pipeline, alert detection, portfolio, dashboard export
- `internal/render`: embeds, kept within Discord's size limits
- `internal/sources`: BoC, FRED, Wise, Google News, Yahoo, Stooq, CoinGecko, Twelve Data
- `internal/store`: SQLite

## Rules to keep

- **Never post on uncertainty.** A failed edit is not a reason to send a new message; only error 10008 (Unknown Message) is. Every kind of post is one message per channel, edited forever through `publish`. `publish_test.go` covers this.
- Reply to interactions within 3 seconds. Call `later` before any network work.
- The store uses a single connection, so do not query while iterating over rows.
- Timestamps use `store.Stamp` (fixed-width UTC) because they are compared as strings. Days are local dates.
- The JSON written by `export.go` must match `website/src/types.ts`.
- Never log full source URLs; the query string can hold API keys.
- Keep cgo off, so the image cross-compiles to arm64.
- The user prefers prose over bullet points in reports the bot generates, and dislikes em dashes.

## Deployment

Docker on the Pi at `/mnt/ssd/deploy/market-tracker/` (SSH alias `pi`, user `polarbaejr`; don't use `pi@raspberrypi.local`). proxy-manager or the host nginx routes `market.polardev.org` to `127.0.0.1:3020`. Secrets live in `deploy/.env` on the Pi (mode 600, gitignored). Don't paste tokens into git.
