"""HTTP server for Discord slash-command interactions.

Discord posts every slash-command invocation to /interactions with a
detached ed25519 signature header. We verify, parse, dispatch to
manage.run(), and reply.

Listens on 127.0.0.1:5000; the container's nginx proxies /interactions
into it.

Required env:
  DISCORD_PUBLIC_KEY      hex public key from the bot's Dev Portal page
  DISCORD_BOT_TOKEN       only needed if we want to make follow-ups
"""

from __future__ import annotations

import json
import logging
import os
import secrets
import sys
import threading
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
from pathlib import Path
from urllib.request import Request, urlopen

from datetime import date

import alerts
import digest as digest_mod
import discord_helpers
import hourly as hourly_mod
import instrument_detect
import instruments_pipeline
import manage
import snapshot_store


log = logging.getLogger("interactions")


# Interaction types (https://discord.com/developers/docs/interactions/receiving-and-responding)
PING = 1
APPLICATION_COMMAND = 2
MESSAGE_COMPONENT = 3
MODAL_SUBMIT = 5

# Response types
PONG = 1
CHANNEL_MESSAGE_WITH_SOURCE = 4
DEFERRED_CHANNEL_MESSAGE_WITH_SOURCE = 5
DEFERRED_UPDATE_MESSAGE = 6
UPDATE_MESSAGE = 7
MODAL = 9

# Component types
ACTION_ROW = 1
BUTTON = 2
STRING_SELECT = 3

# Message flags
EPHEMERAL = 64

# Option types
SUB_COMMAND = 1
STRING = 3
INTEGER = 4
BOOLEAN = 5
NUMBER = 10


PUBLIC_KEY_HEX = os.environ.get("DISCORD_PUBLIC_KEY", "").strip()


# nacl is the only non-stdlib dep; without it we cannot verify signatures
# and Discord requires verification on every request.
try:
    from nacl.signing import VerifyKey  # type: ignore
    from nacl.exceptions import BadSignatureError  # type: ignore
    _verify_key = VerifyKey(bytes.fromhex(PUBLIC_KEY_HEX)) if PUBLIC_KEY_HEX else None
except Exception as exc:
    log.error("nacl/public key unavailable: %s", exc)
    _verify_key = None
    BadSignatureError = Exception  # type: ignore


def _verify(signature_hex: str, timestamp: str, body: bytes) -> bool:
    if _verify_key is None:
        return False
    try:
        _verify_key.verify(timestamp.encode() + body, bytes.fromhex(signature_hex))
        return True
    except BadSignatureError:
        return False
    except Exception:
        return False


def _flatten_options(options: list[dict]) -> tuple[str | None, dict]:
    """Return (subcommand_name, {option_name: value}). Discord nests options
    under a subcommand entry, so flatten that one level."""
    sub = None
    flat: dict = {}
    for opt in options or []:
        if opt.get("type") == SUB_COMMAND:
            sub = opt["name"]
            for child in opt.get("options") or []:
                flat[child["name"]] = child.get("value")
        else:
            flat[opt["name"]] = opt.get("value")
    return sub, flat


def _argv_for(command: str, sub: str | None, opts: dict) -> list[str] | None:
    """Translate a slash command + options into manage.run() argv."""
    if command == "holding":
        if sub == "set":
            inst = opts.get("instrument")
            if not inst:
                return None
            argv = ["holding", "set", inst,
                    "--shares", str(opts.get("shares")),
                    "--cost", str(opts.get("cost"))]
            if opts.get("notes"):
                argv += ["--notes", str(opts["notes"])]
            return argv
        if sub == "remove":
            return ["holding", "remove", opts.get("instrument") or ""]
        if sub == "list":
            return ["holding", "list"]
    if command == "instrument":
        if sub == "add":
            argv = ["instrument", "add",
                    opts.get("id") or "",
                    opts.get("kind") or "",
                    opts.get("source") or "",
                    opts.get("symbol") or "",
                    opts.get("name") or ""]
            if opts.get("currency"):
                argv += ["--currency", str(opts["currency"])]
            if opts.get("digest") is False:
                argv.append("--no-digest")
            return argv
        if sub in ("remove", "disable", "enable"):
            return ["instrument", sub, opts.get("id") or ""]
        if sub == "list":
            return ["instrument", "list"]
    return None


