"""Register slash commands with Discord. Run once after deploy (and again
whenever the command set changes).

Required env:
  DISCORD_BOT_TOKEN
  DISCORD_APPLICATION_ID    if unset, derived from the bot user's id
  DISCORD_GUILD_ID          optional; registers per-guild (instant) instead
                            of global (~1h propagation)
"""

from __future__ import annotations

import json
import logging
import os
import sys
from urllib.error import HTTPError
from urllib.request import Request, urlopen


log = logging.getLogger("register_commands")


SUB_COMMAND = 1
STRING = 3
BOOLEAN = 5
CHANNEL = 7
NUMBER = 10


COMMANDS = [
    {
        "name": "ping",
        "description": "Health check.",
        "type": 1,
    },
    {
        "name": "help",
        "description": "Show available commands.",
        "type": 1,
    },
    {
        "name": "alerts",
        "description": "Where the live alerts message gets posted in this server.",
        "type": 1,
        "options": [
            {
                "name": "set", "description": "Pick the channel for live alerts.",
                "type": SUB_COMMAND,
                "options": [
                    {"name": "channel", "description": "Channel that receives the live alerts message.",
                     "type": CHANNEL, "required": True,
                     "channel_types": [0, 5]},  # text + announcement
                ],
            },
            {"name": "clear", "description": "Revert to the default (system) channel.", "type": SUB_COMMAND},
            {"name": "show", "description": "Show which channel is currently selected.", "type": SUB_COMMAND},
        ],
    },
    {
        "name": "digest",
        "description": "Market-close digest: post now, pick its channel, or toggle hourly snapshot.",
        "type": 1,
        "options": [
            {
                "name": "now", "description": "Post the digest right now.",
                "type": SUB_COMMAND,
                "options": [
                    {"name": "preview", "description": "Show only to you (don't post publicly)",
                     "type": BOOLEAN, "required": False},
                ],
            },
            {
                "name": "channel", "description": "Pick which channel the digest posts to.",
                "type": SUB_COMMAND,
                "options": [
                    {"name": "channel", "description": "Channel the digest posts to.",
                     "type": CHANNEL, "required": True,
                     "channel_types": [0, 5]},
                ],
            },
            {
                "name": "channel_clear",
                "description": "Revert digest channel to the same one used by alerts.",
                "type": SUB_COMMAND,
            },
            {
                "name": "channel_show",
                "description": "Show which channel the digest posts to.",
                "type": SUB_COMMAND,
            },
            {
                "name": "hourly", "description": "Turn the lightweight hourly snapshot on/off for this server.",
                "type": SUB_COMMAND,
                "options": [
                    {"name": "state", "description": "on or off",
                     "type": STRING, "required": True,
                     "choices": [
                         {"name": "on",  "value": "on"},
                         {"name": "off", "value": "off"},
                         {"name": "show", "value": "show"},
                     ]},
                    {"name": "channel", "description": "Optional: send hourly snapshot to this channel instead of the alerts one.",
                     "type": CHANNEL, "required": False,
                     "channel_types": [0, 5]},
                ],
            },
        ],
    },
    {
        "name": "track",
        "description": "Add an instrument by symbol — bot picks the source.",
        "type": 1,
        "options": [
            {"name": "symbol", "description": "AAPL, bitcoin, 5.HK, ^SPX, etc.", "type": STRING, "required": True},
            {"name": "name", "description": "Display name (defaults to symbol)", "type": STRING, "required": False},
            {"name": "shares", "description": "If you own some, the count", "type": NUMBER, "required": False},
            {"name": "cost", "description": "Avg cost per share if shares is set", "type": NUMBER, "required": False},
        ],
    },
    {
        "name": "holding",
        "description": "Manage portfolio holdings.",
        "type": 1,
        "options": [
            {
                "name": "set", "description": "Add or update a holding.",
                "type": SUB_COMMAND,
                "options": [
                    {"name": "instrument", "description": "Instrument id (e.g. stooq:aapl.us)", "type": STRING, "required": True},
                    {"name": "shares", "description": "Number of shares/units", "type": NUMBER, "required": True},
                    {"name": "cost", "description": "Average cost per share/unit", "type": NUMBER, "required": True},
                    {"name": "notes", "description": "Optional note", "type": STRING, "required": False},
                ],
            },
            {
                "name": "remove", "description": "Remove a holding.",
                "type": SUB_COMMAND,
                "options": [
                    {"name": "instrument", "description": "Instrument id", "type": STRING, "required": True},
                ],
            },
            {
                "name": "list", "description": "Show every holding.",
                "type": SUB_COMMAND,
            },
        ],
    },
    {
        "name": "instrument",
        "description": "Manage tracked instruments.",
        "type": 1,
        "options": [
            {
                "name": "add", "description": "Add or update an instrument.",
                "type": SUB_COMMAND,
                "options": [
                    {"name": "id", "description": "Globally unique id (e.g. stooq:nvda.us)", "type": STRING, "required": True},
                    {"name": "kind", "description": "stock, etf, crypto, index, fx_pair", "type": STRING, "required": True,
                     "choices": [
                         {"name": "stock", "value": "stock"},
                         {"name": "etf", "value": "etf"},
                         {"name": "crypto", "value": "crypto"},
                         {"name": "index", "value": "index"},
                         {"name": "fx_pair", "value": "fx_pair"},
                         {"name": "commodity", "value": "commodity"},
                     ]},
                    {"name": "source", "description": "Quote source", "type": STRING, "required": True,
                     "choices": [
                         {"name": "stooq", "value": "stooq"},
                         {"name": "coingecko", "value": "coingecko"},
                     ]},
                    {"name": "symbol", "description": "Source-specific symbol (e.g. nvda.us, bitcoin)", "type": STRING, "required": True},
                    {"name": "name", "description": "Display name", "type": STRING, "required": True},
                    {"name": "currency", "description": "Native currency (USD, CAD, HKD, …)", "type": STRING, "required": False},
                    {"name": "digest", "description": "Include in daily digest (default true)", "type": BOOLEAN, "required": False},
                ],
            },
            {
                "name": "remove", "description": "Remove an instrument and its price history.",
                "type": SUB_COMMAND,
                "options": [
                    {"name": "id", "description": "Instrument id", "type": STRING, "required": True},
                ],
            },
            {
                "name": "disable", "description": "Pause an instrument.",
                "type": SUB_COMMAND,
                "options": [
                    {"name": "id", "description": "Instrument id", "type": STRING, "required": True},
                ],
            },
            {
                "name": "enable", "description": "Resume a paused instrument.",
                "type": SUB_COMMAND,
                "options": [
                    {"name": "id", "description": "Instrument id", "type": STRING, "required": True},
                ],
            },
            {
                "name": "list", "description": "Show every instrument.",
                "type": SUB_COMMAND,
            },
        ],
    },
]


