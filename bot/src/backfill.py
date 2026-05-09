#!/usr/bin/env python3
"""
Backfill historical FX snapshots from Bank of Canada Valet observations.
For each business day in the requested range, write a snapshot row with
just the rates block populated. Oil, Wise, and news cannot be recovered
retroactively and stay empty.

Stdlib only. Idempotent: existing snapshot rows are skipped unless --force.
"""

import argparse
import json
import logging
import sys
from datetime import date, datetime, timedelta, timezone
from pathlib import Path
from urllib.error import URLError
from urllib.request import Request, urlopen

import snapshot_store

log = logging.getLogger("backfill")


def fetch_observations(start: date, end: date) -> list[dict]:
    url = (
        "https://www.bankofcanada.ca/valet/observations/"
        f"FXUSDCAD,FXHKDCAD/json?start_date={start.isoformat()}&end_date={end.isoformat()}"
    )
    req = Request(url, headers={"User-Agent": "fx-monitor-backfill/1.0"})
    try:
        with urlopen(req, timeout=30) as resp:
            data = json.loads(resp.read().decode("utf-8"))
    except (URLError, TimeoutError, json.JSONDecodeError) as exc:
        log.error("BoC fetch failed: %s", exc)
        return []
    return data.get("observations") or []


def build_snapshot(obs: dict) -> tuple[date, dict] | None:
    try:
        d = datetime.strptime(obs["d"], "%Y-%m-%d").date()
        usd_cad = float(obs["FXUSDCAD"]["v"])
        hkd_cad = float(obs["FXHKDCAD"]["v"])
    except (KeyError, ValueError, TypeError):
        return None
    snapshot = {
        "timestamp": datetime.combine(d, datetime.min.time(), tzinfo=timezone.utc).isoformat(),
        "rates": {
            "date": obs["d"],
            "USD/CAD": usd_cad,
            "HKD/CAD": hkd_cad,
            "CAD/USD": round(1.0 / usd_cad, 6),
            "CAD/HKD": round(1.0 / hkd_cad, 6),
        },
        "oil": {},
        "wise": {},
        "news": [],
        "windows": [],
        "source": "boc-backfill",
    }
    return d, snapshot


def main(argv: list[str] | None = None) -> int:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--days", type=int, default=365, help="Days back from today (default 365)")
    parser.add_argument("--db", type=Path, default=snapshot_store.default_db_path(),
                        help="SQLite database path (default: ~/fx_monitor/market.db)")
    parser.add_argument("--force", action="store_true", help="Overwrite existing snapshot rows")
    parser.add_argument("-v", "--verbose", action="store_true")
    args = parser.parse_args(argv)

    logging.basicConfig(
        level=logging.DEBUG if args.verbose else logging.INFO,
        format="%(asctime)s [%(levelname)s] %(message)s",
    )

    conn = snapshot_store.connect(args.db)

    end = date.today()
    start = end - timedelta(days=args.days)
    log.info("Backfilling BoC FX from %s to %s into %s", start, end, args.db)

    observations = fetch_observations(start, end)
    if not observations:
        log.error("No observations returned. Aborting.")
        return 1

    existing = {
        row["date"]
        for row in conn.execute("SELECT date FROM snapshots").fetchall()
    }

    written = 0
    skipped = 0
    for obs in observations:
        result = build_snapshot(obs)
        if result is None:
            continue
        d, snapshot = result
        if d.isoformat() in existing and not args.force:
            skipped += 1
            continue
        snapshot_store.upsert_snapshot(conn, snapshot)
        written += 1

    log.info("Wrote %d new snapshot row(s); skipped %d existing", written, skipped)
    return 0


if __name__ == "__main__":
    sys.exit(main())
