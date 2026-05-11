"""Shared Discord helpers: resolve the channel the bot should post in.

If DISCORD_CHANNEL_ID is set, use it. Otherwise look up the bot's first
guild, prefer the configured system channel, fall back to the lowest-
positioned text channel the bot is in. Cache the result in the settings
table so we don't re-resolve every tick.
"""

from __future__ import annotations

import json
import logging
import os
import sqlite3
from urllib.error import HTTPError, URLError
from urllib.request import Request, urlopen

import snapshot_store


log = logging.getLogger("discord_helpers")

GUILD_TEXT = 0
GUILD_ANNOUNCEMENT = 5


def _api_get(path: str, token: str):
    url = f"https://discord.com/api/v10{path}"
    req = Request(url, method="GET", headers={
        "Authorization": f"Bot {token}",
        "User-Agent": "market-tracker-bot/1.0",
    })
    try:
        with urlopen(req, timeout=15) as r:
            return json.loads(r.read().decode("utf-8"))
    except (HTTPError, URLError, TimeoutError) as exc:
        log.warning("discord GET %s failed: %s", path, exc)
        return None


def _pick_channel(token: str) -> str | None:
    """Pick a sensible default channel from the bot's first guild."""
    guilds = _api_get("/users/@me/guilds", token)
    if not isinstance(guilds, list) or not guilds:
        log.warning("bot is in no guilds; cannot pick default channel")
        return None
    guild = guilds[0]
    gid = guild.get("id")
    if not gid:
        return None
    g_info = _api_get(f"/guilds/{gid}", token)
    if isinstance(g_info, dict) and g_info.get("system_channel_id"):
        return g_info["system_channel_id"]
    channels = _api_get(f"/guilds/{gid}/channels", token)
    if not isinstance(channels, list):
        return None
    text = [c for c in channels
            if c.get("type") in (GUILD_TEXT, GUILD_ANNOUNCEMENT)]
    text.sort(key=lambda c: c.get("position", 0))
    return text[0]["id"] if text else None


def resolve_channel(conn: sqlite3.Connection, token: str,
                    configured: str | None = None) -> str | None:
    """Return the channel id alerts/digest should post to.
    Order: explicit env value -> cached value -> first guild discovery."""
    if configured:
        return configured
    cached = snapshot_store.get_setting(conn, "default_channel_id")
    if cached:
        return cached
    if not token:
        return None
    picked = _pick_channel(token)
    if picked:
        with conn:
            snapshot_store.set_setting(conn, "default_channel_id", picked)
        log.info("cached default channel %s", picked)
    return picked


def resolve_channel_from_env(conn: sqlite3.Connection) -> str | None:
    """Convenience wrapper for callers that just want a channel id from
    environment + DB cache, no extra args."""
    token = os.environ.get("DISCORD_BOT_TOKEN", "").strip()
    configured = os.environ.get("DISCORD_CHANNEL_ID", "").strip() or None
    return resolve_channel(conn, token, configured)
