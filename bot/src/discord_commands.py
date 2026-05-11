"""Discord channel poller that processes !cmd messages from the user and
runs them through manage.py. Stdlib-only.

Setup:
  1. In the Discord Developer Portal, open the bot's app → Bot tab →
     enable the MESSAGE_CONTENT intent. Save.
  2. Make sure DISCORD_BOT_TOKEN and DISCORD_CHANNEL_ID are set (they
     already are for alerts). Optionally set DISCORD_COMMAND_CHANNEL_ID
     to use a different channel for commands.
  3. The container's cron runs this every 5 minutes to fetch new messages
     since the last poll.

Supported commands (prefix `!`):
  !holding set <instrument_id> shares=<n> cost=<n> [notes="..."]
  !holding remove <instrument_id>
  !holding list
  !instrument add <id> <kind> <source> <symbol> "<name>" [currency=USD] [no-digest]
  !instrument remove <id>
  !instrument disable <id>
  !instrument enable <id>
  !instrument list
  !help
  !ping
"""

from __future__ import annotations

import argparse
import json
import logging
import os
import re
import shlex
import sys
from datetime import datetime, timezone
from pathlib import Path
from urllib.error import HTTPError, URLError
from urllib.request import Request, urlopen

import manage
import snapshot_store


log = logging.getLogger("discord_commands")


SETTINGS_SCHEMA = """
CREATE TABLE IF NOT EXISTS settings (
  key TEXT PRIMARY KEY,
  value TEXT
);
"""


def _get_setting(conn, key: str) -> str | None:
    row = conn.execute("SELECT value FROM settings WHERE key=?", (key,)).fetchone()
    return row["value"] if row else None


def _set_setting(conn, key: str, value: str) -> None:
    conn.execute(
        "INSERT INTO settings (key, value) VALUES (?, ?) "
        "ON CONFLICT(key) DO UPDATE SET value=excluded.value",
        (key, value),
    )


def _api(method: str, path: str, token: str, body: dict | None = None) -> dict | list | None:
    url = f"https://discord.com/api/v10{path}"
    data = json.dumps(body).encode() if body is not None else None
    req = Request(url, data=data, method=method, headers={
        "Authorization": f"Bot {token}",
        "Content-Type": "application/json",
        "User-Agent": "market-tracker-bot/1.0",
    })
    try:
        with urlopen(req, timeout=15) as r:
            text = r.read().decode("utf-8", errors="replace")
            return json.loads(text) if text else None
    except HTTPError as e:
        log.warning("discord %s %s -> %s: %s", method, path, e.code, e.read()[:300])
        return None
    except URLError as e:
        log.warning("discord %s %s failed: %s", method, path, e)
        return None


def fetch_new_messages(token: str, channel_id: str, after_id: str | None) -> list[dict]:
    path = f"/channels/{channel_id}/messages?limit=50"
    if after_id:
        path += f"&after={after_id}"
    res = _api("GET", path, token)
    if not isinstance(res, list):
        return []
    # Discord returns newest-first; reverse so we process in order.
    return list(reversed(res))


def post_reply(token: str, channel_id: str, content: str, reply_to: str | None = None) -> None:
    body: dict = {"content": content[:1900]}
    if reply_to:
        body["message_reference"] = {"message_id": reply_to, "fail_if_not_exists": False}
    _api("POST", f"/channels/{channel_id}/messages", token, body)


# ----- argument translation -----

KV_RE = re.compile(r"^([a-zA-Z_][a-zA-Z0-9_-]*)=(.*)$")


def _translate_to_argv(text: str) -> list[str] | None:
    """Translate a chat-style line like `!holding set stooq:aapl.us shares=10 cost=175.50`
    into argv for manage.py. Returns None for malformed input."""
    text = text.strip()
    if not text.startswith("!"):
        return None
    try:
        tokens = shlex.split(text[1:])
    except ValueError:
        return None
    if not tokens:
        return None

    out: list[str] = []
    for tok in tokens:
        m = KV_RE.match(tok)
        if m:
            key, value = m.group(1), m.group(2)
            # Normalize a few aliases so chat syntax stays terse.
            alias = {"shares": "--shares", "cost": "--cost",
                     "notes": "--notes", "currency": "--currency"}
            flag = alias.get(key, f"--{key}")
            out.append(flag)
            out.append(value)
        elif tok == "no-digest":
            out.append("--no-digest")
        else:
            out.append(tok)
    return out


HELP_TEXT = """```
Market Tracker commands (prefix !):

  !holding set <id> shares=<n> cost=<n> [notes="..."]
  !holding remove <id>
  !holding list

  !instrument add <id> <kind> <source> <symbol> "<name>" [currency=USD] [no-digest]
  !instrument remove <id>
  !instrument disable <id>
  !instrument enable <id>
  !instrument list

  !ping
  !help

Examples:
  !instrument add stooq:nvda.us stock stooq nvda.us "NVIDIA" currency=USD
  !holding set stooq:nvda.us shares=5 cost=920.10
  !holding list
```"""


def handle_message(conn, content: str) -> str | None:
    """Returns the response string, or None if the message isn't a command."""
    if not content or not content.startswith("!"):
        return None
    if content.strip() == "!help":
        return HELP_TEXT
    if content.strip() == "!ping":
        return "pong 🟢"
    argv = _translate_to_argv(content)
    if not argv:
        return "couldn't parse that command. Try `!help`."
    code, msg = manage.run(argv)
    if code == 0:
        return f"```\n{msg}\n```"
    return f"⚠️ {msg}"


# ----- entry point -----

def main(argv: list[str] | None = None) -> int:
    p = argparse.ArgumentParser(description="Poll Discord for !commands.")
    p.add_argument("--db", type=Path, default=None)
    p.add_argument("--limit", type=int, default=50, help="Max messages to handle.")
    args = p.parse_args(argv)

    logging.basicConfig(level=logging.INFO, format="%(asctime)s [%(name)s] %(message)s")

    token = os.environ.get("DISCORD_BOT_TOKEN", "").strip()
    channel = (os.environ.get("DISCORD_COMMAND_CHANNEL_ID")
               or os.environ.get("DISCORD_CHANNEL_ID") or "").strip()
    if not token or not channel:
        log.warning("Discord token/channel not set; skipping poll.")
        return 0

    db_path = args.db or snapshot_store.default_db_path()
    conn = snapshot_store.connect(db_path)
    conn.executescript(SETTINGS_SCHEMA)

    last_id = _get_setting(conn, f"discord_last_msg:{channel}")
    msgs = fetch_new_messages(token, channel, last_id)
    if not msgs:
        return 0

    processed = 0
    last_seen = last_id
    for m in msgs[: args.limit]:
        mid = m.get("id")
        author = m.get("author") or {}
        # Skip the bot's own messages and other bots.
        if author.get("bot"):
            last_seen = mid or last_seen
            continue
        content = (m.get("content") or "").strip()
        if not content.startswith("!"):
            last_seen = mid or last_seen
            continue
        reply = handle_message(conn, content)
        if reply is not None:
            log.info("cmd from %s: %s", author.get("username"), content)
            post_reply(token, channel, reply, reply_to=mid)
            processed += 1
        last_seen = mid or last_seen

    if last_seen and last_seen != last_id:
        with conn:
            _set_setting(conn, f"discord_last_msg:{channel}", last_seen)
    log.info("processed %d commands; last_id=%s", processed, last_seen)
    return 0


if __name__ == "__main__":
    sys.exit(main())