def _force_refresh_live_alert(iid: str) -> None:
    """After a new instrument is registered, fetch its first price tick
    and PATCH the live alerts message in every channel so the user sees
    it right away instead of waiting for the next */15 cron run."""
    try:
        conn = snapshot_store.connect(snapshot_store.default_db_path())
        # Tick every enabled instrument — keeps the snapshot internally
        # consistent (peak/trough/prev_close) and is only marginally
        # slower than ticking just the new one.
        try:
            instruments_pipeline.tick(conn)
        except Exception:
            log.exception("post-track tick failed (continuing with refresh)")
        bot_token = os.environ.get("DISCORD_BOT_TOKEN", "").strip()
        channels = discord_helpers.resolve_channels_from_env(conn)
        if not bot_token or not channels:
            return
        today = date.today()
        snaps = alerts._build_snapshots(conn, today)
        if snaps:
            alerts.broadcast_live(conn, channels, bot_token, None,
                                  today.isoformat(),
                                  snaps=snaps, today_date=today)
    except Exception:
        log.exception("force-refresh after track failed for %s", iid)


def _finalize_track(cand: dict, name_override: str | None,
                    shares: float | None, cost: float | None) -> str:
    """Run manage.py to register the chosen instrument + optional holding.
    Returns the human-readable response content."""
    iid = cand["id"]
    display = (name_override or cand["display_name"]).strip()
    argv = ["instrument", "add", iid, cand["kind"], cand["source"],
            cand["symbol"], display]
    if cand.get("currency"):
        argv += ["--currency", cand["currency"]]
    code, msg = manage.run(argv)
    if code != 0:
        return f"⚠️ {msg}"
    lines = [
        f"✅ Tracking **{display}** (`{iid}`)",
        f"source: `{cand['source']}` · symbol: `{cand['symbol']}` · "
        f"currency: `{cand.get('currency') or '?'}` · kind: `{cand['kind']}`",
    ]
    if shares is not None and cost is not None:
        h_code, h_msg = manage.run(
            ["holding", "set", iid, "--shares", str(shares), "--cost", str(cost)]
        )
        lines.append(
            f"Holding set: {shares} @ {cost} {cand.get('currency') or ''}"
            if h_code == 0 else f"⚠️ holding not set: {h_msg}"
        )
    elif shares is not None or cost is not None:
        lines.append("(provide both `shares` and `cost` to record a holding)")
    _force_refresh_live_alert(iid)
    return "\n".join(lines)


def _render_picker(query: str, candidates: list[dict], token: str) -> dict:
    options = []
    for i, c in enumerate(candidates[:24]):  # 25 minus the cancel slot
        sym = f"{c['source']}:{c['symbol']}"
        label = (c.get("display_name") or sym)[:90]
        desc_bits = [c.get("exchange") or c.get("kind") or "",
                     c.get("currency") or ""]
        desc = " · ".join(b for b in desc_bits if b)[:90]
        options.append({"label": label, "value": str(i),
                        "description": desc[:90] or None,
                        })
    # Discord disallows description=None; remove the key when blank.
    for o in options:
        if o.get("description") is None:
            del o["description"]
    options.append({
        "label": "Cancel",
        "value": "cancel",
        "description": "Don't track anything",
        "emoji": {"name": "✖️"},
    })
    return {
        "content": f"Multiple matches for `{query}`. Pick which one to track:",
        "flags": EPHEMERAL,
        "components": [{
            "type": ACTION_ROW,
            "components": [{
                "type": STRING_SELECT,
                "custom_id": f"track_pick:{token}",
                "placeholder": "Choose an instrument…",
                "options": options,
            }],
        }],
    }


def _handle_track(opts: dict, user_id: str) -> dict:
    query = (opts.get("symbol") or "").strip()
    if not query:
        return {"content": "⚠️ symbol is required.", "flags": EPHEMERAL}
    candidates = instrument_detect.detect_candidates(query, max_results=20)
    if not candidates:
        return {"content": (
            f"⚠️ couldn't find `{query}` on any source. Try a more specific "
            f"symbol (e.g. include the exchange like `3750.HK`) or "
            f"`/instrument add` with explicit source."
        ), "flags": EPHEMERAL}

    name_override = (opts.get("name") or "").strip() or None
    shares = opts.get("shares")
    cost = opts.get("cost")

    if len(candidates) == 1:
        msg = _finalize_track(candidates[0], name_override, shares, cost)
        return {"content": msg}

    # Multiple matches → show picker. Persist the candidates + extras so the
    # component callback can finalize without re-detecting.
    token = secrets.token_hex(8)
    conn = snapshot_store.connect(snapshot_store.default_db_path())
    snapshot_store.pending_choices_put(conn, token, user_id, {
        "candidates": candidates,
        "name_override": name_override,
        "shares": shares,
        "cost": cost,
    })
    return _render_picker(query, candidates, token)


