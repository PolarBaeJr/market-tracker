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
import discord_helpers
import portfolio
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


def _instrument_lines(conn: sqlite3.Connection, today_date: date) -> list[tuple[str, list[str]]]:
    """One block per enabled instrument with `include_in_digest=1`."""
    blocks: list[tuple[str, list[str]]] = []
    for inst in snapshot_store.list_instruments(conn, enabled_only=True):
        if not inst.get("include_in_digest"):
            continue
        iid = inst["id"]
        rng = snapshot_store.today_range(conn, iid, today_date)
        prev = snapshot_store.previous_close(conn, iid, today_date)
        latest = snapshot_store.latest_price(conn, iid)
        if not latest:
            continue
        price = latest["price"]
        peak = rng["high"] if rng else price
        low = rng["low"] if rng else price
        net = peak - low if peak is not None and low is not None else None
        net_pct = (net / low * 100) if (net is not None and low) else None
        vs_prev = (
            (price - prev["close"]) / prev["close"] * 100
            if prev and prev.get("close") else None
        )
        lines = [
            f"Current           {_fmt_rate(price, 4)} {inst.get('currency') or ''}".rstrip(),
            f"Today's peak      {_fmt_rate(peak, 4)}",
            f"Today's minimum   {_fmt_rate(low, 4)}",
            f"Net diff (range)  {_fmt_rate(net, 4)}  ({_fmt_pct(net_pct)})",
            f"vs prev close     {_fmt_pct(vs_prev)}",
        ]
        blocks.append((f"{inst['display_name']} ({inst.get('kind') or ''})".strip(), lines))
    return blocks


def _portfolio_section(conn: sqlite3.Connection, today_date: date) -> list[str]:
    p = portfolio.compute(conn, today_date)
    positions = p["positions"]
    if not positions:
        return []
    totals = p["totals"]
    lines: list[str] = []
    if totals.get("market_value_cad") is not None:
        lines.append(
            f"Total CAD value   {_fmt_money(totals['market_value_cad'], 2)}  "
            f"P/L {_fmt_money(totals.get('pl_cad'), 2)}  "
            f"({_fmt_pct(totals.get('pl_pct'))})"
        )
        lines.append("")
    for pos in positions:
        sym = pos["display_name"]
        cur = pos.get("currency") or ""
        line = (
            f"{sym:<20} {pos['shares']:>10.4f} @ {_fmt_money(pos['last_price'], 2):>10} {cur:<3} "
            f"{_fmt_pct(pos.get('day_change_pct')):>8}  "
            f"P/L {_fmt_money(pos.get('pl_native'), 2)} ({_fmt_pct(pos.get('pl_pct'))})"
        )
        lines.append(line)
    return lines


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

    for title, lines in _instrument_lines(conn, today_date):
        body = "\n".join(lines)
        parts.append(f"\n**{title}**\n```\n{body}\n```")

    portfolio_lines = _portfolio_section(conn, today_date)
    if portfolio_lines:
        body = "\n".join(portfolio_lines)
        parts.append(f"\n**Portfolio**\n```\n{body}\n```")

    return "".join(parts)


def post_digest(conn: sqlite3.Connection, bot_token: str, channels) -> bool:
    """Post the digest to every channel. Returns True if any delivery succeeded."""
    return alerts.broadcast(channels, bot_token, build_digest(conn))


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
    channels = discord_helpers.resolve_channels(
        conn, bot_token,
        os.environ.get("DISCORD_CHANNEL_ID", "").strip() or None,
    )
    if not bot_token or not channels:
        log.error("Bot token missing or no channels could be resolved.")
        return 1
    ok = post_digest(conn, bot_token, channels)
    if not ok:
        log.error("Failed to post digest.")
        return 1
    log.info("Digest posted.")
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
