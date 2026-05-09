#!/usr/bin/env python3
"""
Daily FX and oil monitor.
Tracks CAD/USD, CAD/HKD, WTI, Brent, plus relevant news headlines.
Designed for cron deployment on a Raspberry Pi. Stdlib only.
"""

import argparse
import json
import logging
import sys
import xml.etree.ElementTree as ET
from datetime import date, datetime, timezone
from pathlib import Path
from urllib.error import URLError
from urllib.parse import quote
from urllib.request import Request, urlopen

import snapshot_store

# ----- Configuration -----
LOG_DIR = Path.home() / "fx_monitor"
LOG_DIR.mkdir(parents=True, exist_ok=True)
SNAPSHOTS_DIR = LOG_DIR / "snapshots"
SNAPSHOTS_DIR.mkdir(parents=True, exist_ok=True)

# Optional: paste a Discord webhook URL to receive daily reports in Discord
DISCORD_WEBHOOK = ""

# News topics to scrape (Google News RSS queries)
NEWS_QUERIES = [
    "USD CAD forecast",
    "Canadian dollar oil",
    "Iran oil Strait Hormuz",
    "Bank of Canada rate decision",
    "Federal Reserve rate cut",
    "USMCA trade Canada",
]

WISE_SEND_AMOUNT_HKD = 10000

# ----- Setup logging -----
LOG_FILE = LOG_DIR / "fx_check.log"
logging.basicConfig(
    level=logging.INFO,
    format="%(asctime)s [%(levelname)s] %(message)s",
    handlers=[
        logging.FileHandler(LOG_FILE),
        logging.StreamHandler(sys.stdout),
    ],
)
log = logging.getLogger("fx_check")


def fetch(url: str, timeout: int = 15) -> bytes | None:
    """GET with browser-like user-agent. Returns raw bytes or None on failure."""
    try:
        req = Request(
            url,
            headers={
                "User-Agent": (
                    "Mozilla/5.0 (X11; Linux aarch64) "
                    "AppleWebKit/537.36 (KHTML, like Gecko) "
                    "Chrome/120.0 Safari/537.36"
                )
            },
        )
        with urlopen(req, timeout=timeout) as resp:
            return resp.read()
    except (URLError, TimeoutError) as exc:
        log.warning("Fetch failed for %s: %s", url, exc)
        return None


def fetch_json(url: str) -> dict | list | None:
    raw = fetch(url)
    if raw is None:
        return None
    try:
        return json.loads(raw.decode("utf-8"))
    except (json.JSONDecodeError, UnicodeDecodeError) as exc:
        log.warning("JSON decode failed for %s: %s", url, exc)
        return None


# ----- Data sources -----
def get_fx_rates() -> dict:
    """Bank of Canada Valet API. Authoritative daily noon rates."""
    url = (
        "https://www.bankofcanada.ca/valet/observations/"
        "FXUSDCAD,FXHKDCAD/json?recent=1"
    )
    data = fetch_json(url)
    rates = {}
    try:
        obs = data["observations"][0]
        rates["date"] = obs["d"]
        usd_cad = float(obs["FXUSDCAD"]["v"])
        hkd_cad = float(obs["FXHKDCAD"]["v"])
        rates["USD/CAD"] = usd_cad
        rates["HKD/CAD"] = hkd_cad
        rates["CAD/USD"] = 1.0 / usd_cad
        rates["CAD/HKD"] = 1.0 / hkd_cad
    except (KeyError, TypeError, ValueError, IndexError) as exc:
        log.warning("Could not parse BoC rates: %s", exc)
    return rates


def get_oil_prices() -> dict:
    """Yahoo Finance public chart API. WTI = CL=F, Brent = BZ=F."""
    out = {}
    for name, symbol in (("WTI", "CL=F"), ("Brent", "BZ=F")):
        url = (
            f"https://query1.finance.yahoo.com/v8/finance/chart/{symbol}"
            "?interval=1d&range=5d"
        )
        data = fetch_json(url)
        if not data:
            continue
        try:
            result = data["chart"]["result"][0]
            meta = result["meta"]
            price = float(meta["regularMarketPrice"])
            # Use the actual previous trading day's close from the closes array
            closes = result["indicators"]["quote"][0]["close"]
            valid_closes = [c for c in closes if c is not None]
            if len(valid_closes) >= 2:
                prev_day = float(valid_closes[-2])
            else:
                prev_day = float(meta["chartPreviousClose"])
            out[name] = {
                "price": round(price, 2),
                "prev_close": round(prev_day, 2),
                "change_pct": round((price - prev_day) / prev_day * 100, 2),
            }
        except (KeyError, TypeError, ValueError, IndexError) as exc:
            log.warning("Could not parse %s data: %s", name, exc)
    return out


