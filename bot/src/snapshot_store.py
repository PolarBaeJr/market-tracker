"""
Shared snapshot loading and rolling-window stats for fx-monitor.
Stdlib only. Used by fx_check.py and website/build_data.py.
"""

import json
import re
from datetime import date, datetime, timedelta
from pathlib import Path
from typing import Iterator


SNAPSHOT_RE = re.compile(r"^snapshot_(\d{8})\.json$")


def default_snapshots_dir() -> Path:
    return Path.home() / "fx_monitor" / "snapshots"


def _parse_name(name: str) -> date | None:
    m = SNAPSHOT_RE.match(name)
    if not m:
        return None
    try:
        return datetime.strptime(m.group(1), "%Y%m%d").date()
    except ValueError:
        return None


def iter_snapshots(snap_dir: Path) -> Iterator[tuple[date, dict]]:
    if not snap_dir.exists():
        return
    files = sorted(snap_dir.glob("snapshot_*.json"))
    for f in files:
        d = _parse_name(f.name)
        if d is None:
            continue
        try:
            data = json.loads(f.read_text())
        except (OSError, json.JSONDecodeError):
            continue
        yield d, data


def load_snapshots(snap_dir: Path) -> list[tuple[date, dict]]:
    return list(iter_snapshots(snap_dir))


def cad_hkd_series(snapshots) -> list[tuple[date, float]]:
    """Series of HKD/CAD (CAD per HKD), the value the user tracks for conversion timing."""
    out = []
    for d, data in snapshots:
        rates = data.get("rates") or {}
        v = rates.get("HKD/CAD")
        if v is None:
            continue
        try:
            out.append((d, float(v)))
        except (TypeError, ValueError):
            continue
    return out


def previous_snapshot(snap_dir: Path, today: date) -> dict | None:
    """Most recent snapshot strictly before `today`."""
    latest = None
    latest_date = None
    for d, data in iter_snapshots(snap_dir):
        if d >= today:
            continue
        if latest_date is None or d > latest_date:
            latest_date = d
            latest = data
    return latest


# Higher HKD/CAD (CAD per HKD) is better: the user is buying CAD with HKD.
def window_stats(
    series: list[tuple[date, float]],
    today_value: float | None,
    today_date: date,
    days_list=(7, 30, 90, 365),
) -> list[dict]:
    out = []
    for n in days_list:
        cutoff = today_date - timedelta(days=n)
        window = [v for (d, v) in series if d >= cutoff]
        if today_value is not None and today_value not in window:
            window = window + [today_value]
        if not window:
            out.append(
                {
                    "days": n,
                    "available_days": 0,
                    "min": None,
                    "max": None,
                    "rank": None,
                }
            )
            continue
        wmin = min(window)
        wmax = max(window)
        if today_value is None:
            rank = None
        elif today_value == wmax:
            rank = "best"
        elif today_value == wmin:
            rank = "worst"
        else:
            rank = "median"
        out.append(
            {
                "days": n,
                "available_days": len(window),
                "min": wmin,
                "max": wmax,
                "rank": rank,
            }
        )
    return out
