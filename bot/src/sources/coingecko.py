"""CoinGecko crypto fetcher. Free, no key.

Symbols here are CoinGecko *ids* (e.g. "bitcoin", "ethereum", "solana"),
not ticker symbols. We always price in USD and store both USD and CAD where
CoinGecko returns it natively.
"""

from __future__ import annotations

import json
import logging
from datetime import datetime, timezone
from urllib.error import URLError
from urllib.parse import urlencode
from urllib.request import Request, urlopen


log = logging.getLogger("sources.coingecko")

ENDPOINT = "https://api.coingecko.com/api/v3/simple/price"
TIMEOUT = 15


def fetch(symbols: list[str]) -> dict[str, dict]:
    if not symbols:
        return {}
    params = urlencode({
        "ids": ",".join(symbols),
        "vs_currencies": "usd,cad",
        "include_24hr_change": "true",
        "include_last_updated_at": "true",
    })
    url = f"{ENDPOINT}?{params}"
    req = Request(url, headers={
        "User-Agent": "market-tracker-bot/1.0",
        "Accept": "application/json",
    })
    try:
        with urlopen(req, timeout=TIMEOUT) as r:
            data = json.loads(r.read().decode("utf-8"))
    except (URLError, TimeoutError, json.JSONDecodeError) as exc:
        log.warning("coingecko fetch failed: %s", exc)
        return {}

    out: dict[str, dict] = {}
    for sym, vals in (data or {}).items():
        usd = vals.get("usd")
        cad = vals.get("cad")
        if usd is None and cad is None:
            continue
        ts_unix = vals.get("last_updated_at")
        ts = (
            datetime.fromtimestamp(ts_unix, timezone.utc).isoformat()
            if isinstance(ts_unix, (int, float))
            else datetime.now(timezone.utc).isoformat()
        )
        # Native price for storage = USD (we keep CAD as a free-floating extra).
        out[sym] = {
            "price": float(usd) if usd is not None else float(cad),
            "ts": ts,
            "extras": {
                "price_usd": usd,
                "price_cad": cad,
                "change_24h_pct": vals.get("usd_24h_change"),
            },
        }
    return out
