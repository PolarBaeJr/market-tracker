"""CLI for managing instruments and holdings in the live SQLite DB.

Mirrored by discord_commands.py so the same operations can be invoked from
Discord via "!holding ..." / "!instrument ..." messages.

Usage examples:
  python3 manage.py holding set stooq:aapl.us --shares 10 --cost 175.50
  python3 manage.py holding remove stooq:aapl.us
  python3 manage.py holding list
  python3 manage.py instrument add stooq:nvda.us stock stooq nvda.us "NVIDIA" --currency USD
  python3 manage.py instrument disable stooq:aapl.us
  python3 manage.py instrument list
"""

from __future__ import annotations

import argparse
import json
import logging
import sys
from pathlib import Path

import snapshot_store


log = logging.getLogger("manage")


# ----- Holdings -----

def cmd_holding_set(conn, args) -> str:
    inst = snapshot_store.get_instrument(conn, args.instrument)
    if not inst:
        return f"unknown instrument id: {args.instrument}"
    with conn:
        snapshot_store.upsert_holding(
            conn, args.instrument, float(args.shares), float(args.cost), args.notes
        )
    return (
        f"holding set: {inst['display_name']} ({args.instrument}) "
        f"= {args.shares} @ {args.cost} {inst.get('currency') or ''}"
    ).strip()


def cmd_holding_remove(conn, args) -> str:
    inst = snapshot_store.get_instrument(conn, args.instrument)
    name = inst["display_name"] if inst else args.instrument
    with conn:
        snapshot_store.delete_holding(conn, args.instrument)
    return f"holding removed: {name} ({args.instrument})"


def cmd_holding_list(conn, _args) -> str:
    rows = snapshot_store.list_holdings(conn)
    if not rows:
        return "(no holdings)"
    lines = ["holdings:"]
    for r in rows:
        lines.append(
            f"  {r['display_name']:<22} {r['shares']:>10g} @ {r['cost_basis']:>10g} "
            f"{r.get('currency') or '':<3}  id={r['instrument_id']}"
        )
    return "\n".join(lines)


# ----- Instruments -----

def cmd_instrument_add(conn, args) -> str:
    inst = {
        "id": args.id,
        "kind": args.kind,
        "source": args.source,
        "symbol": args.symbol,
        "display_name": args.name,
        "currency": args.currency,
        "include_in_digest": not args.no_digest,
        "enabled": True,
    }
    with conn:
        snapshot_store.upsert_instrument(conn, inst)
    return f"instrument added/updated: {args.name} ({args.id})"


def cmd_instrument_remove(conn, args) -> str:
    with conn:
        # delete cascades to holdings + price_ticks + daily_close
        conn.execute("DELETE FROM instruments WHERE id=?", (args.id,))
    return f"instrument removed: {args.id}"


def cmd_instrument_disable(conn, args) -> str:
    with conn:
        conn.execute("UPDATE instruments SET enabled=0 WHERE id=?", (args.id,))
    return f"instrument disabled: {args.id}"


def cmd_instrument_enable(conn, args) -> str:
    with conn:
        conn.execute("UPDATE instruments SET enabled=1 WHERE id=?", (args.id,))
    return f"instrument enabled: {args.id}"


def cmd_instrument_list(conn, _args) -> str:
    rows = snapshot_store.list_instruments(conn, enabled_only=False)
    if not rows:
        return "(no instruments)"
    lines = ["instruments:"]
    for r in rows:
        status = "on " if r.get("enabled") else "off"
        digest = "📊" if r.get("include_in_digest") else "  "
        lines.append(
            f"  [{status}] {digest} {r['display_name']:<22} {r.get('currency') or '':<3} "
            f"{r['kind']:<8} {r['source']:<10} id={r['id']}"
        )
    return "\n".join(lines)


# ----- arg parser -----

def build_parser() -> argparse.ArgumentParser:
    p = argparse.ArgumentParser(prog="manage", description="Manage instruments + holdings.")
    p.add_argument("--db", type=Path, default=None,
                   help="SQLite path (default ~/fx_monitor/market.db).")
    sp = p.add_subparsers(dest="entity", required=True)

    h = sp.add_parser("holding", help="Manage portfolio holdings.")
    hs = h.add_subparsers(dest="action", required=True)

    hset = hs.add_parser("set", help="Add or update a holding.")
    hset.add_argument("instrument")
    hset.add_argument("--shares", required=True, type=float)
    hset.add_argument("--cost", required=True, type=float, help="Avg cost per share.")
    hset.add_argument("--notes", default=None)
    hset.set_defaults(func=cmd_holding_set)

    hrm = hs.add_parser("remove", help="Remove a holding.")
    hrm.add_argument("instrument")
    hrm.set_defaults(func=cmd_holding_remove)

    hls = hs.add_parser("list", help="Show all holdings.")
    hls.set_defaults(func=cmd_holding_list)

    i = sp.add_parser("instrument", help="Manage instruments (watchlist).")
    isp = i.add_subparsers(dest="action", required=True)

    iadd = isp.add_parser("add", help="Add or update an instrument.")
    iadd.add_argument("id")
    iadd.add_argument("kind")
    iadd.add_argument("source")
    iadd.add_argument("symbol")
    iadd.add_argument("name", help="Display name (quote if it has spaces).")
    iadd.add_argument("--currency", default=None)
    iadd.add_argument("--no-digest", action="store_true", help="Skip in digest.")
    iadd.set_defaults(func=cmd_instrument_add)

    irm = isp.add_parser("remove", help="Remove an instrument and its price history.")
    irm.add_argument("id")
    irm.set_defaults(func=cmd_instrument_remove)

    idis = isp.add_parser("disable", help="Disable without deleting history.")
    idis.add_argument("id")
    idis.set_defaults(func=cmd_instrument_disable)

    ien = isp.add_parser("enable", help="Re-enable a disabled instrument.")
    ien.add_argument("id")
    ien.set_defaults(func=cmd_instrument_enable)

    ilist = isp.add_parser("list", help="Show every instrument.")
    ilist.set_defaults(func=cmd_instrument_list)

    return p


def run(argv: list[str]) -> tuple[int, str]:
    """Invoke a command and return (exit_code, message). Shared by CLI and
    the Discord poller."""
    parser = build_parser()
    try:
        args = parser.parse_args(argv)
    except SystemExit as exc:
        return (exc.code or 2, parser.format_help() if exc.code == 0 else "bad arguments")
    db_path = args.db or snapshot_store.default_db_path()
    conn = snapshot_store.connect(db_path)
    try:
        msg = args.func(conn, args)
    except Exception as exc:
        log.exception("command failed")
        return (1, f"error: {exc}")
    return (0, msg)


def main(argv: list[str] | None = None) -> int:
    logging.basicConfig(level=logging.INFO, format="%(asctime)s [%(name)s] %(message)s")
    code, msg = run(list(argv) if argv is not None else sys.argv[1:])
    print(msg)
    return code


if __name__ == "__main__":
    sys.exit(main())
