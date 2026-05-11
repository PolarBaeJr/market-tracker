"""Quote sources. Each module exports fetch(symbols) -> dict[symbol, Quote].

A Quote is a dict with at least:
  price: float
  ts: ISO-8601 string (UTC)
optional:
  open, high, low, close (today's so far)
  volume
  currency (overrides instrument default if present)
"""

from . import coingecko, stooq, twelvedata, yfinance_src


REGISTRY = {
    "stooq": stooq,
    "coingecko": coingecko,
    "twelvedata": twelvedata,
    "yfinance": yfinance_src,
}


def fetch_for(source: str, symbols: list[str]) -> dict[str, dict]:
    mod = REGISTRY.get(source)
    if mod is None:
        raise ValueError(f"Unknown source: {source}")
    return mod.fetch(symbols)