def _handle_component(payload: dict) -> dict:
    data = payload.get("data") or {}
    custom_id = data.get("custom_id") or ""
    user = (payload.get("member") or {}).get("user") or payload.get("user") or {}
    user_id = user.get("id") or ""

    if custom_id.startswith("digest_page:"):
        _, token, idx_str = custom_id.split(":", 2)
        try:
            idx = int(idx_str)
        except ValueError:
            return {"type": UPDATE_MESSAGE,
                    "data": {"content": "⚠️ invalid page.", "components": []}}
        conn = snapshot_store.connect(snapshot_store.default_db_path())
        pending = snapshot_store.pending_choices_get(conn, token)
        if not pending:
            return {"type": UPDATE_MESSAGE,
                    "data": {"content": "⚠️ This digest expired. Run `/digest preview:true` again.",
                             "embeds": [], "components": []}}
        if pending["user_id"] and pending["user_id"] != user_id:
            return {"type": UPDATE_MESSAGE,
                    "data": {"content": "⚠️ Only the user who ran the command can page.",
                             "embeds": [], "components": []}}
        pages = pending["payload"].get("digest_pages") or []
        if idx < 0 or idx >= len(pages):
            return {"type": UPDATE_MESSAGE,
                    "data": {"content": "⚠️ Out of range.",
                             "embeds": [], "components": []}}
        return {"type": UPDATE_MESSAGE,
                "data": {"embeds": [pages[idx]],
                         "components": _digest_page_components(token, idx, len(pages))}}

    if custom_id.startswith("digest_noop:"):
        return {"type": DEFERRED_UPDATE_MESSAGE}

    channel_id = payload.get("channel_id") or ""

    def _alerts_response(today, run_detection: bool = False) -> dict:
        conn = snapshot_store.connect(snapshot_store.default_db_path())
        if run_detection:
            snap = snapshot_store.load_today_snapshot(conn, today)
            rates = (snap or {}).get("rates") or {}
            wise = (snap or {}).get("wise") or {}
            bot_token = os.environ.get("DISCORD_BOT_TOKEN", "").strip()
            channels = discord_helpers.resolve_channels_from_env(conn)
            try:
                alerts.check_and_alert(
                    conn, today,
                    rates.get("HKD/CAD"),
                    wise.get("effective_rate"),
                    bot_token, channels,
                )
            except Exception as exc:
                log.exception("refresh detection failed")
        result = alerts.render_current(conn, today, channel_id)
        if result is None:
            return {"type": UPDATE_MESSAGE,
                    "data": {"content": "_No alerts fired today yet._",
                             "embeds": [],
                             "components": alerts.build_alert_components(
                                 today.isoformat())}}
        embed, total, has_filter, _snaps = result
        try:
            page = int(snapshot_store.get_setting(
                conn, alerts._page_key(channel_id, today.isoformat())) or "0")
        except ValueError:
            page = 0
        components = alerts.build_alert_components(
            today.isoformat(), page=page, total_pages=total,
            has_filter=has_filter)
        return {"type": UPDATE_MESSAGE,
                "data": {"content": "", "embeds": [embed],
                         "components": components}}

    if custom_id.startswith("alerts_refresh:"):
        return _alerts_response(date.today(), run_detection=True)

    if custom_id.startswith("alerts_page:"):
        _, ymd, idx_str = custom_id.split(":", 2)
        try:
            idx = int(idx_str)
        except ValueError:
            idx = 0
        conn = snapshot_store.connect(snapshot_store.default_db_path())
        with conn:
            snapshot_store.set_setting(conn, alerts._page_key(channel_id, ymd), str(idx))
        return _alerts_response(date.today())

    if custom_id.startswith("alerts_clear_filter:"):
        _, ymd = custom_id.split(":", 1)
        conn = snapshot_store.connect(snapshot_store.default_db_path())
        with conn:
            conn.execute("DELETE FROM settings WHERE key=?",
                         (alerts._filter_key(channel_id, ymd),))
            conn.execute("DELETE FROM settings WHERE key=?",
                         (alerts._page_key(channel_id, ymd),))
        return _alerts_response(date.today())

    if custom_id.startswith("alerts_track:"):
        _, ymd = custom_id.split(":", 1)
        return {
            "_modal": True,
            "data": {
                "custom_id": f"alerts_track_submit:{ymd}",
                "title": "Track New Instrument",
                "components": [{
                    "type": 1,
                    "components": [{
                        "type": 4, "custom_id": "symbol", "style": 1,
                        "label": "Symbol or name",
                        "placeholder": "e.g. AAPL · bitcoin · 0700.HK · CATL",
                        "required": True, "max_length": 64,
                    }],
                }],
            },
        }

    if custom_id.startswith("alerts_filter:"):
        _, ymd = custom_id.split(":", 1)
        # Return a MODAL (interaction response type 9) — handled in do_POST
        # via the upper layer, since modal responses use a different shape.
        return {
            "_modal": True,
            "data": {
                "custom_id": f"alerts_filter_submit:{ymd}",
                "title": "Filter Live Alerts",
                "components": [{
                    "type": 1,
                    "components": [{
                        "type": 4,  # TEXT_INPUT
                        "custom_id": "query",
                        "style": 1,  # SHORT
                        "label": "Name or category contains",
                        "placeholder": "e.g. bitcoin · hkd · stocks",
                        "required": False,
                        "max_length": 64,
                    }],
                }],
            },
        }

    if custom_id.startswith("alerts_page_noop:"):
        return {"type": DEFERRED_UPDATE_MESSAGE}

    if custom_id.startswith("track_pick:"):
        token = custom_id.split(":", 1)[1]
        conn = snapshot_store.connect(snapshot_store.default_db_path())
        pending = snapshot_store.pending_choices_get(conn, token)
        if not pending:
            return {"type": UPDATE_MESSAGE,
                    "data": {"content": "⚠️ That picker expired. Run `/track` again.",
                             "components": []}}
        if pending["user_id"] and pending["user_id"] != user_id:
            return {"type": UPDATE_MESSAGE,
                    "data": {"content": "⚠️ Only the user who ran the command can pick.",
                             "components": []}}
        values = data.get("values") or []
        if not values:
            return {"type": UPDATE_MESSAGE,
                    "data": {"content": "⚠️ No selection.", "components": []}}
        if values[0] == "cancel":
            snapshot_store.pending_choices_delete(conn, token)
            return {"type": UPDATE_MESSAGE,
                    "data": {"content": "Cancelled — nothing added.",
                             "components": []}}
        try:
            idx = int(values[0])
            cand = pending["payload"]["candidates"][idx]
        except (ValueError, IndexError, KeyError):
            return {"type": UPDATE_MESSAGE,
                    "data": {"content": "⚠️ Invalid choice.", "components": []}}
        msg = _finalize_track(
            cand,
            pending["payload"].get("name_override"),
            pending["payload"].get("shares"),
            pending["payload"].get("cost"),
        )
        snapshot_store.pending_choices_delete(conn, token)
        return {"type": UPDATE_MESSAGE, "data": {"content": msg, "components": []}}

    return {"type": UPDATE_MESSAGE,
            "data": {"content": f"⚠️ Unknown component: {custom_id}",
                     "components": []}}


