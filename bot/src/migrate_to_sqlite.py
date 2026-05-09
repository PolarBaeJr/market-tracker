#!/usr/bin/env python3
"""
Migrate legacy per-day JSON snapshots into the SQLite market.db.
Idempotent: re-running refreshes rows from the JSON source.

Stdlib only.
"""

import argparse
import logging
import sys
from pathlib import Path

import snapshot_store

log = logging.getLogger("migrate")


def main(argv: list[str] | None = None) -> int:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--snapshots", type=Path, default=snapshot_store.default_snapshots_dir(),
                        help="Legacy snapshot directory (default: ~/fx_monitor/snapshots)")
    parser.add_argument("--db", type=Path, default=snapshot_store.default_db_path(),
                        help="SQLite database path (default: ~/fx_monitor/market.db)")
    parser.add_argument("--force", action="store_true",
                        help="Re-import even if a row already exists for that date")
    parser.add_argument("-v", "--verbose", action="store_true")
    args = parser.parse_args(argv)

    logging.basicConfig(
        level=logging.DEBUG if args.verbose else logging.INFO,
        format="%(asctime)s [%(levelname)s] %(message)s",
    )

    conn = snapshot_store.connect(args.db)
    existing = {
        row["date"]
        for row in conn.execute("SELECT date FROM snapshots").fetchall()
    }

    snap_count = 0
    news_count = 0
    tick_count = 0
    skipped = 0
    for d, data in snapshot_store.iter_legacy_json(args.snapshots):
        if d.isoformat() in existing and not args.force:
            skipped += 1
            continue
        snapshot_store.upsert_snapshot(conn, data)
        snap_count += 1
        news_count += len(data.get("news") or [])
        tick_count += len(data.get("wise_ticks") or [])

    log.info(
        "Imported %d snapshots, %d news rows, %d wise ticks (skipped %d existing).",
        snap_count, news_count, tick_count, skipped,
    )
    print(f"Imported {snap_count} snapshots, {news_count} news rows, {tick_count} wise ticks.")
    return 0


if __name__ == "__main__":
    sys.exit(main())
