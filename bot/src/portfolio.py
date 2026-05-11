"""Portfolio valuation helpers. Reads holdings + latest prices, applies
FX conversion to CAD where possible (USD, HKD have BoC rates; other
currencies fall back to native-only)."""

from __future__ import annotations

import sqlite3
from datetime import date


def _fx_to_cad(conn: sqlite3.Connection, currency: str | None,
               today: date) -> float | None:
    if currency in (None, "CAD"):
        return 1.0
    # Pull latest BoC rate for the currency. Currently we only store USD/CAD
    # and HKD/CAD; other currencies return None (caller leaves CAD value out).
    col_map = {"USD": "usd_cad", "HKD": "hkd_cad"}
    col = col_map.get(currency)
    if not col:
        return None
    row = conn.execute(
        f"SELECT {col} AS rate FROM snapshots WHERE {col} IS NOT NULL "
        f"ORDER BY date DESC LIMIT 1"
    ).fetchone()
    return row["rate"] if row else None


def compute(conn: sqlite3.Connection, today: date | None = None) -> dict:
    """Return a dict suitable for the dashboard / digest:
      {
        "positions": [ {instrument_id, display_name, currency, kind, shares,
                        cost_basis, last_price, day_change_pct,
                        market_value, market_value_cad, pl_native, pl_pct}, ... ],
        "totals": {"market_value_cad": ..., "cost_cad": ..., "pl_cad": ..., "pl_pct": ...},
      }"""
    today = today or date.today()
    holdings = conn.execute(
        """SELECT h.instrument_id, h.shares, h.cost_basis,
                  i.kind, i.display_name, i.currency
           FROM holdings h JOIN instruments i ON i.id = h.instrument_id
           WHERE i.enabled=1
           ORDER BY i.kind, i.display_name"""
    ).fetchall()

    positions = []
    total_mv_cad = 0.0
    total_cost_cad = 0.0
    have_any_cad = False

    for h in holdings:
        iid = h["instrument_id"]
        shares = float(h["shares"])
        cost_basis = float(h["cost_basis"])
        currency = h["currency"]

        last = conn.execute(
            "SELECT ts, price FROM price_ticks WHERE instrument_id=? "
            "ORDER BY ts DESC LIMIT 1",
            (iid,),
        ).fetchone()
        last_price = last["price"] if last else None
        last_ts = last["ts"] if last else None

        prev_row = conn.execute(
            "SELECT close FROM daily_close WHERE instrument_id=? AND date<? "
            "AND close IS NOT NULL ORDER BY date DESC LIMIT 1",
            (iid, today.isoformat()),
        ).fetchone()
        prev_close = prev_row["close"] if prev_row else None
        if prev_close is None and last_price is not None:
            # Fall back to the earliest tick of *yesterday* or earlier so the
            # first day of tracking still shows something sensible.
            t = conn.execute(
                "SELECT price FROM price_ticks WHERE instrument_id=? "
                "AND ts < ? ORDER BY ts DESC LIMIT 1",
                (iid, today.isoformat() + "T00:00:00"),
            ).fetchone()
            prev_close = t["price"] if t else None

        day_change_pct = (
            ((last_price - prev_close) / prev_close * 100)
            if last_price is not None and prev_close not in (None, 0)
            else None
        )

        market_value = last_price * shares if last_price is not None else None
        cost_total = cost_basis * shares
        pl_native = (
            (market_value - cost_total)
            if market_value is not None else None
        )
        pl_pct = (pl_native / cost_total * 100) if pl_native is not None and cost_total else None

        fx = _fx_to_cad(conn, currency, today)
        market_value_cad = (market_value * fx) if (market_value is not None and fx is not None) else None
        cost_total_cad = (cost_total * fx) if fx is not None else None

        if market_value_cad is not None:
            total_mv_cad += market_value_cad
            have_any_cad = True
        if cost_total_cad is not None:
            total_cost_cad += cost_total_cad

        positions.append({
            "instrument_id": iid,
            "display_name": h["display_name"],
            "kind": h["kind"],
            "currency": currency,
            "shares": shares,
            "cost_basis": cost_basis,
            "last_price": last_price,
            "last_ts": last_ts,
            "prev_close": prev_close,
            "day_change_pct": day_change_pct,
            "market_value": market_value,
            "market_value_cad": market_value_cad,
            "cost_total": cost_total,
            "pl_native": pl_native,
            "pl_pct": pl_pct,
            "fx_to_cad": fx,
        })

    total_pl_cad = total_mv_cad - total_cost_cad if have_any_cad else None
    total_pl_pct = (
        (total_pl_cad / total_cost_cad * 100)
        if total_pl_cad is not None and total_cost_cad else None
    )

    return {
        "positions": positions,
        "totals": {
            "market_value_cad": total_mv_cad if have_any_cad else None,
            "cost_cad": total_cost_cad if have_any_cad else None,
            "pl_cad": total_pl_cad,
            "pl_pct": total_pl_pct,
        },
    }
