"""
Shared snapshot persistence and rolling-window stats for fx-monitor.
Stdlib only. Used by fx_check.py and website/build_data.py.

The snapshot dict shape produced/consumed here matches the legacy JSON layout:
  {timestamp, rates, oil, wise, news, windows,
   optional: source, wise_ticks, wise_high}
so existing callers see the same keys whether data came from JSON or SQLite.
"""

import json
import re
import sqlite3
from datetime import date, datetime, timedelta
from pathlib import Path
from typing import Iterator  # noqa: F401  used by iter_legacy_json


SNAPSHOT_RE = re.compile(r"^snapshot_(\d{8})\.json$")


SCHEMA = """
CREATE TABLE IF NOT EXISTS snapshots (
  date TEXT PRIMARY KEY,
  timestamp TEXT NOT NULL,
  usd_cad REAL, hkd_cad REAL, cad_usd REAL, cad_hkd REAL,
  rates_date TEXT,
  wti_price REAL, wti_prev_close REAL, wti_change_pct REAL, wti_as_of TEXT,
  brent_price REAL, brent_prev_close REAL, brent_change_pct REAL, brent_as_of TEXT,
  wise_mid_rate REAL, wise_effective_rate REAL, wise_fee_hkd REAL,
  wise_send_amount_hkd REAL, wise_received_cad REAL,
  wise_is_mid_market INTEGER, wise_fetched_at TEXT,
  wise_high_effective REAL, wise_high_mid REAL, wise_high_ts TEXT,
  source TEXT
);

CREATE TABLE IF NOT EXISTS news (
  date TEXT NOT NULL,
  position INTEGER NOT NULL,
  topic TEXT, title TEXT, source TEXT, pub_date TEXT, link TEXT,
  PRIMARY KEY (date, position)
);

CREATE TABLE IF NOT EXISTS wise_ticks (
  ts TEXT PRIMARY KEY,
  date TEXT NOT NULL,
  mid_rate REAL, effective_rate REAL, fee_hkd REAL
);

CREATE INDEX IF NOT EXISTS idx_news_date ON news(date);
CREATE INDEX IF NOT EXISTS idx_wise_ticks_date ON wise_ticks(date);
"""


def default_snapshots_dir() -> Path:
    return Path.home() / "fx_monitor" / "snapshots"


def default_db_path() -> Path:
    return Path.home() / "fx_monitor" / "market.db"


def connect(db_path: Path) -> sqlite3.Connection:
    db_path.parent.mkdir(parents=True, exist_ok=True)
    conn = sqlite3.connect(str(db_path), timeout=5.0, isolation_level=None)
    conn.row_factory = sqlite3.Row
    # WAL keeps cron's write from blocking build_data's concurrent reads.
    conn.execute("PRAGMA journal_mode=WAL;")
    conn.execute("PRAGMA busy_timeout=5000;")
    conn.execute("PRAGMA foreign_keys=ON;")
    conn.executescript(SCHEMA)
    return conn


# ----- legacy JSON helpers (used only by migrate_to_sqlite.py) -----

def _parse_name(name: str) -> date | None:
    m = SNAPSHOT_RE.match(name)
    if not m:
        return None
    try:
        return datetime.strptime(m.group(1), "%Y%m%d").date()
    except ValueError:
        return None


def iter_legacy_json(snap_dir: Path) -> Iterator[tuple[date, dict]]:
    if not snap_dir.exists():
        return
    files = sorted(snap_dir.glob("snapshot_*.json"))
    for f in files:
        d = _parse_name(f.name)
        if d is None:
            continue
        try:
            data = json.loads(f.read_text())
        except (OSError, json.JSONDecodeError):
            continue
        yield d, data


# ----- date derivation -----

def _snapshot_date(snapshot: dict) -> date:
    # Key by `timestamp` (the moment the snapshot was taken), not BoC's
    # `rates.date` which lags one business day and would clobber backfilled rows.
    ts = snapshot.get("timestamp")
    if isinstance(ts, str):
        try:
            return datetime.fromisoformat(ts.replace("Z", "+00:00")).date()
        except ValueError:
            pass
    rates = snapshot.get("rates") or {}
    rd = rates.get("date")
    if isinstance(rd, str):
        try:
            return datetime.strptime(rd, "%Y-%m-%d").date()
        except ValueError:
            pass
    raise ValueError("snapshot has no usable date in timestamp or rates.date")


