"""Auto-detect the right source/kind/currency for a user-supplied symbol.

Strategy:
1. Inspect the symbol's syntax (suffix, leading ^, etc.) to *guess* a
   source candidate.
2. Probe that source for a live quote — if it returns a price, we trust
   the guess. Otherwise fall back to the next candidate.
3. For crypto we hit CoinGecko's /search endpoint by name as the fallback.

The user can type any of:
  AAPL                 -> stooq:aapl.us  USD stock
  AAPL.US              -> stooq:aapl.us  USD stock
  5.HK                 -> stooq:5.hk     HKD stock
  ^SPX / SPX           -> stooq:^spx     USD index
  bitcoin / BTC / btc  -> coingecko:bitcoin USD crypto
"""

from __future__ import annotations

import logging

from sources import coingecko, stooq


log = logging.getLogger("instrument_detect")


_SUFFIX_TO_CURRENCY = {
    ".us": "USD", ".hk": "HKD", ".jp": "JPY", ".cn": "CNY",
    ".uk": "GBP", ".de": "EUR", ".fr": "EUR", ".pl": "PLN",
    ".au": "AUD", ".sw": "CHF",
}


def _try_stooq(symbol: str) -> dict | None:
    quote = stooq.fetch([symbol])
    q = quote.get(symbol.lower())
    return q if q else None


def _coingecko_strong_match(query: str) -> dict | None:
    """Return a CoinGecko hit only if the query exactly matches the top
    result's id, ticker, or name (case-insensitive). This avoids hijacking
    stock tickers like AAPL that CoinGecko's search may return as fuzzy hits."""
    qlower = query.lower()
    hit = coingecko.search(query)
    if not hit:
        return None
    fields = [(hit.get(k) or "").lower() for k in ("id", "symbol", "name")]
    if qlower in fields:
        return hit
    return None


def detect(query: str) -> dict | None:
    """Return {source, symbol, kind, currency, display_name} or None."""
    q = (query or "").strip()
    if not q:
        return None
    qlower = q.lower()

    # 1. Indices: ^something -> Stooq
    if qlower.startswith("^"):
        if _try_stooq(qlower):
            return {"source": "stooq", "symbol": qlower, "kind": "index",
                    "currency": "USD", "display_name": q.upper()}

    # 2. Explicit exchange suffix -> Stooq
    for suf, ccy in _SUFFIX_TO_CURRENCY.items():
        if qlower.endswith(suf):
            if _try_stooq(qlower):
                return {"source": "stooq", "symbol": qlower, "kind": "stock",
                        "currency": ccy, "display_name": q.upper()}

    # 3. Bare tickers/names: check crypto first via a strong match.
    #    Crypto tickers (BTC, ETH, SOL) collide with US stock symbols in
    #    Stooq's namespace, and the user almost always means the crypto.
    #    We trust CoinGecko's search hit without a follow-up fetch — calling
    #    /price here too eats double our 30 req/min free tier budget.
    if "." not in qlower and not qlower.startswith("^"):
        hit = _coingecko_strong_match(q)
        if hit and hit.get("id"):
            return {"source": "coingecko", "symbol": hit["id"], "kind": "crypto",
                    "currency": "USD",
                    "display_name": hit.get("name") or q.title()}

    # 4. Bare ticker -> try Stooq as US stock.
    if qlower.replace("-", "").replace(".", "").isalnum() and len(qlower) <= 6:
        candidate = qlower if "." in qlower else f"{qlower}.us"
        if _try_stooq(candidate):
            return {"source": "stooq", "symbol": candidate, "kind": "stock",
                    "currency": "USD", "display_name": q.upper()}

    # 5. Last resort: any CoinGecko hit (fuzzy), then Stooq verbatim.
    hit = coingecko.search(q)
    if hit and hit.get("id"):
        return {"source": "coingecko", "symbol": hit["id"], "kind": "crypto",
                "currency": "USD", "display_name": hit.get("name") or q.title()}
    if _try_stooq(qlower):
        return {"source": "stooq", "symbol": qlower, "kind": "stock",
                "currency": None, "display_name": q.upper()}

    return None
