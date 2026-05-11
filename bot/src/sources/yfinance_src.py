"""yfinance-backed quote fetcher. Wraps the unofficial Yahoo Finance API
(handles the crumb/cookie dance) so we get free 15-min-delayed quotes for
global exchanges Stooq/Twelve Data won't cover for free — Shenzhen, TSX,
KRX, SGX, ASX, EU markets, etc.

Symbols use Yahoo's native suffix scheme:
  AAPL              US
  0700.HK           HKEX (zero-padded to 4 digits)
  300750.SZ         Shenzhen
  600519.SS         Shanghai
  7203.T            Tokyo
  005930.KS         KRX
  D05.SI            SGX
  SHOP.TO           TSX
  CATL.L            LSE
"""

from __future__ import annotations

import logging
import time
from datetime import datetime, timezone


log = logging.getLogger("sources.yfinance")

try:
    import yfinance as _yf  # type: ignore
except Exception as exc:  # pragma: no cover
    _yf = None
    log.warning("yfinance import failed: %s", exc)


def configured() -> bool:
    return _yf is not None


def _quote_for(sym: str) -> dict | None:
    if _yf is None:
        return None
    try:
        t = _yf.Ticker(sym)
        info = t.fast_info
        price = info.last_price
        if price is None:
            return None
        return {
            "price": float(price),
            "ts": datetime.now(timezone.utc).isoformat(),
            "open": _maybe(getattr(info, "open", None)),
            "high": _maybe(getattr(info, "day_high", None)),
            "low": _maybe(getattr(info, "day_low", None)),
            "close": float(price),
            "volume": _maybe(getattr(info, "last_volume", None)),
            "previous_close": _maybe(getattr(info, "previous_close", None)),
            "currency": getattr(info, "currency", None),
        }
    except Exception as exc:
        log.debug("yfinance %s failed: %s", sym, exc)
        return None


def _maybe(v):
    try:
        return float(v) if v is not None else None
    except (TypeError, ValueError):
        return None


def fetch(symbols: list[str]) -> dict[str, dict]:
    """One Ticker per symbol. fast_info batches the relevant Yahoo calls
    internally; we add a tiny pause between symbols to stay polite under
    Yahoo's per-IP throttle (~2k req/hr is generous for our load)."""
    if not symbols or _yf is None:
        return {}
    out: dict[str, dict] = {}
    for sym in symbols:
        q = _quote_for(sym)
        if q is not None:
            out[sym] = q
            out[sym.lower()] = q
        time.sleep(0.1)
    return out