def _f(v):
    if v is None:
        return None
    try:
        return float(v)
    except (TypeError, ValueError):
        return None


# ----- write API -----

def upsert_snapshot(conn: sqlite3.Connection, snapshot: dict) -> None:
    d = _snapshot_date(snapshot)
    date_str = d.isoformat()
    rates = snapshot.get("rates") or {}
    oil = snapshot.get("oil") or {}
    wti = oil.get("WTI") or {}
    brent = oil.get("Brent") or {}
    wise = snapshot.get("wise") or {}
    high = snapshot.get("wise_high") or {}

    row = (
        date_str,
        snapshot.get("timestamp"),
        _f(rates.get("USD/CAD")),
        _f(rates.get("HKD/CAD")),
        _f(rates.get("CAD/USD")),
        _f(rates.get("CAD/HKD")),
        rates.get("date"),
        _f(wti.get("price")), _f(wti.get("prev_close")), _f(wti.get("change_pct")), wti.get("as_of"),
        _f(brent.get("price")), _f(brent.get("prev_close")), _f(brent.get("change_pct")), brent.get("as_of"),
        _f(wise.get("mid_rate")), _f(wise.get("effective_rate")), _f(wise.get("fee_hkd")),
        _f(wise.get("send_amount_hkd")), _f(wise.get("received_cad")),
        (1 if wise.get("is_mid_market") else 0) if wise.get("is_mid_market") is not None else None,
        wise.get("fetched_at"),
        _f(high.get("effective_rate")), _f(high.get("mid_rate")), high.get("ts"),
        snapshot.get("source"),
    )

    with conn:
        conn.execute(
            """
            INSERT OR REPLACE INTO snapshots (
              date, timestamp,
              usd_cad, hkd_cad, cad_usd, cad_hkd, rates_date,
              wti_price, wti_prev_close, wti_change_pct, wti_as_of,
              brent_price, brent_prev_close, brent_change_pct, brent_as_of,
              wise_mid_rate, wise_effective_rate, wise_fee_hkd,
              wise_send_amount_hkd, wise_received_cad,
              wise_is_mid_market, wise_fetched_at,
              wise_high_effective, wise_high_mid, wise_high_ts,
              source
            ) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
            """,
            row,
        )

        conn.execute("DELETE FROM news WHERE date=?", (date_str,))
        news = snapshot.get("news") or []
        for i, h in enumerate(news):
            conn.execute(
                "INSERT INTO news (date, position, topic, title, source, pub_date, link) "
                "VALUES (?, ?, ?, ?, ?, ?, ?)",
                (
                    date_str, i,
                    h.get("topic"), h.get("title"), h.get("source"),
                    h.get("pub_date"), h.get("link"),
                ),
            )

        for t in snapshot.get("wise_ticks") or []:
            ts = t.get("ts")
            if not ts:
                continue
            conn.execute(
                "INSERT OR IGNORE INTO wise_ticks (ts, date, mid_rate, effective_rate, fee_hkd) "
                "VALUES (?, ?, ?, ?, ?)",
                (ts, date_str, _f(t.get("mid_rate")), _f(t.get("effective_rate")), _f(t.get("fee_hkd"))),
            )


def append_wise_tick(conn: sqlite3.Connection, tick: dict, snapshot_date: date) -> None:
    ts = tick.get("ts")
    if not ts:
        return
    with conn:
        conn.execute(
            "INSERT OR IGNORE INTO wise_ticks (ts, date, mid_rate, effective_rate, fee_hkd) "
            "VALUES (?, ?, ?, ?, ?)",
            (ts, snapshot_date.isoformat(),
             _f(tick.get("mid_rate")), _f(tick.get("effective_rate")), _f(tick.get("fee_hkd"))),
        )


def update_wise_high(conn: sqlite3.Connection, snapshot_date: date, high: dict) -> None:
    with conn:
        conn.execute(
            "UPDATE snapshots SET wise_high_effective=?, wise_high_mid=?, wise_high_ts=? WHERE date=?",
            (_f(high.get("effective_rate")), _f(high.get("mid_rate")), high.get("ts"),
             snapshot_date.isoformat()),
        )


