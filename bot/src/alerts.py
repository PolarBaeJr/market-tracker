"""Discord alerts. Detects new highs/lows on HKD/CAD, Wise effective, and
every tracked instrument; groups results by category in a single message
(HKD/CAD → Wise → Stocks → Bonds → ETF → Crypto → Indices → Commodities)
and posts that message to each guild's default channel. Stdlib only.

Schema is self-bootstrapped in alerts_state so snapshot_store stays clean.
"""

import json
import logging
import sqlite3
from datetime import date, datetime, timedelta, timezone
from urllib.request import Request, urlopen

import snapshot_store


log = logging.getLogger("alerts")


ALERTS_SCHEMA = """
CREATE TABLE IF NOT EXISTS alerts_state (
  ymd TEXT NOT NULL,
  kind TEXT NOT NULL,
  scope TEXT NOT NULL,
  value REAL,
  fired_at TEXT,
  PRIMARY KEY (ymd, kind, scope)
);
"""


HKD_CAD_WINDOWS = (
    ("hkd_cad_7d", 7),
    ("hkd_cad_30d", 30),
    ("hkd_cad_90d", 90),
    ("hkd_cad_365d", 365),
    ("hkd_cad_alltime", None),
)

# Most-significant first; we collapse less-significant scopes when a stronger
# one fires for the same instrument+kind.
HKD_CAD_PRIORITY = [
    "hkd_cad_alltime", "hkd_cad_365d", "hkd_cad_90d", "hkd_cad_30d", "hkd_cad_7d",
]

INSTRUMENT_WINDOWS = (
    ("7d", 7), ("30d", 30), ("90d", 90), ("365d", 365), ("alltime", None),
)

INSTRUMENT_PRIORITY = ["alltime", "365d", "90d", "30d", "7d"]

# Wise retreat fires when current rate falls this fraction below today's high.
WISE_RETREAT_PCT = 0.001  # 0.1%


# Map instrument.kind to a display category. Anything not listed lands in
# "Other" at the bottom of the message.
KIND_TO_CATEGORY = {
    "stock": "Stocks",
    "etf": "ETF",
    "bond": "Bonds",
    "crypto": "Crypto",
    "index": "Indices",
    "commodity": "Commodities",
    "fx_pair": "FX",
    "wise_quote": "Wise",
}


# Display order + emoji for each category in the combined message.
CATEGORY_ORDER = [
    "HKD/CAD", "Wise", "Stocks", "Bonds", "ETF",
    "Crypto", "Indices", "Commodities", "FX", "Other",
]

CATEGORY_EMOJI = {
    "HKD/CAD": "💱", "Wise": "💎", "Stocks": "📊", "Bonds": "🏦",
    "ETF": "📈", "Crypto": "🪙", "Indices": "📊", "Commodities": "🛢️",
    "FX": "💱", "Other": "📌",
}

KIND_EMOJI = {
    "new_high": "📈", "new_low": "📉",
    "retreat": "⚠️", "below_yesterday": "📉",
}


# ----- HTTP -----

def _api(method: str, path: str, token: str, body: dict | None = None) -> dict | None:
    url = f"https://discord.com/api/v10{path}"
    data = json.dumps(body).encode() if body is not None else None
    req = Request(url, data=data, method=method, headers={
        "Authorization": f"Bot {token}",
        "Content-Type": "application/json",
        "User-Agent": "fx-monitor (https://github.com/, 1.0)",
    })
    try:
        with urlopen(req, timeout=10) as r:
            txt = r.read().decode("utf-8", errors="replace")
            return json.loads(txt) if txt else None
    except Exception as exc:
        log.debug("discord %s %s failed: %s", method, path, exc)
        return None


def post_bot_message(channel_id: str, bot_token: str, content: str) -> bool:
    return _api("POST", f"/channels/{channel_id}/messages",
                bot_token, {"content": content}) is not None


def _msg_body(content: str | None = None,
              components: list[dict] | None = None,
              embeds: list[dict] | None = None) -> dict:
    body: dict = {}
    if content is not None:
        body["content"] = content
    if components is not None:
        body["components"] = components
    if embeds is not None:
        body["embeds"] = embeds
    return body


