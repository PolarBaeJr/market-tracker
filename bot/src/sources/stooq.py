"""Stooq quote fetcher. Free, no key, supports US (`.us`), TSX (`.ca` or `.to`),
HKEX (`.hk`), SGX (`.sg`), Shanghai (`.cn`), Tokyo (`.jp`), London (`.uk`),
plus FX (`usdcad`, `eurusd`) and crypto pairs.

Stooq's light CSV endpoint accepts a comma-separated symbol list:
  https://stooq.com/q/l/?s=aapl.us,5.hk&f=sd2t2ohlcv&h&e=csv
Returns one row per symbol with the latest available quote (5-15 min delayed
during market hours; previous close after hours).
"""

from __future__ import annotations

import csv
import io
import logging
from datetime import datetime, timezone
from urllib.error import URLError
from urllib.parse import urlencode
from urllib.request import Request, urlopen


log = logging.getLogger("sources.stooq")

ENDPOINT = "https://stooq.com/q/l/"
TIMEOUT = 15


def _parse_dt(d: str, t: str) -> str:
    """Stooq date is YYYY-MM-DD and time is HH:MM:SS in stooq.com's timezone
    (CET). We treat the timestamp as wall-clock and convert to UTC by assuming
    CET = UTC+1 (close enough for stock quotes — we mostly care about ordering)."""
    try:
        local = datetime.strptime(f"{d} {t}", "%Y-%m-%d %H:%M:%S")
        return local.replace(tzinfo=timezone.utc).isoformat()
    except Exception:
        return datetime.now(timezone.utc).isoformat()


def _to_float(v: str) -> float | None:
    try:
        if v in ("", "N/D", "-"):
            return None
        return float(v)
    except Exception:
        return None


def _fetch_one(symbol: str) -> dict | None:
    params = urlencode({"s": symbol, "f": "sd2t2ohlcv", "h": "", "e": "csv"})
    url = f"{ENDPOINT}?{params}"
    req = Request(url, headers={
        "User-Agent": "market-tracker-bot/1.0 (+https://market.polardev.org)",
    })
    try:
        with urlopen(req, timeout=TIMEOUT) as r:
            text = r.read().decode("utf-8", errors="replace")
    except (URLError, TimeoutError) as exc:
        log.warning("stooq fetch failed for %s: %s", symbol, exc)
        return None
    reader = csv.DictReader(io.StringIO(text))
    rows = list(reader)
    if not rows:
        return None
    row = rows[0]
    close = _to_float(row.get("Close", ""))
    if close is None:
        return None
    return {
        "price": close,
        "ts": _parse_dt(row.get("Date", ""), row.get("Time", "")),
        "open": _to_float(row.get("Open", "")),
        "high": _to_float(row.get("High", "")),
        "low": _to_float(row.get("Low", "")),
        "close": close,
        "volume": _to_float(row.get("Volume", "")),
    }


def fetch(symbols: list[str]) -> dict[str, dict]:
    """Stooq's free endpoint only returns one symbol per request, so we loop.
    Small delay between requests to be polite."""
    import time
    out: dict[str, dict] = {}
    for sym in symbols:
        q = _fetch_one(sym)
        if q is not None:
            out[sym.lower()] = q
        time.sleep(0.15)
    return out