def _digest_page_components(token: str, idx: int, total: int) -> list[dict]:
    return [{
        "type": 1,  # ACTION_ROW
        "components": [
            {"type": 2, "style": 2, "label": "◀ Prev",
             "custom_id": f"digest_page:{token}:{idx - 1}",
             "disabled": idx <= 0},
            {"type": 2, "style": 2, "label": f"Page {idx + 1} / {total}",
             "custom_id": f"digest_noop:{token}", "disabled": True},
            {"type": 2, "style": 2, "label": "Next ▶",
             "custom_id": f"digest_page:{token}:{idx + 1}",
             "disabled": idx >= total - 1},
        ],
    }]


def _handle_alerts(sub: str | None, opts: dict, guild_id: str) -> dict:
    if not guild_id:
        return {"content": "⚠️ `/alerts` must be run inside a server.",
                "flags": EPHEMERAL}
    conn = snapshot_store.connect(snapshot_store.default_db_path())
    key = f"alert_channel:{guild_id}"
    if sub == "set":
        channel_id = opts.get("channel")
        if not channel_id:
            return {"content": "⚠️ no channel given.", "flags": EPHEMERAL}
        with conn:
            snapshot_store.set_setting(conn, key, str(channel_id))
            # Cached default-channel map needs to forget this guild so the
            # next tick picks up the override.
            cache_key = "default_channels"
            try:
                cur = json.loads(snapshot_store.get_setting(conn, cache_key) or "{}")
                cur.pop(guild_id, None)
                snapshot_store.set_setting(conn, cache_key, json.dumps(cur))
            except Exception:
                pass
        return {"content": f"✅ Alerts will post to <#{channel_id}>.",
                "flags": EPHEMERAL}
    if sub == "clear":
        with conn:
            conn.execute("DELETE FROM settings WHERE key=?", (key,))
        return {"content": "✅ Override cleared — back to the system channel.",
                "flags": EPHEMERAL}
    if sub == "show":
        override = snapshot_store.get_setting(conn, key)
        if override:
            return {"content": f"Alerts currently post to <#{override}> (override).",
                    "flags": EPHEMERAL}
        return {"content": "No override set; using this server's system channel.",
                "flags": EPHEMERAL}
    return {"content": "⚠️ unknown subcommand.", "flags": EPHEMERAL}