def post_and_get_id(channel_id: str, bot_token: str,
                    content: str | None = None,
                    components: list[dict] | None = None,
                    embeds: list[dict] | None = None) -> str | None:
    res = _api("POST", f"/channels/{channel_id}/messages",
               bot_token, _msg_body(content, components, embeds))
    return res.get("id") if isinstance(res, dict) else None


def patch_message(channel_id: str, message_id: str, bot_token: str,
                  content: str | None = None,
                  components: list[dict] | None = None,
                  embeds: list[dict] | None = None) -> bool:
    return _api("PATCH", f"/channels/{channel_id}/messages/{message_id}",
                bot_token, _msg_body(content, components, embeds)) is not None


def build_alert_components(ymd: str) -> list[dict]:
    """Action row shown under every live alerts message."""
    return [{
        "type": 1,  # ACTION_ROW
        "components": [
            {
                "type": 2,  # BUTTON
                "style": 2,  # secondary
                "label": "Refresh",
                "custom_id": f"alerts_refresh:{ymd}",
                "emoji": {"name": "🔄"},
            },
        ],
    }]


def broadcast(channels, bot_token: str, content: str) -> bool:
    """Plain broadcast — used by the digest. The alert flow uses
    broadcast_live (below) so the per-day message gets edited in place."""
    any_ok = False
    for ch in channels:
        if post_bot_message(ch, bot_token, content):
            any_ok = True
    return any_ok


def post_embed(channel_id: str, bot_token: str, embed: dict) -> bool:
    return _api("POST", f"/channels/{channel_id}/messages",
                bot_token, {"embeds": [embed]}) is not None


def broadcast_embed(channels, bot_token: str, embed: dict) -> bool:
    any_ok = False
    for ch in channels:
        if post_embed(ch, bot_token, embed):
            any_ok = True
    return any_ok


def broadcast_live(conn, channels, bot_token: str, embed: dict,
                   ymd: str) -> bool:
    """Edit today's alerts embed in place per channel; create on first
    call. Message ids cached in settings so subsequent ticks PATCH the
    same message. Each message carries the refresh button."""
    components = build_alert_components(ymd)
    embeds = [embed]
    any_ok = False
    for ch in channels:
        key = f"alert_msg:{ch}:{ymd}"
        msg_id = snapshot_store.get_setting(conn, key)
        if msg_id and patch_message(ch, msg_id, bot_token,
                                    content="", components=components, embeds=embeds):
            any_ok = True
            continue
        new_id = post_and_get_id(ch, bot_token,
                                 components=components, embeds=embeds)
        if new_id:
            with conn:
                snapshot_store.set_setting(conn, key, new_id)
            any_ok = True
    return any_ok


# ----- shared dedupe helpers -----

def _already_fired(conn, ymd: str, kind: str, scope: str) -> bool:
    row = conn.execute(
        "SELECT 1 FROM alerts_state WHERE ymd=? AND kind=? AND scope=?",
        (ymd, kind, scope),
    ).fetchone()
    return row is not None


def _record(conn, ymd: str, kind: str, scope: str, value: float) -> None:
    with conn:
        conn.execute(
            "INSERT OR IGNORE INTO alerts_state (ymd, kind, scope, value, fired_at) "
            "VALUES (?, ?, ?, ?, ?)",
            (ymd, kind, scope, value, datetime.now(timezone.utc).isoformat()),
        )


def _fired_extreme(conn, kind: str, scope: str, agg: str) -> float | None:
    if agg not in ("MAX", "MIN"):
        raise ValueError(agg)
    row = conn.execute(
        f"SELECT {agg}(value) AS v FROM alerts_state WHERE kind=? AND scope=?",
        (kind, scope),
    ).fetchone()
    return row["v"] if row else None


# ----- HKD/CAD detection -----

def _detect_hkd_cad(series, today_date, today_value):
    historical = [(d, v) for (d, v) in series if d < today_date]
    detections = []
    for scope, n in HKD_CAD_WINDOWS:
        if n is None:
            window_vals = [v for (_, v) in historical]
        else:
            cutoff = today_date - timedelta(days=n)
            window_vals = [v for (d, v) in historical if d >= cutoff]
        if not window_vals:
            continue
        prior_max = max(window_vals)
        prior_min = min(window_vals)
        if today_value > prior_max:
            detections.append(("new_high", scope, today_value, prior_max))
        if today_value < prior_min:
            detections.append(("new_low", scope, today_value, prior_min))
    return detections


