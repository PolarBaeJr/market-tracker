#!/usr/bin/env python3
"""
Build website/public/data/snapshots.json from the bot's SQLite database.
Stdlib only.
"""

import argparse
import json
import sys
from datetime import datetime, timezone
from pathlib import Path

REPO_ROOT = Path(__file__).resolve().parent.parent
sys.path.insert(0, str(REPO_ROOT / "bot" / "src"))

import snapshot_store  # noqa: E402


def _series_entry(d, data: dict) -> dict:
    rates = data.get("rates") or {}
    oil = data.get("oil") or {}
    wise = data.get("wise") or {}
    return {
        "date": d.isoformat(),
        "cad_hkd": rates.get("HKD/CAD"),
        "usd_cad": rates.get("USD/CAD"),
        "wti": (oil.get("WTI") or {}).get("price"),
        "brent": (oil.get("Brent") or {}).get("price"),
        "wise_mid": wise.get("mid_rate"),
        "wise_effective": wise.get("effective_rate"),
    }


def main(argv: list[str] | None = None) -> int:
    parser = argparse.ArgumentParser(description="Build snapshots.json for the local dashboard.")
    parser.add_argument(
        "--db",
        type=Path,
        default=snapshot_store.default_db_path(),
        help="SQLite database path (default: ~/fx_monitor/market.db)",
    )
    parser.add_argument(
        "--out",
        type=Path,
        default=REPO_ROOT / "website" / "public" / "data" / "snapshots.json",
        help="Output JSON path",
    )
    args = parser.parse_args(argv)

    conn = snapshot_store.connect(args.db)
    snaps = snapshot_store.load_snapshots(conn)
    series = [_series_entry(d, data) for d, data in snaps]

    latest = snaps[-1][1] if snaps else {}
    if snaps:
        latest_date = snaps[-1][0]
        cad_series = snapshot_store.cad_hkd_series(snaps)
        today_value = (latest.get("rates") or {}).get("HKD/CAD")
        windows = snapshot_store.window_stats(cad_series, today_value, latest_date)
    else:
        windows = []

    out = {
        "generated_at": datetime.now(timezone.utc).isoformat(),
        "series": series,
        "latest": latest,
        "windows": windows,
    }

    args.out.parent.mkdir(parents=True, exist_ok=True)
    args.out.write_text(json.dumps(out, indent=2))
    print(f"Wrote {len(series)} snapshots to {args.out}")
    return 0


if __name__ == "__main__":
    sys.exit(main())