def _handle_digest_now(opts: dict, user_id: str) -> dict:
    conn = snapshot_store.connect(snapshot_store.default_db_path())
    embeds = digest_mod.build_digest_pages(conn)

    if opts.get("preview"):
        if len(embeds) == 1:
            return {"embeds": embeds, "flags": EPHEMERAL}
        token = secrets.token_hex(8)
        snapshot_store.pending_choices_put(conn, token, user_id, {
            "digest_pages": embeds,
        })
        return {
            "embeds": [embeds[0]],
            "components": _digest_page_components(token, 0, len(embeds)),
            "flags": EPHEMERAL,
        }

    bot_token = os.environ.get("DISCORD_BOT_TOKEN", "").strip()
    channels = discord_helpers.resolve_digest_channels_from_env(conn)
    if not bot_token or not channels:
        return {"content": "⚠️ no Discord channel resolved — bot may not be in a guild.",
                "flags": EPHEMERAL}
    ok = False
    for embed in embeds:
        if alerts.broadcast_embed(channels, bot_token, embed):
            ok = True
    return {"content": (f"✅ Digest posted ({len(embeds)} page{'s' if len(embeds) > 1 else ''})."
                        if ok else "⚠️ posting failed; check logs."),
            "flags": EPHEMERAL}


def _handle_digest_channel(sub: str, opts: dict, guild_id: str) -> dict:
    """Manage the per-guild digest channel override.

    `digest_channel:{guild_id}` falls back to the alert channel when
    unset, so callers can keep both in the same channel by simply not
    setting an override."""
    if not guild_id:
        return {"content": "⚠️ run this inside a server.", "flags": EPHEMERAL}
    conn = snapshot_store.connect(snapshot_store.default_db_path())
    key = f"digest_channel:{guild_id}"
    if sub == "channel":
        channel_id = opts.get("channel")
        if not channel_id:
            return {"content": "⚠️ no channel given.", "flags": EPHEMERAL}
        with conn:
            snapshot_store.set_setting(conn, key, str(channel_id))
        return {"content": f"✅ Digest will post to <#{channel_id}>.",
                "flags": EPHEMERAL}
    if sub == "channel_clear":
        with conn:
            conn.execute("DELETE FROM settings WHERE key=?", (key,))
        return {"content": "✅ Override cleared — digest will share the alerts channel.",
                "flags": EPHEMERAL}
    if sub == "channel_show":
        override = snapshot_store.get_setting(conn, key)
        if override:
            return {"content": f"Digest currently posts to <#{override}>.",
                    "flags": EPHEMERAL}
        return {"content": "No override set — digest goes to the alerts channel.",
                "flags": EPHEMERAL}
    return {"content": "⚠️ unknown subcommand.", "flags": EPHEMERAL}