def _filter_priority_pairs(detections, priority):
    """Keep only the most significant scope per kind."""
    by_kind = {}
    for d in detections:
        by_kind.setdefault(d[0], []).append(d)
    out = []
    for items in by_kind.values():
        items.sort(key=lambda d: priority.index(d[1]) if d[1] in priority else 999)
        out.append(items[0])
    return out


def _hkd_cad_alerts(conn, today_date, today_value):
    if today_value is None:
        return []
    series = snapshot_store.cad_hkd_series(snapshot_store.load_snapshots(conn))
    raw = _detect_hkd_cad(series, today_date, float(today_value))
    raw = _filter_priority_pairs(raw, HKD_CAD_PRIORITY)
    scope_label = {
        "hkd_cad_7d": "7d", "hkd_cad_30d": "30d", "hkd_cad_90d": "90d",
        "hkd_cad_365d": "365d", "hkd_cad_alltime": "alltime",
    }
    out = []
    for kind, scope_full, value, prior in raw:
        out.append({
            "category": "HKD/CAD", "kind": kind, "scope": scope_label[scope_full],
            "value": value, "prior": prior,
            "name": "HKD/CAD", "currency": None,
            "dedupe_ymd": today_date.isoformat(), "dedupe_scope": scope_full,
        })
    return out


# ----- Wise detection -----

def _wise_extremes(conn, today_date):
    row = conn.execute(
        "SELECT MAX(effective_rate) AS hi, MIN(effective_rate) AS lo "
        "FROM wise_ticks WHERE date < ? AND effective_rate IS NOT NULL",
        (today_date.isoformat(),),
    ).fetchone()
    if row is None:
        return None, None
    return row["hi"], row["lo"]


def _today_wise_high(conn, today_date):
    row = conn.execute(
        "SELECT wise_high_effective FROM snapshots WHERE date=?",
        (today_date.isoformat(),),
    ).fetchone()
    return row["wise_high_effective"] if row else None


def _last_prior_wise_effective(conn, today_date):
    row = conn.execute(
        "SELECT wise_effective_rate FROM snapshots "
        "WHERE date<? AND wise_effective_rate IS NOT NULL "
        "ORDER BY date DESC LIMIT 1",
        (today_date.isoformat(),),
    ).fetchone()
    return row["wise_effective_rate"] if row else None


def _wise_alerts(conn, today_date, today_wise_effective):
    if today_wise_effective is None:
        return []
    out = []
    value = float(today_wise_effective)
    hi, lo = _wise_extremes(conn, today_date)
    scope_alltime = "wise_effective_alltime"
    ymd = today_date.isoformat()
    hour_bucket = datetime.now(timezone.utc).strftime("%Y-%m-%dT%H")

    prior_fired_hi = _fired_extreme(conn, "new_high", scope_alltime, "MAX")
    hi_candidates = [v for v in (hi, prior_fired_hi) if v is not None]
    threshold_hi = max(hi_candidates) if hi_candidates else None
    if threshold_hi is not None and value > threshold_hi:
        out.append({
            "category": "Wise", "kind": "new_high", "scope": "alltime",
            "value": value, "prior": threshold_hi,
            "name": "Wise effective", "currency": None,
            "dedupe_ymd": hour_bucket, "dedupe_scope": scope_alltime,
        })

    prior_fired_lo = _fired_extreme(conn, "new_low", scope_alltime, "MIN")
    lo_candidates = [v for v in (lo, prior_fired_lo) if v is not None]
    threshold_lo = min(lo_candidates) if lo_candidates else None
    if threshold_lo is not None and value < threshold_lo:
        out.append({
            "category": "Wise", "kind": "new_low", "scope": "alltime",
            "value": value, "prior": threshold_lo,
            "name": "Wise effective", "currency": None,
            "dedupe_ymd": hour_bucket, "dedupe_scope": scope_alltime,
        })

    today_high = _today_wise_high(conn, today_date)
    if today_high is not None and value < today_high * (1 - WISE_RETREAT_PCT):
        out.append({
            "category": "Wise", "kind": "retreat", "scope": "today",
            "value": value, "prior": today_high,
            "name": "Wise effective", "currency": None,
            "dedupe_ymd": ymd, "dedupe_scope": "wise_effective_retreat",
        })

    yest = _last_prior_wise_effective(conn, today_date)
    if yest is not None and value < yest:
        out.append({
            "category": "Wise", "kind": "below_yesterday", "scope": "today",
            "value": value, "prior": yest,
            "name": "Wise effective", "currency": None,
            "dedupe_ymd": ymd, "dedupe_scope": "wise_effective_below_yesterday",
        })
    return out