def update_wise_live(conn: sqlite3.Connection, snapshot_date: date, wise: dict) -> None:
    with conn:
        conn.execute(
            """
            UPDATE snapshots SET
              wise_mid_rate=?, wise_effective_rate=?, wise_fee_hkd=?,
              wise_send_amount_hkd=?, wise_received_cad=?,
              wise_is_mid_market=?, wise_fetched_at=?,
              timestamp=?
            WHERE date=?
            """,
            (
                _f(wise.get("mid_rate")), _f(wise.get("effective_rate")), _f(wise.get("fee_hkd")),
                _f(wise.get("send_amount_hkd")), _f(wise.get("received_cad")),
                (1 if wise.get("is_mid_market") else 0) if wise.get("is_mid_market") is not None else None,
                wise.get("fetched_at"),
                datetime.utcnow().isoformat(),
                snapshot_date.isoformat(),
            ),
        )


def update_oil(conn: sqlite3.Connection, snapshot_date: date, oil: dict) -> None:
    wti = oil.get("WTI") or {}
    brent = oil.get("Brent") or {}
    with conn:
        conn.execute(
            """
            UPDATE snapshots SET
              wti_price=?, wti_prev_close=?, wti_change_pct=?, wti_as_of=?,
              brent_price=?, brent_prev_close=?, brent_change_pct=?, brent_as_of=?
            WHERE date=?
            """,
            (
                _f(wti.get("price")), _f(wti.get("prev_close")), _f(wti.get("change_pct")), wti.get("as_of"),
                _f(brent.get("price")), _f(brent.get("prev_close")), _f(brent.get("change_pct")), brent.get("as_of"),
                snapshot_date.isoformat(),
            ),
        )


# ----- read API: reconstruct dicts in legacy JSON shape -----

def _row_to_snapshot(row: sqlite3.Row, news_rows: list[sqlite3.Row], tick_rows: list[sqlite3.Row]) -> dict:
    rates: dict = {}
    if row["rates_date"] is not None:
        rates["date"] = row["rates_date"]
    if row["usd_cad"] is not None:
        rates["USD/CAD"] = row["usd_cad"]
    if row["hkd_cad"] is not None:
        rates["HKD/CAD"] = row["hkd_cad"]
    if row["cad_usd"] is not None:
        rates["CAD/USD"] = row["cad_usd"]
    if row["cad_hkd"] is not None:
        rates["CAD/HKD"] = row["cad_hkd"]

    oil: dict = {}
    if row["wti_price"] is not None or row["wti_as_of"] is not None:
        oil["WTI"] = {
            "price": row["wti_price"],
            "prev_close": row["wti_prev_close"],
            "change_pct": row["wti_change_pct"],
            "as_of": row["wti_as_of"],
        }
    if row["brent_price"] is not None or row["brent_as_of"] is not None:
        oil["Brent"] = {
            "price": row["brent_price"],
            "prev_close": row["brent_prev_close"],
            "change_pct": row["brent_change_pct"],
            "as_of": row["brent_as_of"],
        }

    wise: dict = {}
    wise_keys_present = any(
        row[k] is not None for k in (
            "wise_mid_rate", "wise_effective_rate", "wise_fee_hkd",
            "wise_send_amount_hkd", "wise_received_cad",
            "wise_is_mid_market", "wise_fetched_at",
        )
    )
    if wise_keys_present:
        wise = {
            "mid_rate": row["wise_mid_rate"],
            "effective_rate": row["wise_effective_rate"],
            "fee_hkd": row["wise_fee_hkd"],
            "send_amount_hkd": row["wise_send_amount_hkd"],
            "received_cad": row["wise_received_cad"],
            "is_mid_market": (
                bool(row["wise_is_mid_market"]) if row["wise_is_mid_market"] is not None else None
            ),
            "fetched_at": row["wise_fetched_at"],
        }

    news = [
        {
            "topic": n["topic"],
            "title": n["title"],
            "source": n["source"],
            "pub_date": n["pub_date"],
            "link": n["link"],
        }
        for n in news_rows
    ]

    snap: dict = {
        "timestamp": row["timestamp"],
        "rates": rates,
        "oil": oil,
        "wise": wise,
        "news": news,
        "windows": [],
    }
    if row["source"] is not None:
        snap["source"] = row["source"]
    if tick_rows:
        snap["wise_ticks"] = [
            {
                "ts": t["ts"],
                "mid_rate": t["mid_rate"],
                "effective_rate": t["effective_rate"],
                "fee_hkd": t["fee_hkd"],
            }
            for t in tick_rows
        ]
    if row["wise_high_effective"] is not None or row["wise_high_ts"] is not None:
        snap["wise_high"] = {
            "effective_rate": row["wise_high_effective"],
            "mid_rate": row["wise_high_mid"],
            "ts": row["wise_high_ts"],
        }
    return snap


