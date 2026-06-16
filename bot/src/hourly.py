"""Hourly lightweight snapshot. Posts the same live-snapshot embed used
by the alerts message, but as a fresh message (not an edit) to each
guild that has opted in via `/digest hourly on`.

Opt-in key per guild: `hourly_channel:{guild_id}` set by the slash
command. If no guilds are opted in, this script is a no-op."""

from __future__ import annotations

import argparse
import logging
import os
from datetime import date
from pathlib import Path

import alerts
import discord_helpers
import snapshot_store


log = logging.getLogger("hourly")


def post_hourly(conn, bot_token: str, channels: list[str]) -> bool:
    today = date.today()
    snaps = alerts._build_snapshots(conn, today)
    if not snaps:
        log.info("nothing to post — no snapshots built")
        return False
    # _render_snapshots paginates; broadcast every page so a guild with a
    # lot of tracked instruments doesn't silently lose entries past page 1.
    _first, total = alerts._render_snapshots(snaps, today)
    any_ok = False
    for i in range(total):
        embed, _ = alerts._render_snapshots(snaps, today, page=i)
        embed["title"] = "🕒 Hourly Market Snapshot"
        if alerts.broadcast_embed(channels, bot_token, embed):
            any_ok = True
    return any_ok


def main(argv: list[str] | None = None) -> int:
    p = argparse.ArgumentParser(description="Post the hourly lightweight snapshot.")
    p.add_argument("--db", type=Path, default=None, help="SQLite path.")
    args = p.parse_args(argv)
    logging.basicConfig(level=logging.INFO,
                         format="%(asctime)s [%(name)s] %(message)s")

    db_path = args.db or snapshot_store.default_db_path()
    conn = snapshot_store.connect(db_path)
    bot_token = os.environ.get("DISCORD_BOT_TOKEN", "").strip()
    channels = discord_helpers.resolve_hourly_channels_from_env(conn)
    if not bot_token:
        log.info("no bot token; skipping")
        return 0
    if not channels:
        log.info("no guilds have opted in; skipping")
        return 0
    ok = post_hourly(conn, bot_token, channels)
    log.info("hourly %s (%d channel%s)",
             "posted" if ok else "failed",
             len(channels), "" if len(channels) == 1 else "s")
    return 0 if ok else 1


if __name__ == "__main__":
    raise SystemExit(main())
