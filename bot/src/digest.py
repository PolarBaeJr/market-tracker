"""Market-close digest. Posts a summary to Discord at end of trading day.

Designed for the upcoming generic-instrument refactor: each section is
produced by a formatter registered via @register. To add a stock or crypto
section later, drop a new formatter into the registry — no other code changes.
"""

from __future__ import annotations

import argparse
import logging
import os
import sqlite3
from datetime import date
from pathlib import Path
from typing import Callable

import alerts
import snapshot_store


log = logging.getLogger("digest")


Formatter = Callable[[sqlite3.Connection, date], list[str]]
_REGISTRY: list[tuple[str, Formatter]] = []


def register(name: str):
    def deco(fn: Formatter) -> Formatter:
        _REGISTRY.append((name, fn))
        return fn
    return deco


def _fmt_rate(v: float | None, places: int = 5) -> str:
    if v is None:
        return "—"
    return f"{v:.{places}f}"


def _fmt_money(v: float | None, places: int = 2) -> str:
    if v is None:
        return "—"
    return f"{v:,.{places}f}"


def _fmt_pct(v: float | None, places: int = 2) -> str:
    if v is None:
        return "—"
    sign = "+" if v >= 0 else "−"
    return f"{sign}{abs(v):.{places}f}%"


@register("HKD → CAD")
def _hkd_cad_section(conn: sqlite3.Connection, today_date: date) -> list[str]:
    snap = snapshot_store.load_today_snapshot(conn, today_date)
    if not snap:
        return ["No snapshot recorded today."]
    rates = snap.get("rates") or {}
    wise = snap.get("wise") or {}
    ticks = snap.get("wise_ticks") or []

    boc = rates.get("HKD/CAD")
    effective = wise.get("effective_rate")

    tick_rates = [t.get("effective_rate") for t in ticks if t.get("effective_rate") is not None]
    if isinstance(effective, (int, float)):
        tick_rates.append(effective)
    peak = max(tick_rates) if tick_rates else None
    trough = min(tick_rates) if tick_rates else None
    net = (peak - trough) if peak is not None and trough is not None else None
    range_pct = (net / trough * 100) if net is not None and trough else None

    prior = snapshot_store.previous_snapshot(conn, today_date)
    prior_eff = ((prior or {}).get("wise") or {}).get("effective_rate") if prior else None
    vs_yesterday = ((effective - prior_eff) / prior_eff * 100) if (
        isinstance(effective, (int, float)) and isinstance(prior_eff, (int, float)) and prior_eff
    ) else None

    amount_hkd = 1000
    cad_out = (amount_hkd * effective) if isinstance(effective, (int, float)) else None

    return [
        f"BoC daily         {_fmt_rate(boc, 5)}",
        f"Wise effective    {_fmt_rate(effective, 5)}  (current)",
        f"Today's peak      {_fmt_rate(peak, 5)}",
        f"Today's minimum   {_fmt_rate(trough, 5)}",
        f"Net diff (range)  {_fmt_rate(net, 5)}  ({_fmt_pct(range_pct)})",
        f"vs yesterday      {_fmt_pct(vs_yesterday)}",
        f"1,000 HKD →       {_fmt_money(cad_out, 2)} CAD",
    ]


def build_digest(conn: sqlite3.Connection, today_date: date | None = None) -> str:
    today_date = today_date or date.today()
    header = f"📊 **Market close — {today_date.strftime('%a %b %d, %Y')}**"
    parts: list[str] = [header]
    for name, fn in _REGISTRY:
        try:
            lines = fn(conn, today_date)
        except Exception as exc:
            log.exception("digest section %s failed", name)
            lines = [f"(section failed: {exc})"]
        body = "\n".join(lines)
        parts.append(f"\n**{name}**\n```\n{body}\n```")
    return "".join(parts)


def post_digest(conn: sqlite3.Connection, bot_token: str, channel_id: str) -> bool:
    return alerts.post_bot_message(channel_id, bot_token, build_digest(conn))


def main(argv: list[str] | None = None) -> int:
    parser = argparse.ArgumentParser(description="Post the market-close digest to Discord.")
    parser.add_argument("--db", type=Path, default=None, help="SQLite path.")
    parser.add_argument("--dry-run", action="store_true",
                        help="Print the digest to stdout; don't post to Discord.")
    args = parser.parse_args(argv)

    logging.basicConfig(level=logging.INFO, format="%(asctime)s [%(name)s] %(message)s")

    db_path = args.db or snapshot_store.default_db_path()
    conn = snapshot_store.connect(db_path)

    if args.dry_run:
        print(build_digest(conn))
        return 0

    bot_token = os.environ.get("DISCORD_BOT_TOKEN", "").strip()
    channel_id = os.environ.get("DISCORD_CHANNEL_ID", "").strip()
    if not bot_token or not channel_id:
        log.error("DISCORD_BOT_TOKEN / DISCORD_CHANNEL_ID not set; nothing to send.")
        return 1
    ok = post_digest(conn, bot_token, channel_id)
    if not ok:
        log.error("Failed to post digest.")
        return 1
    log.info("Digest posted.")
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