# ----- Instrument detection -----

def _category_for_kind(kind: str) -> str:
    return KIND_TO_CATEGORY.get(kind, "Other")


def _instrument_alerts(conn, today_date):
    instruments = snapshot_store.list_instruments(conn, enabled_only=True)
    out = []
    for inst in instruments:
        iid = inst["id"]
        kind_str = inst.get("kind") or "stock"
        category = _category_for_kind(kind_str)
        currency = inst.get("currency")
        display = inst.get("display_name") or iid

        latest = snapshot_store.latest_price(conn, iid)
        if not latest:
            continue
        current = float(latest["price"])

        rows = conn.execute(
            "SELECT date, close, high, low FROM daily_close "
            "WHERE instrument_id=? AND date < ? AND close IS NOT NULL "
            "ORDER BY date ASC",
            (iid, today_date.isoformat()),
        ).fetchall()
        if not rows:
            continue

        # Per-instrument detections; we collapse to one per kind below.
        per_inst = []
        for scope_name, days in INSTRUMENT_WINDOWS:
            if days is None:
                window = rows
            else:
                cutoff = (today_date - timedelta(days=days)).isoformat()
                window = [r for r in rows if r["date"] >= cutoff]
            if not window:
                continue
            highs = [(r["high"] if r["high"] is not None else r["close"]) for r in window]
            lows = [(r["low"] if r["low"] is not None else r["close"]) for r in window]
            wmax = max(highs)
            wmin = min(lows)
            scope_full = f"inst:{iid}:{scope_name}"
            if current > wmax:
                fired_max = _fired_extreme(conn, "new_high", scope_full, "MAX")
                if fired_max is None or current > fired_max:
                    per_inst.append(("new_high", scope_name, scope_full, current, wmax))
            if current < wmin:
                fired_min = _fired_extreme(conn, "new_low", scope_full, "MIN")
                if fired_min is None or current < fired_min:
                    per_inst.append(("new_low", scope_name, scope_full, current, wmin))

        # Collapse to highest-priority scope per kind, like HKD/CAD.
        by_kind = {}
        for det in per_inst:
            by_kind.setdefault(det[0], []).append(det)
        for items in by_kind.values():
            items.sort(key=lambda d: INSTRUMENT_PRIORITY.index(d[1])
                       if d[1] in INSTRUMENT_PRIORITY else 999)
            kind, scope_name, scope_full, value, prior = items[0]
            out.append({
                "category": category, "kind": kind, "scope": scope_name,
                "value": value, "prior": prior,
                "name": display, "currency": currency,
                "dedupe_ymd": today_date.isoformat(),
                "dedupe_scope": scope_full,
            })
    return out


# ----- Rendering -----

def _scope_label(scope: str) -> str:
    return {
        "7d": "7-day", "30d": "30-day", "90d": "90-day",
        "365d": "365-day", "alltime": "all-time", "today": "today's",
    }.get(scope, scope)


def _fmt_value(alert: dict) -> str:
    v = alert.get("value")
    if v is None:
        return "—"
    cat = alert.get("category")
    cur = alert.get("currency")
    # HKD/CAD and Wise are fractional FX rates; everything else is a price
    # in some currency where two decimals reads naturally.
    if cat in ("HKD/CAD", "Wise") or not cur:
        return f"{v:.5f}"
    return f"{v:,.2f} {cur}".rstrip()


def _fmt_prior(alert: dict) -> str:
    p = alert.get("prior")
    if p is None:
        return "—"
    cat = alert.get("category")
    cur = alert.get("currency")
    if cat in ("HKD/CAD", "Wise") or not cur:
        return f"{p:.5f}"
    return f"{p:,.2f} {cur}".rstrip()


_NAME_W = 20
_KIND_W = 14  # fits "all-time high"

# ANSI styles (rendered inside ```ansi fenced blocks). 1; prefix = bold.
_ANSI_RESET = "\x1b[0m"
_KIND_COLOR = {
    "new_high":        "\x1b[1;32m",  # bold green
    "new_low":         "\x1b[1;31m",  # bold red
    "retreat":         "\x1b[1;33m",  # bold yellow
    "below_yesterday": "\x1b[0;33m",  # yellow
}