def _handle_digest_hourly(opts: dict, guild_id: str) -> dict:
    """Toggle the hourly lightweight snapshot for this guild.

    Opting in sets `hourly_channel:{guild_id}` so the cron resolver picks
    it up; opting out deletes the key."""
    if not guild_id:
        return {"content": "⚠️ run this inside a server.", "flags": EPHEMERAL}
    conn = snapshot_store.connect(snapshot_store.default_db_path())
    key = f"hourly_channel:{guild_id}"
    state = (opts.get("state") or "").lower()
    if state == "on":
        channel = opts.get("channel")
        if not channel:
            # Default to the live-alerts channel so the user doesn't have
            # to specify one when they don't care.
            channel = snapshot_store.get_setting(conn, f"alert_channel:{guild_id}")
        if not channel:
            return {"content": (
                "⚠️ no channel to post to. Either pass `channel:` or run "
                "`/alerts set` first so I know where to send."),
                "flags": EPHEMERAL}
        with conn:
            snapshot_store.set_setting(conn, key, str(channel))
        return {"content": f"✅ Hourly snapshot ON · posting to <#{channel}>.",
                "flags": EPHEMERAL}
    if state == "off":
        with conn:
            conn.execute("DELETE FROM settings WHERE key=?", (key,))
        return {"content": "✅ Hourly snapshot OFF for this server.",
                "flags": EPHEMERAL}
    if state == "show":
        cur = snapshot_store.get_setting(conn, key)
        if cur:
            return {"content": f"Hourly snapshot is ON · posting to <#{cur}>.",
                    "flags": EPHEMERAL}
        return {"content": "Hourly snapshot is OFF for this server.",
                "flags": EPHEMERAL}
    return {"content": "⚠️ state must be on, off, or show.", "flags": EPHEMERAL}


def _handle_modal_submit(payload: dict) -> dict:
    data = payload.get("data") or {}
    custom_id = data.get("custom_id") or ""
    channel_id = payload.get("channel_id") or ""
    user = (payload.get("member") or {}).get("user") or payload.get("user") or {}
    user_id = user.get("id") or ""
    today = date.today()

    # Pull text input values out of nested components.
    inputs: dict[str, str] = {}
    for row in data.get("components") or []:
        for comp in row.get("components") or []:
            cid = comp.get("custom_id")
            if cid:
                inputs[cid] = (comp.get("value") or "").strip()
    value = inputs.get("query", "")

    if custom_id.startswith("alerts_track_submit:"):
        symbol = inputs.get("symbol", "")
        track_data = _handle_track({"symbol": symbol}, user_id)
        # Always reply ephemerally so the alerts message stays untouched.
        track_data["flags"] = (track_data.get("flags") or 0) | EPHEMERAL
        return {"type": CHANNEL_MESSAGE_WITH_SOURCE, "data": track_data}

    if custom_id.startswith("alerts_filter_submit:"):
        _, ymd = custom_id.split(":", 1)
        conn = snapshot_store.connect(snapshot_store.default_db_path())
        with conn:
            if value:
                snapshot_store.set_setting(
                    conn, alerts._filter_key(channel_id, ymd), value)
            else:
                conn.execute("DELETE FROM settings WHERE key=?",
                             (alerts._filter_key(channel_id, ymd),))
            # Reset page when filter changes.
            conn.execute("DELETE FROM settings WHERE key=?",
                         (alerts._page_key(channel_id, ymd),))

        result = alerts.render_current(conn, today, channel_id)
        if result is None:
            return {"type": UPDATE_MESSAGE,
                    "data": {"content": "_No alerts fired today yet._",
                             "embeds": [],
                             "components": alerts.build_alert_components(
                                 today.isoformat(),
                                 has_filter=bool(value))}}
        embed, total, has_filter, _snaps = result
        return {"type": UPDATE_MESSAGE,
                "data": {"content": "", "embeds": [embed],
                         "components": alerts.build_alert_components(
                             today.isoformat(), page=0,
                             total_pages=total, has_filter=has_filter)}}

    return {"type": UPDATE_MESSAGE,
            "data": {"content": f"⚠️ Unknown modal: {custom_id}",
                     "components": []}}


