# Market Tracker dashboard

Vite + React 19 + TypeScript. Charts via Chart.js. Design system in `src/index.css` (Geist fonts, dark-first, hairline aesthetic).

## Setup

    npm install

## Refresh data

From `bot/`:

    go run ./cmd/market-tracker export ../website/public/data/snapshots.json

This reads `~/fx_monitor/market.db` (SQLite, override with `DATA_DIR`) and writes `public/data/snapshots.json`.

## Develop

    npm run dev

Open http://localhost:5173. The page fetches `/data/snapshots.json` on mount.

## Build

    npm run build
    npm run preview

Static output in `dist/`. Local-only, no auth.