def _kind_text(a: dict) -> str:
    kind = a["kind"]
    label = _scope_label(a.get("scope") or "")
    if kind == "new_high":
        return f"{label} high"
    if kind == "new_low":
        return f"{label} low"
    if kind == "retreat":
        return "retreat"
    if kind == "below_yesterday":
        return "below prev"
    return kind


def _format_line(a: dict) -> str:
    icon = KIND_EMOJI.get(a["kind"], "•")
    name = a["name"]
    if len(name) > _NAME_W:
        name = name[:_NAME_W - 1] + "…"
    kind_txt = _kind_text(a)
    if len(kind_txt) > _KIND_W:
        kind_txt = kind_txt[:_KIND_W]
    line = f"  {icon}  {name:<{_NAME_W}}  {kind_txt:<{_KIND_W}}  {_fmt_value(a)}"
    if a.get("prior") is not None:
        line += f"   (prior {_fmt_prior(a)})"
    color = _KIND_COLOR.get(a["kind"], "")
    return f"{color}{line}{_ANSI_RESET}" if color else line


def _embed_color(alerts: list[dict]) -> int:
    """Pick a stripe color based on the most-significant alert kind."""
    kinds = {a["kind"] for a in alerts}
    if "new_low" in kinds or "below_yesterday" in kinds:
        return 0xED4245  # red
    if "retreat" in kinds:
        return 0xFEE75C  # yellow
    if "new_high" in kinds:
        return 0x57F287  # green
    return 0x5865F2      # blurple


def _render(alerts: list[dict], today_date) -> dict:
    """Return a Discord embed describing all alerts that have fired today.
    Each category becomes its own field with an ansi code-block value so
    Discord renders monospace + colored entries inside an embed."""
    by_cat: dict[str, list[dict]] = {}
    for a in alerts:
        by_cat.setdefault(a["category"], []).append(a)

    fields: list[dict] = []
    for cat in CATEGORY_ORDER:
        items = by_cat.get(cat) or []
        if not items:
            continue
        items.sort(key=lambda a: 0 if a["kind"] == "new_high"
                   else 1 if a["kind"] == "new_low" else 2)
        emoji = CATEGORY_EMOJI.get(cat, "")
        body = "\n".join(_format_line(a) for a in items)
        value = f"```ansi\n{body}\n```"
        if len(value) > 1024:
            value = value[:1018] + "\n...```"
        fields.append({"name": f"{emoji} {cat}", "value": value, "inline": False})

    return {
        "title": "📊 Live Market Alerts",
        "description": today_date.strftime("%A · %b %d, %Y"),
        "color": _embed_color(alerts),
        "fields": fields,
        "footer": {"text": "Market Tracker · auto-updates each tick"},
        "timestamp": datetime.now(timezone.utc).isoformat(),
    }


# ----- reconstruction from alerts_state for live-update edits -----

def _alert_from_state(conn, kind: str, scope: str, value: float) -> dict | None:
    """Reconstruct a presentation alert from a stored alerts_state row.
    Prior is unknown after the fact; we keep the value only."""
    if scope.startswith("hkd_cad_"):
        win = scope[len("hkd_cad_"):]
        return {"category": "HKD/CAD", "kind": kind, "scope": win,
                "value": value, "prior": None,
                "name": "HKD/CAD", "currency": None}
    if scope == "wise_effective_alltime":
        return {"category": "Wise", "kind": kind, "scope": "alltime",
                "value": value, "prior": None,
                "name": "Wise effective", "currency": None}
    if scope == "wise_effective_retreat":
        return {"category": "Wise", "kind": "retreat", "scope": "today",
                "value": value, "prior": None,
                "name": "Wise effective", "currency": None}
    if scope == "wise_effective_below_yesterday":
        return {"category": "Wise", "kind": "below_yesterday", "scope": "today",
                "value": value, "prior": None,
                "name": "Wise effective", "currency": None}
    if scope.startswith("inst:"):
        parts = scope.split(":")
        # scope = inst:<source>:<symbol>:<window>; instrument id =
        # source:symbol; some symbols contain dots/dashes but never colons.
        if len(parts) < 4:
            return None
        iid = ":".join(parts[1:-1])
        window = parts[-1]
        inst = snapshot_store.get_instrument(conn, iid)
        if not inst:
            return None
        return {"category": _category_for_kind(inst.get("kind") or "stock"),
                "kind": kind, "scope": window, "value": value, "prior": None,
                "name": inst.get("display_name") or iid,
                "currency": inst.get("currency")}
    return None


