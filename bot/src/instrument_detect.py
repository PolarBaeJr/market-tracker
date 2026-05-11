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

from sources import coingecko, stooq, twelvedata, yahoo_search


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


def _candidate(source: str, symbol: str, kind: str, currency: str | None,
               display: str, exchange: str | None = None) -> dict:
    return {
        "source": source,
        "symbol": symbol,
        "kind": kind,
        "currency": currency,
        "display_name": display,
        "exchange": exchange,
        "id": f"{source}:{symbol}",
    }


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


def detect_candidates(query: str, max_results: int = 5) -> list[dict]:
    """Return ranked candidate instruments matching `query`.

    Order: direct symbol probes first (cheapest, most confident), then
    name-resolution via Yahoo search translated to Stooq, then CoinGecko
    fuzzy hits. Caller dedupes by `id`."""
    q = (query or "").strip()
    if not q:
        return []
    qlower = q.lower()
    results: list[dict] = []
    seen: set[str] = set()

    def add(cand: dict | None) -> None:
        if cand is None:
            return
        if cand["id"] in seen:
            return
        seen.add(cand["id"])
        results.append(cand)

    # 1. ^index -> Stooq (yfinance support for ^-prefix is inconsistent;
    #    Stooq returns clean intraday for the indices that matter).
    if qlower.startswith("^") and _try_stooq(qlower):
        add(_candidate("stooq", qlower, "index", "USD", q.upper(), "index"))

    # 2. Crypto strong match for bare queries — keeps BTC/ETH/SOL etc.
    #    out of the stock-ticker fallback below.
    if "." not in qlower and not qlower.startswith("^"):
        hit = _coingecko_strong_match(q)
        if hit and hit.get("id"):
            add(_candidate("coingecko", hit["id"], "crypto", "USD",
                           hit.get("name") or q.title(), "crypto"))

    # 3. Yahoo search → yfinance is the primary stock source. Covers every
    #    exchange Yahoo does (US/HK/Shenzhen/TSX/KRX/SGX/EU/...) at
    #    15-min delay for free.
    yahoo_hits = yahoo_search.search(q, max_results=max_results)
    yf_ccy = {"HK": "HKD", "SZ": "CNY", "SS": "CNY", "T": "JPY",
              "KS": "KRW", "KQ": "KRW", "SI": "SGD", "TO": "CAD",
              "V": "CAD", "AX": "AUD", "L": "GBP", "DE": "EUR",
              "PA": "EUR", "AS": "EUR", "MI": "EUR", "MC": "EUR",
              "SW": "CHF", "TW": "TWD", "BK": "THB", "JK": "IDR",
              "MX": "MXN", "TA": "ILS", "JO": "ZAR"}
    quote_kind = {"EQUITY": "stock", "ETF": "etf", "INDEX": "index",
                  "MUTUALFUND": "fund"}
    for hit in yahoo_hits:
        if hit.get("quote_type") == "CRYPTOCURRENCY":
            continue
        sym = hit["symbol"]
        # Currency: derive from Yahoo's suffix; default to USD for bare US tickers.
        suffix = sym.rpartition(".")[2].upper() if "." in sym else ""
        ccy = yf_ccy.get(suffix, "USD")
        kind = quote_kind.get((hit.get("quote_type") or "").upper(), "stock")
        add(_candidate("yfinance", sym, kind, ccy,
                       hit.get("name") or sym,
                       hit.get("exch_disp") or hit.get("exchange")))
        if len(results) >= max_results:
            break

    # 4. Stooq as a last-resort fallback — explicit suffix or US ticker
    #    still gets routed here so we don't return zero candidates when
    #    Yahoo search drops the ball.
    if len(results) < max_results:
        for suf, ccy in _SUFFIX_TO_CURRENCY.items():
            if qlower.endswith(suf) and _try_stooq(qlower):
                add(_candidate("stooq", qlower, "stock", ccy, q.upper(),
                               suf.lstrip(".").upper()))
                break
    if (len(results) < max_results
            and qlower.replace("-", "").replace(".", "").isalnum()
            and len(qlower) <= 6):
        candidate = qlower if "." in qlower else f"{qlower}.us"
        if _try_stooq(candidate):
            add(_candidate("stooq", candidate, "stock", "USD",
                           q.upper(), "US"))

    # 5. Twelve Data — kept as an opt-in alternative for users who set up
    #    a paid plan. Surfaces additional candidates beyond Yahoo's hits.
    if twelvedata.configured() and len(results) < max_results:
        td_hits = twelvedata.search(q, max_results=max_results)
        for hit in td_hits:
            sym = hit["symbol"]
            kind_map = {"Common Stock": "stock", "ETF": "etf",
                        "Index": "index", "Bond": "bond"}
            inst_kind = kind_map.get(hit.get("type") or "", "stock")
            exch = hit.get("exchange") or ""
            add(_candidate("twelvedata", sym, inst_kind, hit.get("currency"),
                           hit.get("name") or sym, exch))
            if len(results) >= max_results:
                break

    # 6. CoinGecko fuzzy hits (any match) for crypto-by-name fallback.
    if len(results) < max_results:
        h = coingecko.search(q)
        if h and h.get("id"):
            add(_candidate("coingecko", h["id"], "crypto", "USD",
                           h.get("name") or q.title(), "crypto"))

    return results[:max_results]


def detect(query: str) -> dict | None:
    """Backwards-compatible single-result wrapper. Returns the top candidate
    or None — used when the caller can't show a picker (e.g. CLI)."""
    cands = detect_candidates(query, max_results=1)
    return cands[0] if cands else None
