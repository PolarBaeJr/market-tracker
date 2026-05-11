"""Yahoo Finance's search endpoint — used purely for name → ticker
resolution, never for price data (their chart endpoint rate-limits Pi-class
IPs; the search one does not).

We translate Yahoo's exchange suffix into Stooq's so we can hand the
resolved ticker off to our normal Stooq fetcher.
"""

from __future__ import annotations

import json
import logging
from urllib.error import URLError
from urllib.parse import urlencode
from urllib.request import Request, urlopen


log = logging.getLogger("sources.yahoo_search")

ENDPOINT = "https://query2.finance.yahoo.com/v1/finance/search"
TIMEOUT = 15


# Yahoo's exchange suffix → (Stooq suffix, native currency). None means
# Stooq's free feed does not cover that exchange.
SUFFIX_MAP: dict[str, tuple[str | None, str]] = {
    "":    (".us", "USD"),
    "HK":  (".hk", "HKD"),
    "T":   (".jp", "JPY"),
    "SS":  (".cn", "CNY"),
    "SZ":  (None,  "CNY"),   # Shenzhen — not on free Stooq
    "L":   (".uk", "GBP"),
    "DE":  (".de", "EUR"),
    "PA":  (".fr", "EUR"),
    "AS":  (".nl", "EUR"),
    "MI":  (".it", "EUR"),
    "MC":  (".es", "EUR"),
    "SW":  (".sw", "CHF"),
    "TO":  (None,  "CAD"),   # TSX — N/D on free Stooq
    "V":   (None,  "CAD"),
    "NE":  (None,  "CAD"),
    "KS":  (None,  "KRW"),
    "KQ":  (None,  "KRW"),
    "SI":  (None,  "SGD"),
    "TW":  (None,  "TWD"),
    "BK":  (None,  "THB"),
    "JK":  (None,  "IDR"),
    "AX":  (None,  "AUD"),
    "MX":  (None,  "MXN"),
}


def search(query: str, max_results: int = 6) -> list[dict]:
    """Return up to `max_results` Yahoo search hits."""
    if not query:
        return []
    url = f"{ENDPOINT}?{urlencode({'q': query})}"
    req = Request(url, headers={
        "User-Agent": "Mozilla/5.0 market-tracker-bot/1.0",
        "Accept": "application/json",
    })
    try:
        with urlopen(req, timeout=TIMEOUT) as r:
            data = json.loads(r.read().decode("utf-8"))
    except (URLError, TimeoutError, json.JSONDecodeError) as exc:
        log.warning("yahoo search failed: %s", exc)
        return []
    out: list[dict] = []
    for q in (data.get("quotes") or [])[:max_results]:
        sym = q.get("symbol")
        if not sym:
            continue
        out.append({
            "symbol": sym,
            "name": q.get("longname") or q.get("shortname") or sym,
            "exchange": q.get("exchange"),
            "exch_disp": q.get("exchDisp"),
            "quote_type": q.get("quoteType"),
        })
    return out


def map_to_stooq(yahoo_symbol: str) -> tuple[str, str] | None:
    """Convert a Yahoo ticker to Stooq's format. Returns
    (stooq_symbol, currency_hint) or None when Stooq's free feed
    doesn't cover the exchange."""
    if not yahoo_symbol:
        return None
    base, _, suf = yahoo_symbol.rpartition(".") if "." in yahoo_symbol else (yahoo_symbol, "", "")
    if "." not in yahoo_symbol:
        base, suf = yahoo_symbol, ""
    mapping = SUFFIX_MAP.get(suf.upper())
    if mapping is None:
        return None
    stooq_suffix, ccy = mapping
    if stooq_suffix is None:
        return None
    # Stooq's HK feed drops leading zeros from 4-digit tickers.
    if stooq_suffix == ".hk":
        base = base.lstrip("0") or base
    return base.lower() + stooq_suffix, ccy
