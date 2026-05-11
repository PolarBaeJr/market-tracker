#!/usr/bin/env python3
"""
Daily FX and oil monitor.
Tracks CAD/USD, CAD/HKD, WTI, Brent, plus relevant news headlines.
Designed for cron deployment on a Raspberry Pi. Stdlib only.
"""

import argparse
import json
import logging
import os
import sys
import xml.etree.ElementTree as ET
from datetime import date, datetime, timezone
from pathlib import Path
from urllib.error import URLError
from urllib.parse import quote
from urllib.request import Request, urlopen

import alerts
import discord_helpers
import snapshot_store

# ----- Configuration -----
LOG_DIR = Path.home() / "fx_monitor"
LOG_DIR.mkdir(parents=True, exist_ok=True)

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
    """FRED daily series. WTI = DCOILWTICO, Brent = DCOILBRENTEU. Needs FRED_API_KEY env var."""
    import os
    api_key = os.environ.get("FRED_API_KEY", "").strip()
    if not api_key:
        log.warning("FRED_API_KEY not set; skipping oil.")
        return {}
    out = {}
    for name, series_id in (("WTI", "DCOILWTICO"), ("Brent", "DCOILBRENTEU")):
        url = (
            "https://api.stlouisfed.org/fred/series/observations"
            f"?series_id={series_id}&api_key={api_key}"
            "&file_type=json&sort_order=desc&limit=10"
        )
        data = fetch_json(url)
        if not isinstance(data, dict):
            continue
        try:
            obs = data.get("observations") or []
            valid = [o for o in obs if o.get("value") not in (None, ".", "")]
            if len(valid) < 2:
                log.warning("FRED %s has fewer than 2 valid observations", name)
                continue
            # Observations come in desc order: [today_or_latest, prev, prev-1, ...].
            today_close = float(valid[0]["value"])
            prev_close = float(valid[1]["value"])
            out[name] = {
                "price": round(today_close, 2),
                "prev_close": round(prev_close, 2),
                "change_pct": round((today_close - prev_close) / prev_close * 100, 2),
                "as_of": valid[0].get("date"),
            }
        except (KeyError, ValueError, TypeError) as exc:
            log.warning("Could not parse FRED %s: %s", name, exc)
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
def previous_snapshot(conn) -> dict | None:
    """Most recent snapshot from a prior day, for delta tracking."""
    return snapshot_store.previous_snapshot(conn, date.today())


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

        lines.append("Oil Prices (FRED):")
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


def _load_today_snapshot(conn) -> dict | None:
    return snapshot_store.load_today_snapshot(conn, date.today())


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


def _run_tick(conn) -> int:
    """Lightweight refresh: only oil + Wise. Merged into today's snapshot.
    Also appends to wise_ticks when the rate changes and tracks wise_high."""
    log.info("Tick: refreshing oil + Wise")
    today_date = date.today()
    today = _load_today_snapshot(conn)
    if today is None:
        log.warning("No today snapshot; deferring tick until daily run creates one.")
        return 0
    oil = get_oil_prices()
    wise = get_wise_quote()
    if oil:
        snapshot_store.update_oil(conn, today_date, oil)
    ticks_count = len(today.get("wise_ticks") or [])
    if wise:
        snapshot_store.update_wise_live(conn, today_date, wise)
        ticks = today.get("wise_ticks") or []
        eff = wise.get("effective_rate")
        mid = wise.get("mid_rate")
        last_eff = ticks[-1].get("effective_rate") if ticks else None
        last_mid = ticks[-1].get("mid_rate") if ticks else None
        # Only record when the quote actually moved (avoid storing 96 identical ticks/day).
        if eff != last_eff or mid != last_mid:
            tick_row = {
                "ts": wise.get("fetched_at") or datetime.now(timezone.utc).isoformat(),
                "mid_rate": mid,
                "effective_rate": eff,
                "fee_hkd": wise.get("fee_hkd"),
            }
            snapshot_store.append_wise_tick(conn, tick_row, today_date)
            ticks_count += 1
        if isinstance(eff, (int, float)):
            high = today.get("wise_high") or {}
            cur_high_eff = high.get("effective_rate")
            if cur_high_eff is None or eff > cur_high_eff:
                snapshot_store.update_wise_high(conn, today_date, {
                    "effective_rate": eff,
                    "mid_rate": mid,
                    "ts": wise.get("fetched_at") or datetime.now(timezone.utc).isoformat(),
                })
    log.info("Tick: oil=%s wise=%s ticks=%d", "ok" if oil else "miss", "ok" if wise else "miss", ticks_count)

    bot_token = os.environ.get("DISCORD_BOT_TOKEN", "").strip()
    channel_id = discord_helpers.resolve_channel_from_env(conn)
    if bot_token and channel_id:
        rates_today = today.get("rates") or {}
        try:
            fired = alerts.check_and_alert(
                conn, today_date,
                rates_today.get("HKD/CAD"),
                wise.get("effective_rate") if wise else None,
                bot_token, channel_id,
            )
            if fired:
                log.info("Tick alerts fired: %s", fired)
        except Exception as exc:
            log.warning("Tick alert check failed: %s", exc)
    return 0


def _run_quote(conn, amount_hkd: float) -> int:
    today_snap = _load_today_snapshot(conn)
    if today_snap:
        rates = today_snap.get("rates") or {}
        wise = today_snap.get("wise") or {}
        windows = today_snap.get("windows") or []
    else:
        rates = get_fx_rates()
        wise = get_wise_quote()
        series = snapshot_store.cad_hkd_series(
            snapshot_store.load_snapshots(conn)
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
    parser.add_argument(
        "--tick",
        action="store_true",
        help="Refresh only oil + Wise on today's snapshot. No BoC, no news, no Discord.",
    )
    args = parser.parse_args(argv)

    conn = snapshot_store.connect(snapshot_store.default_db_path())

    if args.quote is not None:
        return _run_quote(conn, args.quote)

    if args.tick:
        return _run_tick(conn)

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
        snapshot_store.load_snapshots(conn)
    )
    today_value = rates.get("HKD/CAD") if rates else None
    windows = snapshot_store.window_stats(series, today_value, today_date)

    prev = previous_snapshot(conn)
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
    snapshot_store.upsert_snapshot(conn, snapshot)
    log.info("Saved snapshot for %s to DB", today_date.isoformat())

    if DISCORD_WEBHOOK:
        discord_report = format_report(
            rates, oil, news, prev, wise=wise, windows=windows, max_chars=1900
        )
        post_to_discord(discord_report, DISCORD_WEBHOOK)

    bot_token = os.environ.get("DISCORD_BOT_TOKEN", "").strip()
    channel_id = discord_helpers.resolve_channel_from_env(conn)
    if bot_token and channel_id:
        try:
            fired = alerts.check_and_alert(
                conn, today_date,
                rates.get("HKD/CAD") if rates else None,
                wise.get("effective_rate") if wise else None,
                bot_token, channel_id,
            )
            if fired:
                log.info("Daily alerts fired: %s", fired)
        except Exception as exc:
            log.warning("Daily alert check failed: %s", exc)

    log.info("Done.")
    return 0


if __name__ == "__main__":
    sys.exit(main())
