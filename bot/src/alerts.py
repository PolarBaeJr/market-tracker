"""
Discord alerting for new highs/lows on HKD/CAD and Wise effective rate.
Stdlib only. Self-bootstraps its own state table so snapshot_store stays untouched.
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

# Most-significant first; we suppress less-significant scopes when a stronger one fires.
HKD_CAD_PRIORITY = [
    "hkd_cad_alltime",
    "hkd_cad_365d",
    "hkd_cad_90d",
    "hkd_cad_30d",
    "hkd_cad_7d",
]


def post_bot_message(channel_id: str, bot_token: str, content: str) -> bool:
    url = f"https://discord.com/api/v10/channels/{channel_id}/messages"
    data = json.dumps({"content": content}).encode()
    req = Request(url, data=data, method="POST", headers={
        "Authorization": f"Bot {bot_token}",
        "Content-Type": "application/json",
        "User-Agent": "fx-monitor (https://github.com/, 1.0)",
    })
    try:
        with urlopen(req, timeout=10) as r:
            return 200 <= r.status < 300
    except Exception:
        return False


def _scope_label(scope: str) -> str:
    if scope == "hkd_cad_alltime":
        return "all-time"
    if scope == "hkd_cad_7d":
        return "7-day"
    if scope == "hkd_cad_30d":
        return "30-day"
    if scope == "hkd_cad_90d":
        return "90-day"
    if scope == "hkd_cad_365d":
        return "365-day"
    return scope


def _format_hkd_cad_message(kind: str, scope: str, value: float, prior: float) -> str:
    label = _scope_label(scope)
    if kind == "new_high":
        if scope == "hkd_cad_alltime":
            return (
                f"📈 New all-time high on HKD/CAD: {value:.5f}. "
                f"Prior best was {prior:.5f}. Convert?"
            )
        return (
            f"📈 New {label} high on HKD/CAD: {value:.5f}. "
            f"Prior {label} max was {prior:.5f}. Convert?"
        )
    if scope == "hkd_cad_alltime":
        return (
            f"📉 New all-time low on HKD/CAD: {value:.5f}. "
            f"Prior worst was {prior:.5f}."
        )
    return (
        f"📉 New {label} low on HKD/CAD: {value:.5f}. "
        f"Prior {label} min was {prior:.5f}."
    )


def _format_wise_message(kind: str, value: float, prior: float) -> str:
    if kind == "new_high":
        return (
            f"📈 Wise effective rate hit a new local high: {value:.5f}. "
            f"Prior best was {prior:.5f}."
        )
    return (
        f"📉 Wise effective rate hit a new local low: {value:.5f}. "
        f"Prior worst was {prior:.5f}."
    )


def _detect_hkd_cad(series: list[tuple[date, float]], today_date: date,
                    today_value: float) -> list[tuple[str, str, float, float]]:
    historical = [(d, v) for (d, v) in series if d < today_date]
    detections: list[tuple[str, str, float, float]] = []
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


def _filter_priority(detections: list[tuple[str, str, float, float]]
                     ) -> list[tuple[str, str, float, float]]:
    by_kind: dict[str, list[tuple[str, str, float, float]]] = {}
    for d in detections:
        by_kind.setdefault(d[0], []).append(d)
    out: list[tuple[str, str, float, float]] = []
    for kind, items in by_kind.items():
        ranked = sorted(
            items,
            key=lambda d: HKD_CAD_PRIORITY.index(d[1]) if d[1] in HKD_CAD_PRIORITY else 999,
        )
        out.append(ranked[0])
    return out


def _wise_extremes(conn: sqlite3.Connection, today_date: date
                   ) -> tuple[float | None, float | None]:
    row = conn.execute(
        "SELECT MAX(effective_rate) AS hi, MIN(effective_rate) AS lo "
        "FROM wise_ticks WHERE date < ? AND effective_rate IS NOT NULL",
        (today_date.isoformat(),),
    ).fetchone()
    if row is None:
        return None, None
    return row["hi"], row["lo"]


def _already_fired(conn: sqlite3.Connection, ymd: str, kind: str, scope: str) -> bool:
    row = conn.execute(
        "SELECT 1 FROM alerts_state WHERE ymd=? AND kind=? AND scope=?",
        (ymd, kind, scope),
    ).fetchone()
    return row is not None


def _record(conn: sqlite3.Connection, ymd: str, kind: str, scope: str, value: float) -> None:
    with conn:
        conn.execute(
            "INSERT OR IGNORE INTO alerts_state (ymd, kind, scope, value, fired_at) "
            "VALUES (?, ?, ?, ?, ?)",
            (ymd, kind, scope, value, datetime.now(timezone.utc).isoformat()),
        )


def check_and_alert(conn: sqlite3.Connection, today_date: date,
                    today_hkd_cad: float | None,
                    today_wise_effective: float | None,
                    bot_token: str, channel_id: str) -> list[str]:
    """Detect new highs/lows; post to Discord; record state. Returns list of
    sent alert keys for logging."""
    conn.executescript(ALERTS_SCHEMA)

    if not bot_token or not channel_id:
        return []

    ymd = today_date.isoformat()
    # Wise quote is intraday-volatile, so we dedupe per-hour rather than per-day.
    hour_bucket = datetime.now(timezone.utc).strftime("%Y-%m-%dT%H")
    fired: list[str] = []

    if today_hkd_cad is not None:
        series = snapshot_store.cad_hkd_series(snapshot_store.load_snapshots(conn))
        detections = _detect_hkd_cad(series, today_date, float(today_hkd_cad))
        for kind, scope, value, prior in _filter_priority(detections):
            if _already_fired(conn, ymd, kind, scope):
                continue
            content = _format_hkd_cad_message(kind, scope, value, prior)
            ok = post_bot_message(channel_id, bot_token, content)
            if ok:
                _record(conn, ymd, kind, scope, value)
                fired.append(f"{kind}:{scope}")

    if today_wise_effective is not None:
        hi, lo = _wise_extremes(conn, today_date)
        scope = "wise_effective_alltime"
        value = float(today_wise_effective)
        if hi is not None and value > hi:
            kind = "new_high"
            if not _already_fired(conn, hour_bucket, kind, scope):
                content = _format_wise_message(kind, value, hi)
                if post_bot_message(channel_id, bot_token, content):
                    _record(conn, hour_bucket, kind, scope, value)
                    fired.append(f"{kind}:{scope}")
        if lo is not None and value < lo:
            kind = "new_low"
            if not _already_fired(conn, hour_bucket, kind, scope):
                content = _format_wise_message(kind, value, lo)
                if post_bot_message(channel_id, bot_token, content):
                    _record(conn, hour_bucket, kind, scope, value)
                    fired.append(f"{kind}:{scope}")

    return fired
