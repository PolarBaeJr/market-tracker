"""Twelve Data quote fetcher (free tier: 800 requests/day, 8/min).

Single-symbol and comma-separated batch /quote calls both count as ONE
request, so we always batch — total daily usage stays at ~96 requests for
all tracked stocks combined.

Requires TWELVEDATA_API_KEY in the env. Returns an empty dict if the key
is unset so the detect pipeline gracefully falls back to Stooq.
"""

from __future__ import annotations

import json
import logging
import os
from datetime import datetime, timezone
from urllib.error import URLError
from urllib.parse import urlencode
from urllib.request import Request, urlopen


log = logging.getLogger("sources.twelvedata")

QUOTE_ENDPOINT = "https://api.twelvedata.com/quote"
SEARCH_ENDPOINT = "https://api.twelvedata.com/symbol_search"
TIMEOUT = 15


def _api_key() -> str:
    return os.environ.get("TWELVEDATA_API_KEY", "").strip()


def _to_float(v) -> float | None:
    if v in (None, "", "NA"):
        return None
    try:
        return float(v)
    except (TypeError, ValueError):
        return None


def _row_to_quote(row: dict) -> dict | None:
    price = _to_float(row.get("close") or row.get("price"))
    if price is None:
        return None
    ts_unix = row.get("timestamp")
    if isinstance(ts_unix, (int, float)):
        ts = datetime.fromtimestamp(int(ts_unix), timezone.utc).isoformat()
    elif row.get("datetime"):
        try:
            ts = datetime.strptime(row["datetime"], "%Y-%m-%d %H:%M:%S").replace(
                tzinfo=timezone.utc).isoformat()
        except ValueError:
            ts = datetime.now(timezone.utc).isoformat()
    else:
        ts = datetime.now(timezone.utc).isoformat()
    return {
        "price": price,
        "ts": ts,
        "open": _to_float(row.get("open")),
        "high": _to_float(row.get("high")),
        "low": _to_float(row.get("low")),
        "close": price,
        "volume": _to_float(row.get("volume")),
        "previous_close": _to_float(row.get("previous_close")),
        "currency": row.get("currency"),
    }


def fetch(symbols: list[str]) -> dict[str, dict]:
    """Batch fetch — one HTTP call regardless of how many symbols."""
    key = _api_key()
    if not symbols or not key:
        return {}
    params = urlencode({"symbol": ",".join(symbols), "apikey": key})
    url = f"{QUOTE_ENDPOINT}?{params}"
    req = Request(url, headers={
        "User-Agent": "market-tracker-bot/1.0",
        "Accept": "application/json",
    })
    try:
        with urlopen(req, timeout=TIMEOUT) as r:
            data = json.loads(r.read().decode("utf-8"))
    except (URLError, TimeoutError, json.JSONDecodeError) as exc:
        log.warning("twelvedata fetch failed: %s", exc)
        return {}
    out: dict[str, dict] = {}
    # Single-symbol responses are flat; multi-symbol responses are a dict
    # keyed by symbol.
    if isinstance(data, dict) and "symbol" in data:
        q = _row_to_quote(data)
        if q:
            out[data["symbol"]] = q
            out[data["symbol"].lower()] = q
        return out
    if isinstance(data, dict):
        for sym, row in data.items():
            if not isinstance(row, dict):
                continue
            if row.get("status") == "error":
                log.warning("twelvedata error for %s: %s", sym, row.get("message"))
                continue
            q = _row_to_quote(row)
            if q:
                out[sym] = q
                out[sym.lower()] = q
    return out


def search(query: str, max_results: int = 8) -> list[dict]:
    """Return Twelve Data symbol search hits — used for name → ticker
    resolution across global exchanges (TSX, Shenzhen, KRX, SGX, etc.)."""
    key = _api_key()
    if not query or not key:
        return []
    params = urlencode({"symbol": query, "apikey": key})
    url = f"{SEARCH_ENDPOINT}?{params}"
    req = Request(url, headers={
        "User-Agent": "market-tracker-bot/1.0",
        "Accept": "application/json",
    })
    try:
        with urlopen(req, timeout=TIMEOUT) as r:
            data = json.loads(r.read().decode("utf-8"))
    except (URLError, TimeoutError, json.JSONDecodeError) as exc:
        log.warning("twelvedata search failed: %s", exc)
        return []
    hits = (data or {}).get("data") or []
    out = []
    for h in hits[:max_results]:
        sym = h.get("symbol")
        if not sym:
            continue
        out.append({
            "symbol": sym,
            "name": h.get("instrument_name") or sym,
            "exchange": h.get("exchange"),
            "currency": h.get("currency"),
            "type": h.get("instrument_type"),
            "country": h.get("country"),
        })
    return out


def configured() -> bool:
    return bool(_api_key())