def load_today_snapshot(conn: sqlite3.Connection, today: date) -> dict | None:
    date_str = today.isoformat()
    row = conn.execute("SELECT * FROM snapshots WHERE date=?", (date_str,)).fetchone()
    if row is None:
        return None
    news_rows = conn.execute(
        "SELECT topic, title, source, pub_date, link FROM news WHERE date=? ORDER BY position",
        (date_str,),
    ).fetchall()
    tick_rows = conn.execute(
        "SELECT ts, mid_rate, effective_rate, fee_hkd FROM wise_ticks WHERE date=? ORDER BY ts",
        (date_str,),
    ).fetchall()
    return _row_to_snapshot(row, news_rows, tick_rows)


def _load_all(conn: sqlite3.Connection) -> list[tuple[date, dict]]:
    rows = conn.execute("SELECT * FROM snapshots ORDER BY date ASC").fetchall()
    if not rows:
        return []
    news_by_date: dict[str, list] = {}
    for n in conn.execute(
        "SELECT date, topic, title, source, pub_date, link FROM news ORDER BY date, position"
    ).fetchall():
        news_by_date.setdefault(n["date"], []).append(n)
    ticks_by_date: dict[str, list] = {}
    for t in conn.execute(
        "SELECT date, ts, mid_rate, effective_rate, fee_hkd FROM wise_ticks ORDER BY date, ts"
    ).fetchall():
        ticks_by_date.setdefault(t["date"], []).append(t)

    out: list[tuple[date, dict]] = []
    for row in rows:
        d = datetime.strptime(row["date"], "%Y-%m-%d").date()
        snap = _row_to_snapshot(
            row,
            news_by_date.get(row["date"], []),
            ticks_by_date.get(row["date"], []),
        )
        out.append((d, snap))
    return out


def load_snapshots(conn: sqlite3.Connection) -> list[tuple[date, dict]]:
    return _load_all(conn)


def cad_hkd_series(snapshots) -> list[tuple[date, float]]:
    """Series of HKD/CAD (CAD per HKD), the value the user tracks for conversion timing."""
    out = []
    for d, data in snapshots:
        rates = data.get("rates") or {}
        v = rates.get("HKD/CAD")
        if v is None:
            continue
        try:
            out.append((d, float(v)))
        except (TypeError, ValueError):
            continue
    return out


def previous_snapshot(conn: sqlite3.Connection, today: date) -> dict | None:
    """Most recent snapshot strictly before `today`."""
    row = conn.execute(
        "SELECT * FROM snapshots WHERE date < ? ORDER BY date DESC LIMIT 1",
        (today.isoformat(),),
    ).fetchone()
    if row is None:
        return None
    news_rows = conn.execute(
        "SELECT topic, title, source, pub_date, link FROM news WHERE date=? ORDER BY position",
        (row["date"],),
    ).fetchall()
    tick_rows = conn.execute(
        "SELECT ts, mid_rate, effective_rate, fee_hkd FROM wise_ticks WHERE date=? ORDER BY ts",
        (row["date"],),
    ).fetchall()
    return _row_to_snapshot(row, news_rows, tick_rows)


# Higher HKD/CAD (CAD per HKD) is better: the user is buying CAD with HKD.
def window_stats(
    series: list[tuple[date, float]],
    today_value: float | None,
    today_date: date,
    days_list=(7, 30, 90, 365),
) -> list[dict]:
    out = []
    for n in days_list:
        cutoff = today_date - timedelta(days=n)
        window = [v for (d, v) in series if d >= cutoff]
        if today_value is not None and today_value not in window:
            window = window + [today_value]
        if not window:
            out.append(
                {
                    "days": n,
                    "available_days": 0,
                    "min": None,
                    "max": None,
                    "rank": None,
                }
            )
            continue
        wmin = min(window)
        wmax = max(window)
        if today_value is None:
            rank = None
        elif today_value == wmax:
            rank = "best"
        elif today_value == wmin:
            rank = "worst"
        else:
            rank = "median"
        out.append(
            {
                "days": n,
                "available_days": len(window),
                "min": wmin,
                "max": wmax,
                "rank": rank,
            }
        )
    return out