def _handle_command(payload: dict) -> dict:
    data = payload.get("data") or {}
    name = data.get("name")
    sub, opts = _flatten_options(data.get("options") or [])
    user = (payload.get("member") or {}).get("user") or payload.get("user") or {}
    user_id = user.get("id") or ""
    if name == "ping":
        return {"content": "pong 🟢", "flags": EPHEMERAL}
    if name == "help":
        return {"content": HELP_TEXT, "flags": EPHEMERAL}
    if name == "digest":
        guild_id = payload.get("guild_id") or ""
        if sub in ("channel", "channel_clear", "channel_show"):
            return _handle_digest_channel(sub, opts, guild_id)
        if sub == "hourly":
            return _handle_digest_hourly(opts, guild_id)
        # Default & explicit `now`.
        return _handle_digest_now(opts, user_id)
    if name == "alerts":
        return _handle_alerts(sub, opts, payload.get("guild_id") or "")
    if name == "track":
        return _handle_track(opts, user_id)
    argv = _argv_for(name, sub, opts)
    if not argv:
        return {"content": f"⚠️ couldn't parse `/{name} {sub or ''}`.",
                "flags": EPHEMERAL}
    code, msg = manage.run(argv)
    prefix = "✅" if code == 0 else "⚠️"
    # /holding and /instrument responses stay private — they only matter
    # to the user who invoked them.
    return {"content": f"{prefix} ```\n{msg}\n```", "flags": EPHEMERAL}


HELP_TEXT = (
    "**Slash commands**\n"
    "`/digest now [preview:]` — run the market-close digest now\n"
    "`/digest channel channel:<#…>` — pick where the digest posts\n"
    "`/digest channel_clear` · `/digest channel_show`\n"
    "`/digest hourly state:on|off|show [channel:<#…>]` — toggle the hourly snapshot\n"
    "`/track symbol:<AAPL|bitcoin|5.HK|…> [name:] [shares:] [cost:]` — easiest way to add something\n"
    "`/holding set instrument:<id> shares:<n> cost:<n>` — add or update a position\n"
    "`/holding remove instrument:<id>` — drop a position\n"
    "`/holding list` — show every position\n"
    "`/instrument add id:<id> kind:<…> source:<…> symbol:<…> name:<…> [currency:<…>]`\n"
    "`/instrument remove id:<id>` — remove and wipe history\n"
    "`/instrument disable id:<id>` — pause without deleting\n"
    "`/instrument enable id:<id>` — resume a paused instrument\n"
    "`/instrument list` — show every instrument\n"
    "`/ping` · `/help`"
)


def _patch_followup(application_id: str, token: str, data: dict) -> None:
    """Update the deferred response message after the slow work completes.
    Uses the interaction token, which itself authorizes the call — no bot
    token header is needed."""
    if not application_id or not token:
        log.warning("missing app_id/token for follow-up")
        return
    url = (f"https://discord.com/api/v10/webhooks/"
           f"{application_id}/{token}/messages/@original")
    req = Request(url, data=json.dumps(data).encode(), method="PATCH",
                  headers={"Content-Type": "application/json",
                           "User-Agent": "market-tracker-bot/1.0"})
    try:
        urlopen(req, timeout=15)
    except Exception as exc:
        log.warning("follow-up failed: %s", exc)


# Commands whose handler exceeds Discord's 3s timeout. Deferred responses
# ack within milliseconds then PATCH the real reply via webhook.
DEFERRED_COMMANDS = {"track"}

# Modal-submit custom-id prefixes that need the same deferred treatment
# because they run the slow yfinance/Yahoo/CoinGecko detection path.
DEFERRED_MODAL_PREFIXES = ("alerts_track_submit:",)