def get_wise_quote(send_amount: int = WISE_SEND_AMOUNT_HKD) -> dict:
    """Wise comparisons API for HKD->CAD. Falls back to /rates/live on parse failure."""
    fetched_at = datetime.now(timezone.utc).isoformat()
    url = (
        "https://wise.com/gateway/v3/comparisons"
        f"?sourceCurrency=HKD&targetCurrency=CAD&sendAmount={send_amount}"
    )
    data = fetch_json(url)
    if isinstance(data, dict):
        try:
            providers = data.get("providers") or []
            wise_entry = None
            for p in providers:
                if p.get("alias") == "wise" or p.get("name") == "Wise":
                    wise_entry = p
                    break
            if wise_entry is None:
                raise ValueError("no Wise provider in comparisons response")
            quotes = wise_entry.get("quotes") or []
            if not quotes:
                raise ValueError("no quotes in Wise provider entry")
            bank_quotes = [
                q for q in quotes
                if str(q.get("paymentMethod", "")).upper() == "BANK_TRANSFER"
            ]
            if bank_quotes:
                quote = min(bank_quotes, key=lambda q: q.get("fee", float("inf")))
            else:
                quote = quotes[0]
            rate = float(quote["rate"])
            fee = float(quote["fee"])
            received = float(quote["receivedAmount"])
            source_amount = float(quote.get("sourceAmount", send_amount))
            is_mid = bool(
                quote.get(
                    "isConsideredMidMarketRate",
                    quote.get("markup") == 0 or quote.get("markup") == 0.0,
                )
            )
            effective_rate = received / send_amount if send_amount else None
            return {
                "mid_rate": rate,
                "fee_hkd": fee,
                "send_amount_hkd": send_amount,
                "received_cad": received,
                "effective_rate": effective_rate,
                "is_mid_market": is_mid,
                "fetched_at": fetched_at,
            }
        except (KeyError, TypeError, ValueError) as exc:
            log.warning("Could not parse Wise comparisons: %s", exc)

    # Fallback to live mid-market rate
    fb = fetch_json("https://wise.com/rates/live?source=HKD&target=CAD")
    if isinstance(fb, dict):
        try:
            return {
                "mid_rate": float(fb["value"]),
                "fee_hkd": None,
                "send_amount_hkd": send_amount,
                "received_cad": None,
                "effective_rate": None,
                "is_mid_market": True,
                "fetched_at": fetched_at,
            }
        except (KeyError, TypeError, ValueError) as exc:
            log.warning("Could not parse Wise live rate: %s", exc)
    return {}


def get_news(max_per_query: int = 2) -> list:
    """Top headlines from Google News RSS for each topic."""
    headlines = []
    seen_titles = set()
    for query in NEWS_QUERIES:
        url = (
            f"https://news.google.com/rss/search?q={quote(query)}"
            "&hl=en&gl=CA&ceid=CA:en"
        )
        raw = fetch(url)
        if not raw:
            continue
        try:
            root = ET.fromstring(raw)
        except ET.ParseError as exc:
            log.warning("RSS parse failed for %r: %s", query, exc)
            continue
        items = root.findall(".//item")[:max_per_query]
        for item in items:
            title = (item.findtext("title") or "").strip()
            if not title or title in seen_titles:
                continue
            seen_titles.add(title)
            source_el = item.find("{http://news.google.com/}source")
            headlines.append(
                {
                    "topic": query,
                    "title": title,
                    "source": (source_el.text if source_el is not None else ""),
                    "pub_date": (item.findtext("pubDate") or "").strip(),
                    "link": (item.findtext("link") or "").strip(),
                }
            )
    return headlines


# ----- Trend comparison -----
def previous_snapshot() -> dict | None:
    """Most recent snapshot from a prior day, for delta tracking."""
    return snapshot_store.previous_snapshot(SNAPSHOTS_DIR, date.today())


