"""Shared Discord helpers.

Resolve the channel(s) the bot should post in. The bot may be in multiple
guilds; we cache one channel per guild and post to every cached entry. If
DISCORD_CHANNEL_ID is set it overrides every guild and we post only there.

For each new guild we discover, we pick the system channel if set,
otherwise the lowest-positioned text or announcement channel.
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

SETTING_KEY = "default_channels"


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


def _pick_for_guild(token: str, guild_id: str) -> str | None:
    g_info = _api_get(f"/guilds/{guild_id}", token)
    if isinstance(g_info, dict) and g_info.get("system_channel_id"):
        return g_info["system_channel_id"]
    channels = _api_get(f"/guilds/{guild_id}/channels", token)
    if not isinstance(channels, list):
        return None
    text = [c for c in channels
            if c.get("type") in (GUILD_TEXT, GUILD_ANNOUNCEMENT)]
    text.sort(key=lambda c: c.get("position", 0))
    return text[0]["id"] if text else None


def _read_cache(conn: sqlite3.Connection) -> dict[str, str]:
    raw = snapshot_store.get_setting(conn, SETTING_KEY)
    if not raw:
        return {}
    try:
        d = json.loads(raw)
        if isinstance(d, dict):
            return {str(k): str(v) for k, v in d.items() if v}
    except Exception:
        pass
    return {}


def _write_cache(conn: sqlite3.Connection, cache: dict[str, str]) -> None:
    with conn:
        snapshot_store.set_setting(conn, SETTING_KEY, json.dumps(cache))


def resolve_channels(conn: sqlite3.Connection, token: str,
                     configured: str | None = None) -> list[str]:
    """Return every channel id alerts/digest should post to.

    If `configured` is set, it overrides everything (single-channel mode).
    Otherwise: list the bot's guilds, pick a default channel per guild,
    cache, and return all of them. Guilds the bot has left are dropped."""
    if configured:
        return [configured]
    if not token:
        return []

    cached = _read_cache(conn)
    guilds = _api_get("/users/@me/guilds", token)
    if not isinstance(guilds, list):
        # Discord unreachable; trust the cache.
        return list(cached.values())

    resolved: dict[str, str] = {}
    for g in guilds:
        gid = g.get("id")
        if not gid:
            continue
        # Per-guild override takes precedence — set via `/alerts channel`.
        override = snapshot_store.get_setting(conn, f"alert_channel:{gid}")
        if override:
            resolved[gid] = override
            continue
        existing = cached.get(gid)
        if existing:
            resolved[gid] = existing
            continue
        picked = _pick_for_guild(token, gid)
        if picked:
            resolved[gid] = picked
            log.info("guild %s -> default channel %s", gid, picked)

    if resolved != cached:
        _write_cache(conn, resolved)
    return list(resolved.values())


def resolve_channels_from_env(conn: sqlite3.Connection) -> list[str]:
    token = os.environ.get("DISCORD_BOT_TOKEN", "").strip()
    configured = os.environ.get("DISCORD_CHANNEL_ID", "").strip() or None
    return resolve_channels(conn, token, configured)
