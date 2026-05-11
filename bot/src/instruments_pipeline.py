"""Instrument tick pipeline. Reads enabled instruments from the DB, dispatches
to per-source fetchers in batches, persists price_ticks + daily_close.

Also handles syncing the user's instruments.toml into the DB.
"""

from __future__ import annotations

import argparse
import logging
import os
import sys
import tomllib
from collections import defaultdict
from datetime import date, datetime, timezone
from pathlib import Path

import snapshot_store
from sources import fetch_for


log = logging.getLogger("instruments")


def sync_from_toml(conn, path: Path) -> int:
    if not path.exists():
        log.warning("config file not found: %s", path)
        return 0
    with open(path, "rb") as f:
        cfg = tomllib.load(f)
    instruments = cfg.get("instrument") or []
    holdings = cfg.get("holding") or []

    seen_ids: set[str] = set()
    with conn:
        for inst in instruments:
            snapshot_store.upsert_instrument(conn, inst)
            seen_ids.add(inst["id"])
        # Anything no longer in the file gets disabled (but kept for history).
        cur = conn.execute("SELECT id FROM instruments").fetchall()
        for row in cur:
            if row["id"] not in seen_ids:
                conn.execute(
                    "UPDATE instruments SET enabled=0 WHERE id=?", (row["id"],)
                )

        seen_holdings: set[str] = set()
        for h in holdings:
            iid = h["instrument"]
            snapshot_store.upsert_holding(
                conn, iid, float(h["shares"]), float(h["cost_basis"]),
                h.get("notes"),
            )
            seen_holdings.add(iid)
        cur = conn.execute("SELECT instrument_id FROM holdings").fetchall()
        for row in cur:
            if row["instrument_id"] not in seen_holdings:
                snapshot_store.delete_holding(conn, row["instrument_id"])

    log.info("synced %d instruments and %d holdings from %s",
             len(instruments), len(holdings), path)
    return len(instruments)


def tick(conn) -> int:
    """Fetch latest quote for every enabled instrument, write price_tick +
    update today's daily_close. Returns count of instruments updated."""
    instruments = snapshot_store.list_instruments(conn, enabled_only=True)
    if not instruments:
        return 0

    by_source: dict[str, list[dict]] = defaultdict(list)
    for inst in instruments:
        by_source[inst["source"]].append(inst)

    today = date.today().isoformat()
    written = 0
    with conn:
        for source, items in by_source.items():
            symbols = [i["symbol"] for i in items]
            try:
                quotes = fetch_for(source, symbols)
            except Exception as exc:
                log.warning("source %s failed: %s", source, exc)
                continue
            for inst in items:
                q = quotes.get(inst["symbol"].lower()) or quotes.get(inst["symbol"])
                if not q:
                    continue
                price = q.get("price")
                ts = q.get("ts") or datetime.now(timezone.utc).isoformat()
                if not isinstance(price, (int, float)):
                    continue
                snapshot_store.append_price_tick(conn, inst["id"], ts, float(price))
                snapshot_store.upsert_daily_close(
                    conn, inst["id"], today,
                    q.get("open"), q.get("high"), q.get("low"),
                    float(price), q.get("volume"),
                )
                written += 1
    log.info("tick: %d/%d instruments updated", written, len(instruments))
    return written


def _default_config_path() -> Path:
    env = os.environ.get("INSTRUMENTS_CONFIG")
    if env:
        return Path(env)
    candidates = [
        Path("/var/lib/fx_monitor/instruments.toml"),
        Path(__file__).resolve().parents[1] / "instruments.toml",
    ]
    for c in candidates:
        if c.exists():
            return c
    return candidates[0]


def main(argv: list[str] | None = None) -> int:
    p = argparse.ArgumentParser(description="Instrument tick pipeline.")
    p.add_argument("--db", type=Path, default=None)
    p.add_argument("--config", type=Path, default=None,
                   help="Path to instruments.toml.")
    p.add_argument("--sync", action="store_true",
                   help="Sync instruments+holdings from TOML into DB and exit.")
    p.add_argument("--tick", action="store_true",
                   help="Fetch quotes for all enabled instruments.")
    args = p.parse_args(argv)

    logging.basicConfig(level=logging.INFO, format="%(asctime)s [%(name)s] %(message)s")

    db_path = args.db or snapshot_store.default_db_path()
    conn = snapshot_store.connect(db_path)

    if args.sync or (not args.tick):
        cfg = args.config or _default_config_path()
        sync_from_toml(conn, cfg)
    if args.tick or (not args.sync):
        tick(conn)
    return 0


if __name__ == "__main__":
    sys.exit(main())