def _windows_prose(windows: list[dict]) -> str:
    """One or two sentences describing today's HKD/CAD rank across windows."""
    if not windows:
        return "Rolling-window context unavailable."
    by_rank: dict[str, list[int]] = {"best": [], "worst": [], "median": []}
    sparse = []
    for w in windows:
        n = w["days"]
        rank = w.get("rank")
        if rank is None:
            sparse.append((n, w.get("available_days", 0)))
            continue
        if w.get("available_days", 0) < n:
            sparse.append((n, w["available_days"]))
            continue
        by_rank.setdefault(rank, []).append(n)

    parts = []
    for label, days in (("best", by_rank["best"]),
                        ("worst", by_rank["worst"]),
                        ("median", by_rank["median"])):
        if not days:
            continue
        days_str = " and ".join(str(d) for d in days) if len(days) <= 2 \
            else ", ".join(str(d) for d in days[:-1]) + f", and {days[-1]}"
        parts.append(f"{label} in the last {days_str} days")

    sentence1 = ""
    if parts:
        sentence1 = "Today's HKD/CAD is " + ", ".join(parts) + "."

    sentence2 = ""
    if sparse:
        bits = [
            f"{n}-day window has only {k} day{'s' if k != 1 else ''} of history"
            for n, k in sparse
        ]
        sentence2 = " The " + "; the ".join(bits) + "."

    out = (sentence1 + sentence2).strip()
    return out or "Rolling-window context unavailable."


def _wise_prose(wise: dict) -> str:
    if not wise:
        return "Wise quote unavailable today."
    mid = wise.get("mid_rate")
    eff = wise.get("effective_rate")
    fee = wise.get("fee_hkd")
    received = wise.get("received_cad")
    send = wise.get("send_amount_hkd") or WISE_SEND_AMOUNT_HKD
    if eff is not None and fee is not None and received is not None:
        return (
            f"Wise mid-market is {mid:.5f} HKD/CAD. A {send} HKD transfer would "
            f"cost {fee:.2f} HKD in fees and arrive as {received:.2f} CAD, "
            f"an effective rate of {eff:.5f}."
        )
    if mid is not None:
        return f"Wise mid-market is {mid:.5f} HKD/CAD; fee data unavailable."
    return "Wise quote unavailable today."


def format_report(
    rates: dict,
    oil: dict,
    news: list,
    prev: dict | None,
    wise: dict | None = None,
    windows: list[dict] | None = None,
    max_chars: int | None = None,
) -> str:
    def build(news_count: int) -> str:
        now = datetime.now().strftime("%Y-%m-%d %H:%M %Z").strip()
        lines = [
            f"FX & Oil Daily Report  {now}",
            "=" * 60,
            "",
            "Exchange Rates (Bank of Canada):",
        ]
        if rates:
            lines.append(f"  As of: {rates.get('date', 'unknown')}")
            if "USD/CAD" in rates:
                delta = ""
                if prev and prev.get("rates", {}).get("USD/CAD"):
                    d = rates["USD/CAD"] - prev["rates"]["USD/CAD"]
                    delta = f"  ({d:+.4f} vs prior)"
                lines.append(f"  USD/CAD: {rates['USD/CAD']:.4f}{delta}")
            if "CAD/HKD" in rates:
                delta = ""
                if prev and prev.get("rates", {}).get("CAD/HKD"):
                    d = rates["CAD/HKD"] - prev["rates"]["CAD/HKD"]
                    delta = f"  ({d:+.4f} vs prior)"
                lines.append(f"  CAD/HKD: {rates['CAD/HKD']:.4f}{delta}")
            if "HKD/CAD" in rates:
                lines.append(
                    f"  HKD/CAD: {rates['HKD/CAD']:.5f}  "
                    f"(1 HKD = {rates['HKD/CAD']:.5f} CAD)"
                )
        else:
            lines.append("  (unavailable)")
        lines.append("")

        lines.append("Wise live quote:")
        lines.append("  " + _wise_prose(wise or {}))
        lines.append("")

        lines.append("Rolling-window context:")
        lines.append("  " + _windows_prose(windows or []))
        lines.append("")

        lines.append("Oil Prices (Yahoo Finance):")
        if oil:
            for name, info in oil.items():
                arrow = "+" if info["change_pct"] >= 0 else ""
                lines.append(
                    f"  {name}: ${info['price']:.2f}  "
                    f"({arrow}{info['change_pct']:.2f}% vs prev close)"
                )
        else:
            lines.append("  (unavailable)")
        lines.append("")

        lines.append("Recent Headlines:")
        if news and news_count > 0:
            for h in news[:news_count]:
                src = f"[{h['source']}] " if h["source"] else ""
                lines.append(f"  {src}{h['title']}")
        elif news_count == 0:
            lines.append("  (omitted to fit message limit)")
        else:
            lines.append("  (no headlines)")

        return "\n".join(lines)

    if max_chars is None:
        return build(12)

    for count in (len(news) if news else 0, 12, 8, 4, 0):
        report = build(count)
        if len(report) <= max_chars:
            return report
    return build(0)