def _load_today_fired(conn, today_date) -> list[dict]:
    """Pull every alert recorded today (including hour-bucketed Wise rows)."""
    rows = conn.execute(
        "SELECT kind, scope, value FROM alerts_state WHERE ymd LIKE ?",
        (today_date.isoformat() + "%",),
    ).fetchall()
    out: list[dict] = []
    for row in rows:
        a = _alert_from_state(conn, row["kind"], row["scope"], row["value"])
        if a:
            out.append(a)
    return out


def _merge(stored: list[dict], fresh: list[dict]) -> list[dict]:
    """Prefer the fresh alert (it has `prior`) when the same (name, kind,
    scope) appears in both lists."""
    by_key: dict[tuple[str, str, str], dict] = {}
    for a in stored:
        by_key[(a["name"], a["kind"], a["scope"])] = a
    for a in fresh:
        by_key[(a["name"], a["kind"], a["scope"])] = a
    return list(by_key.values())


_SCOPE_PRIORITY = {"alltime": 0, "365d": 1, "90d": 2, "30d": 3, "7d": 4, "today": 5}


def _collapse_top_scope(alerts: list[dict]) -> list[dict]:
    """For each (category, name, kind), keep only the most significant scope.
    Bitcoin firing both `7d high` and `all-time high` collapses to just the
    all-time entry — the bigger event implies the smaller ones."""
    by_key: dict[tuple[str, str, str], dict] = {}
    for a in alerts:
        key = (a["category"], a["name"], a["kind"])
        cur = by_key.get(key)
        if cur is None:
            by_key[key] = a
            continue
        cur_p = _SCOPE_PRIORITY.get(cur["scope"], 99)
        new_p = _SCOPE_PRIORITY.get(a["scope"], 99)
        if new_p < cur_p:
            by_key[key] = a
        elif new_p == cur_p and a.get("prior") is not None and cur.get("prior") is None:
            # Same scope; prefer the row that still has the prior value.
            by_key[key] = a
    return list(by_key.values())


# ----- public entry -----

def render_current(conn, today_date) -> dict | None:
    """Return the embed describing every alert that's fired today. Used by
    the Refresh button to rebuild the embed without rerunning detection."""
    stored = _load_today_fired(conn, today_date)
    if not stored:
        return None
    merged = _collapse_top_scope(_merge(stored, []))
    return _render(merged, today_date)


def check_and_alert(conn: sqlite3.Connection, today_date: date,
                    today_hkd_cad: float | None,
                    today_wise_effective: float | None,
                    bot_token: str, channels) -> list[str]:
    """Detect every alert across HKD/CAD, Wise, and tracked instruments;
    send one combined message; record fired state. Returns logging keys."""
    conn.executescript(ALERTS_SCHEMA)
    if not bot_token or not channels:
        return []

    candidates: list[dict] = []
    candidates += _hkd_cad_alerts(conn, today_date, today_hkd_cad)
    candidates += _wise_alerts(conn, today_date, today_wise_effective)
    candidates += _instrument_alerts(conn, today_date)

    fresh = [a for a in candidates
             if not _already_fired(conn, a["dedupe_ymd"], a["kind"], a["dedupe_scope"])]

    # Record fresh fires first so _load_today_fired sees them too.
    fired_keys: list[str] = []
    for a in fresh:
        _record(conn, a["dedupe_ymd"], a["kind"], a["dedupe_scope"], a["value"])
        fired_keys.append(f"{a['kind']}:{a['dedupe_scope']}")

    # Refresh the live message on every tick that has something to show —
    # both new fires and existing fires from earlier ticks. The "Updated"
    # footer uses Discord's <t:…:T>/<t:…:R> so every viewer sees their own
    # local time and a live relative timestamp.
    stored = _load_today_fired(conn, today_date)
    if not stored and not fresh:
        return fired_keys
    merged = _collapse_top_scope(_merge(stored, fresh))
    embed = _render(merged, today_date)
    broadcast_live(conn, channels, bot_token, embed, today_date.isoformat())
    return fired_keys
