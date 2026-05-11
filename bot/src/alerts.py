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


def broadcast(channels, bot_token: str, content: str) -> bool:
    """Post the same message to every channel. Returns True if at least one
    delivery succeeded — used to decide whether to mark an alert as fired."""
    any_ok = False
    for ch in channels:
        if post_bot_message(ch, bot_token, content):
            any_ok = True
    return any_ok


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


# Wise retreat fires when current rate falls this fraction below today's high.
WISE_RETREAT_PCT = 0.001  # 0.1%


def _today_wise_high(conn: sqlite3.Connection, today_date: date) -> float | None:
    row = conn.execute(
        "SELECT wise_high_effective FROM snapshots WHERE date=?",
        (today_date.isoformat(),),
    ).fetchone()
    if row is None:
        return None
    return row["wise_high_effective"]


def _last_prior_wise_effective(conn: sqlite3.Connection, today_date: date) -> float | None:
    row = conn.execute(
        "SELECT wise_effective_rate FROM snapshots "
        "WHERE date<? AND wise_effective_rate IS NOT NULL "
        "ORDER BY date DESC LIMIT 1",
        (today_date.isoformat(),),
    ).fetchone()
    if row is None:
        return None
    return row["wise_effective_rate"]


def _fired_extreme(conn: sqlite3.Connection, kind: str, scope: str, agg: str) -> float | None:
    """Look up the most extreme value we've ever fired for this kind/scope.
    agg is 'MAX' for new_high alerts, 'MIN' for new_low — so the threshold
    only advances in the alert's direction."""
    if agg not in ("MAX", "MIN"):
        raise ValueError(agg)
    row = conn.execute(
        f"SELECT {agg}(value) AS v FROM alerts_state WHERE kind=? AND scope=?",
        (kind, scope),
    ).fetchone()
    return row["v"] if row else None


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
                    bot_token: str, channels) -> list[str]:
    """Detect new highs/lows; broadcast to every channel; record state.
    Returns list of sent alert keys for logging. `channels` is a list of
    channel ids — each guild's default channel."""
    conn.executescript(ALERTS_SCHEMA)

    if not bot_token or not channels:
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
            ok = broadcast(channels, bot_token, content)
            if ok:
                _record(conn, ymd, kind, scope, value)
                fired.append(f"{kind}:{scope}")

    if today_wise_effective is not None:
        hi, lo = _wise_extremes(conn, today_date)
        scope = "wise_effective_alltime"
        value = float(today_wise_effective)

        # Threshold = highest of (historical max, highest value we've already
        # pinged for). Without this we'd re-fire every hour for the same
        # plateau because the hour bucket dedupe rolls over each hour.
        prior_fired_hi = _fired_extreme(conn, "new_high", scope, "MAX")
        hi_candidates = [v for v in (hi, prior_fired_hi) if v is not None]
        threshold_hi = max(hi_candidates) if hi_candidates else None
        if threshold_hi is not None and value > threshold_hi:
            kind = "new_high"
            if not _already_fired(conn, hour_bucket, kind, scope):
                content = _format_wise_message(kind, value, threshold_hi)
                if broadcast(channels, bot_token, content):
                    _record(conn, hour_bucket, kind, scope, value)
                    fired.append(f"{kind}:{scope}")

        prior_fired_lo = _fired_extreme(conn, "new_low", scope, "MIN")
        lo_candidates = [v for v in (lo, prior_fired_lo) if v is not None]
        threshold_lo = min(lo_candidates) if lo_candidates else None
        if threshold_lo is not None and value < threshold_lo:
            kind = "new_low"
            if not _already_fired(conn, hour_bucket, kind, scope):
                content = _format_wise_message(kind, value, threshold_lo)
                if broadcast(channels, bot_token, content):
                    _record(conn, hour_bucket, kind, scope, value)
                    fired.append(f"{kind}:{scope}")

        # Retreat: today's rate has fallen ≥ WISE_RETREAT_PCT below today's high.
        # One fire per day so we get a single "you missed it" warning.
        today_high = _today_wise_high(conn, today_date)
        if today_high is not None and value < today_high * (1 - WISE_RETREAT_PCT):
            scope_r = "wise_effective_retreat"
            if not _already_fired(conn, ymd, "new_low", scope_r):
                drop_pct = (value / today_high - 1) * 100
                content = (
                    f"⚠️ Wise rate retreating. Today's high was {today_high:.5f}; "
                    f"now {value:.5f} ({drop_pct:+.2f}%). Window may be closing."
                )
                if broadcast(channels, bot_token, content):
                    _record(conn, ymd, "new_low", scope_r, value)
                    fired.append(f"new_low:{scope_r}")

        # Below-yesterday: today's effective dipped under the last recorded
        # prior-day effective rate. One fire per day.
        yest = _last_prior_wise_effective(conn, today_date)
        if yest is not None and value < yest:
            scope_y = "wise_effective_below_yesterday"
            if not _already_fired(conn, ymd, "new_low", scope_y):
                drop_pct = (value / yest - 1) * 100
                content = (
                    f"📉 Wise effective dipped below yesterday's. "
                    f"Yesterday: {yest:.5f}, now {value:.5f} ({drop_pct:+.2f}%)."
                )
                if broadcast(channels, bot_token, content):
                    _record(conn, ymd, "new_low", scope_y, value)
                    fired.append(f"new_low:{scope_y}")

    return fired