class Handler(BaseHTTPRequestHandler):
    def do_POST(self):  # noqa: N802
        if self.path != "/interactions":
            self.send_response(404)
            self.end_headers()
            return
        sig = self.headers.get("X-Signature-Ed25519") or ""
        ts = self.headers.get("X-Signature-Timestamp") or ""
        length = int(self.headers.get("Content-Length") or 0)
        body = self.rfile.read(length) if length else b""

        if not _verify(sig, ts, body):
            self.send_response(401)
            self.end_headers()
            self.wfile.write(b"invalid signature")
            return

        try:
            payload = json.loads(body.decode("utf-8"))
        except Exception:
            self.send_response(400)
            self.end_headers()
            return

        itype = payload.get("type")
        if itype == PING:
            self._json({"type": PONG})
            return
        if itype == APPLICATION_COMMAND:
            cmd_name = (payload.get("data") or {}).get("name")
            if cmd_name in DEFERRED_COMMANDS:
                # Ack now; PATCH the actual message via webhook after we've
                # finished the slow detection work.
                self._json({"type": DEFERRED_CHANNEL_MESSAGE_WITH_SOURCE,
                            "data": {"flags": EPHEMERAL}})
                try:
                    msg = _handle_command(payload)
                except Exception as exc:
                    log.exception("deferred command failed")
                    msg = {"content": f"⚠️ internal error: {exc}"}
                # Discord's follow-up endpoint rejects the `flags` field on
                # PATCH, and won't render `components` unless `content` is set.
                msg.pop("flags", None)
                if "content" not in msg:
                    msg["content"] = ""
                _patch_followup(payload.get("application_id"),
                                payload.get("token"), msg)
                return
            try:
                msg = _handle_command(payload)
            except Exception as exc:
                log.exception("command failed")
                msg = {"content": f"⚠️ internal error: {exc}", "flags": EPHEMERAL}
            self._json({"type": CHANNEL_MESSAGE_WITH_SOURCE, "data": msg})
            return
        if itype == MESSAGE_COMPONENT:
            try:
                response = _handle_component(payload)
            except Exception as exc:
                log.exception("component failed")
                response = {"type": UPDATE_MESSAGE,
                            "data": {"content": f"⚠️ internal error: {exc}",
                                     "components": []}}
            # _handle_component may return a modal sentinel — translate it
            # to a proper MODAL response.
            if isinstance(response, dict) and response.get("_modal"):
                self._json({"type": MODAL, "data": response["data"]})
                return
            self._json(response)
            return
        if itype == MODAL_SUBMIT:
            custom_id = ((payload.get("data") or {}).get("custom_id") or "")
            if any(custom_id.startswith(p) for p in DEFERRED_MODAL_PREFIXES):
                # Ack with a deferred ephemeral message; finish detection
                # and PATCH the real reply via webhook.
                self._json({"type": DEFERRED_CHANNEL_MESSAGE_WITH_SOURCE,
                            "data": {"flags": EPHEMERAL}})
                try:
                    response = _handle_modal_submit(payload)
                except Exception as exc:
                    log.exception("deferred modal_submit failed")
                    response = {"type": UPDATE_MESSAGE,
                                "data": {"content": f"⚠️ internal error: {exc}"}}
                # We acked with a *new ephemeral message*, so any response
                # type/flags from the handler are irrelevant — only the
                # data.content/embeds get sent via the follow-up.
                data = response.get("data") or {}
                data.pop("flags", None)
                if "content" not in data:
                    data["content"] = ""
                _patch_followup(payload.get("application_id"),
                                payload.get("token"), data)
                return
            try:
                response = _handle_modal_submit(payload)
            except Exception as exc:
                log.exception("modal_submit failed")
                response = {"type": UPDATE_MESSAGE,
                            "data": {"content": f"⚠️ {exc}", "components": []}}
            self._json(response)
            return
        self._json({"type": CHANNEL_MESSAGE_WITH_SOURCE,
                    "data": {"content": f"unsupported interaction type {itype}"}})

    def _json(self, obj: dict) -> None:
        body = json.dumps(obj).encode()
        self.send_response(200)
        self.send_header("Content-Type", "application/json")
        self.send_header("Content-Length", str(len(body)))
        self.end_headers()
        self.wfile.write(body)

    def log_message(self, fmt, *args):
        log.info("%s - %s", self.address_string(), fmt % args)


def main():
    logging.basicConfig(level=logging.INFO, format="%(asctime)s [%(name)s] %(message)s")
    if not PUBLIC_KEY_HEX or _verify_key is None:
        # Idle quietly rather than crash-looping under supervisord. Slash
        # commands are off until DISCORD_PUBLIC_KEY is configured.
        log.warning("DISCORD_PUBLIC_KEY not set; interactions server idle.")
        import time
        while True:
            time.sleep(3600)

    # Touch the DB once so manage.run() doesn't race to create the schema.
    snapshot_store.connect(snapshot_store.default_db_path())

    addr = ("127.0.0.1", 5000)
    server = ThreadingHTTPServer(addr, Handler)
    log.info("interactions server listening on %s:%s", *addr)
    server.serve_forever()


if __name__ == "__main__":
    main()