def post_to_discord(report: str, webhook: str) -> None:
    if not webhook:
        return
    body = report[:1900]
    payload = json.dumps({"content": f"```\n{body}\n```"}).encode("utf-8")
    try:
        req = Request(
            webhook,
            data=payload,
            headers={"Content-Type": "application/json"},
            method="POST",
        )
        with urlopen(req, timeout=10) as resp:
            if resp.status >= 300:
                log.warning("Discord webhook status: %s", resp.status)
    except (URLError, TimeoutError) as exc:
        log.warning("Discord post failed: %s", exc)


def _today_snapshot_path() -> Path:
    today = datetime.now().strftime("%Y%m%d")
    return SNAPSHOTS_DIR / f"snapshot_{today}.json"


def _load_today_snapshot() -> dict | None:
    p = _today_snapshot_path()
    if not p.exists():
        return None
    try:
        return json.loads(p.read_text())
    except (OSError, json.JSONDecodeError):
        return None


def _quote_prose(amount_hkd: float, rates: dict, wise: dict, windows: list[dict]) -> str:
    parts = []
    hkd_cad = rates.get("HKD/CAD") if rates else None
    rank_phrase = ""
    if windows:
        for w in windows:
            if w.get("rank") == "best" and w.get("available_days", 0) >= w["days"]:
                rank_phrase = f", best in {w['days']} days"
                break
    if hkd_cad:
        cad_amount = amount_hkd * hkd_cad
        parts.append(
            f"{amount_hkd:g} HKD = {cad_amount:.2f} CAD at today's BoC "
            f"HKD/CAD of {hkd_cad:.5f}{rank_phrase}."
        )
    else:
        parts.append(f"BoC HKD/CAD unavailable for {amount_hkd:g} HKD.")

    if wise:
        eff = wise.get("effective_rate")
        mid = wise.get("mid_rate")
        if eff is not None:
            parts.append(
                f"Wise's effective rate of {eff:.5f} would deliver "
                f"{amount_hkd * eff:.2f} CAD after fees."
            )
        elif mid is not None:
            parts.append(
                f"Wise mid-market is {mid:.5f}; fee data unavailable so an "
                f"effective rate cannot be computed."
            )
        else:
            parts.append("Wise quote unavailable.")
    else:
        parts.append("Wise quote unavailable.")
    return " ".join(parts)


def _run_quote(amount_hkd: float) -> int:
    today_snap = _load_today_snapshot()
    if today_snap:
        rates = today_snap.get("rates") or {}
        wise = today_snap.get("wise") or {}
        windows = today_snap.get("windows") or []
    else:
        rates = get_fx_rates()
        wise = get_wise_quote()
        series = snapshot_store.cad_hkd_series(
            snapshot_store.load_snapshots(SNAPSHOTS_DIR)
        )
        today_value = rates.get("HKD/CAD")
        windows = snapshot_store.window_stats(series, today_value, date.today())
    print(_quote_prose(amount_hkd, rates, wise, windows))
    return 0


def main(argv: list[str] | None = None) -> int:
    parser = argparse.ArgumentParser(description="Daily FX and oil monitor.")
    parser.add_argument(
        "--quote",
        type=float,
        metavar="AMOUNT",
        help="Print BoC and Wise-effective CAD conversion for AMOUNT HKD and exit.",
    )
    args = parser.parse_args(argv)

    if args.quote is not None:
        return _run_quote(args.quote)

    log.info("Starting daily FX and oil check")
    rates = get_fx_rates()
    oil = get_oil_prices()
    news = get_news()
    wise = get_wise_quote()

    if not rates and not oil:
        log.error("All data sources failed. Aborting.")
        return 1

    today_date = date.today()
    series = snapshot_store.cad_hkd_series(
        snapshot_store.load_snapshots(SNAPSHOTS_DIR)
    )
    today_value = rates.get("HKD/CAD") if rates else None
    windows = snapshot_store.window_stats(series, today_value, today_date)

    prev = previous_snapshot()
    report = format_report(rates, oil, news, prev, wise=wise, windows=windows)
    log.info("Report:\n%s", report)

    snapshot = {
        "timestamp": datetime.now(timezone.utc).isoformat(),
        "rates": rates,
        "oil": oil,
        "news": news,
        "wise": wise,
        "windows": windows,
    }
    snapshot_file = _today_snapshot_path()
    snapshot_file.write_text(json.dumps(snapshot, indent=2))
    log.info("Saved snapshot to %s", snapshot_file)

    if DISCORD_WEBHOOK:
        discord_report = format_report(
            rates, oil, news, prev, wise=wise, windows=windows, max_chars=1900
        )
        post_to_discord(discord_report, DISCORD_WEBHOOK)

    log.info("Done.")
    return 0


if __name__ == "__main__":
    sys.exit(main())
