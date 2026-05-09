# Market Tracker dashboard

Vite + React + TypeScript + Tailwind + shadcn/ui. Reads bot snapshots from `~/fx_monitor/snapshots/` via `build_data.py`.

## Setup

    npm install

## Refresh data

    python3 build_data.py

This reads `~/fx_monitor/snapshots/*.json` and writes `public/data/snapshots.json`.

## Develop

    npm run dev

Open http://localhost:5173. The page fetches `/data/snapshots.json` on mount.

## Build

    npm run build
    npm run preview

Static output in `dist/`. Local-only, no auth.