def _api(method: str, path: str, token: str, body=None):
    url = f"https://discord.com/api/v10{path}"
    data = json.dumps(body).encode() if body is not None else None
    req = Request(url, data=data, method=method, headers={
        "Authorization": f"Bot {token}",
        "Content-Type": "application/json",
        "User-Agent": "market-tracker-bot/1.0",
    })
    try:
        with urlopen(req, timeout=15) as r:
            return r.status, r.read().decode("utf-8")
    except HTTPError as e:
        return e.code, e.read().decode("utf-8", errors="replace")


def main() -> int:
    logging.basicConfig(level=logging.INFO, format="%(asctime)s [%(name)s] %(message)s")
    token = os.environ.get("DISCORD_BOT_TOKEN", "").strip()
    if not token:
        log.error("DISCORD_BOT_TOKEN not set.")
        return 1
    app_id = os.environ.get("DISCORD_APPLICATION_ID", "").strip()
    if not app_id:
        status, text = _api("GET", "/users/@me", token)
        if status >= 300:
            log.error("could not look up application id: %s %s", status, text)
            return 1
        app_id = json.loads(text)["id"]
        log.info("derived application id %s from bot user", app_id)
    guild_id = os.environ.get("DISCORD_GUILD_ID", "").strip()
    path = (f"/applications/{app_id}/guilds/{guild_id}/commands"
            if guild_id else f"/applications/{app_id}/commands")

    status, text = _api("PUT", path, token, COMMANDS)
    if status >= 300:
        log.error("registration failed (%s): %s", status, text)
        return 1
    registered = json.loads(text)
    log.info("registered %d commands (%s scope)",
             len(registered), "guild" if guild_id else "global")
    for c in registered:
        log.info("  /%s", c["name"])
    return 0


if __name__ == "__main__":
    sys.exit(main())
