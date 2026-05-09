import type {
  DashboardData,
  SeriesPoint,
  Verdict,
  WindowRank,
  WindowStat,
} from "@/types";

export function formatRate(n: number | null | undefined, places = 5): string {
  if (n == null || Number.isNaN(n)) return "—";
  return Number(n).toFixed(places);
}

export function formatMoney(n: number | null | undefined, places = 2): string {
  if (n == null || Number.isNaN(n)) return "—";
  return Number(n).toLocaleString("en-US", {
    minimumFractionDigits: places,
    maximumFractionDigits: places,
  });
}

export function formatPct(n: number | null | undefined, places = 2): string {
  if (n == null || Number.isNaN(n)) return "—";
  const sign = n > 0 ? "+" : n < 0 ? "−" : "";
  return sign + Math.abs(n).toFixed(places) + "%";
}

export function formatRelativeTime(iso: string | undefined): string {
  if (!iso) return "—";
  const t = new Date(iso).getTime();
  const now = Date.now();
  const diff = Math.max(0, now - t);
  const min = Math.round(diff / 60000);
  if (min < 1) return "just now";
  if (min < 60) return min + " min ago";
  const hr = Math.round(min / 60);
  if (hr < 24) return hr + " hr ago";
  const days = Math.round(hr / 24);
  return days + " days ago";
}

export function formatDateShort(iso: string | undefined): string {
  if (!iso) return "";
  const d = new Date(iso);
  return d.toLocaleDateString("en-US", { month: "short", day: "numeric" });
}

export function direction(n: number, eps = 0): "up" | "down" | "flat" {
  if (n > eps) return "up";
  if (n < -eps) return "down";
  return "flat";
}

function round(n: number, places: number): number {
  const k = Math.pow(10, places);
  return Math.round(n * k) / k;
}

export function generateMock(): DashboardData {
  const days = 365;
  const today = new Date("2026-05-09T13:00:00+00:00");
  const series: SeriesPoint[] = [];

  let fx = 0.172;
  let wti = 74.5;
  let brent = 78.2;

  let seed = 7;
  const rand = () => {
    seed = (seed * 9301 + 49297) % 233280;
    return seed / 233280;
  };
  const noise = (s: number) => (rand() - 0.5) * 2 * s;

  for (let i = days - 1; i >= 0; i--) {
    const d = new Date(today);
    d.setUTCDate(d.getUTCDate() - i);

    fx += noise(0.0006);
    fx += (0.174 - fx) * 0.015;
    fx = Math.max(0.165, Math.min(0.182, fx));

    wti += noise(0.6) + (78 - wti) * 0.02;
    brent += noise(0.6) + (82 - brent) * 0.02;

    const wise_mid = fx - 0.00005 + noise(0.00002);
    const wise_effective = wise_mid * 0.9933;

    series.push({
      date: d.toISOString().slice(0, 10),
      cad_hkd: round(fx, 5),
      usd_cad: round(1.39 + noise(0.01), 4),
      wti: round(wti, 1),
      brent: round(brent, 1),
      wise_mid: round(wise_mid, 5),
      wise_effective: round(wise_effective, 5),
    });
  }

  // Anchor today as best-in-30-days for a satisfying demo, but not the year max.
  const last = series.length - 1;
  series[last].cad_hkd = 0.17608;
  series[last].wise_mid = 0.17602;
  series[last].wise_effective = 0.17485;
  series[last - 1].cad_hkd = 0.17532;
  for (let i = last - 30; i < last; i++) {
    if (series[i].cad_hkd >= 0.17608) series[i].cad_hkd = 0.1759 - rand() * 0.001;
  }
  series[20].cad_hkd = 0.1802;

  const today_row = series[last];
  const yesterday_row = series[last - 1];

  return {
    generated_at: today.toISOString(),
    series,
    latest: {
      timestamp: today.toISOString(),
      rates: {
        "USD/CAD": round(today_row.usd_cad, 4),
        "HKD/CAD": today_row.cad_hkd,
        "CAD/USD": round(1 / today_row.usd_cad, 4),
        "CAD/HKD": round(1 / today_row.cad_hkd, 2),
      },
      oil: {
        WTI: {
          price: today_row.wti,
          prev_close: yesterday_row.wti,
          change_pct: round(((today_row.wti - yesterday_row.wti) / yesterday_row.wti) * 100, 2),
        },
        Brent: {
          price: today_row.brent,
          prev_close: yesterday_row.brent,
          change_pct: round(((today_row.brent - yesterday_row.brent) / yesterday_row.brent) * 100, 2),
        },
      },
      wise: {
        mid_rate: today_row.wise_mid as number,
        fee_hkd: 51.2,
        send_amount_hkd: 10000,
        received_cad: round(10000 * (today_row.wise_effective as number), 2),
        effective_rate: today_row.wise_effective as number,
        is_mid_market: false,
        fetched_at: new Date(today.getTime() - 7 * 60 * 1000).toISOString(),
      },
      news: [
        { topic: "USD CAD", title: "Loonie firms to one-month high as oil rallies past $80", source: "Reuters", pub_date: "2026-05-09", link: "#" },
        { topic: "USD CAD", title: "BoC holds rate at 3.25%, signals patience on cuts", source: "Bloomberg", pub_date: "2026-05-08", link: "#" },
        { topic: "USD CAD", title: "Canadian jobs report beats consensus, supports CAD", source: "Globe and Mail", pub_date: "2026-05-07", link: "#" },
        { topic: "Oil", title: "OPEC+ keeps output steady, WTI tests $80 resistance", source: "Reuters", pub_date: "2026-05-09", link: "#" },
        { topic: "Oil", title: "Brent premium widens on tighter Atlantic supply", source: "Argus Media", pub_date: "2026-05-08", link: "#" },
        { topic: "Oil", title: "US crude inventories drawdown surprises traders", source: "Bloomberg", pub_date: "2026-05-07", link: "#" },
        { topic: "HKD", title: "HKMA defends peg as outflows continue ahead of Fed", source: "South China Morning Post", pub_date: "2026-05-08", link: "#" },
        { topic: "HKD", title: "Hong Kong dollar weakens to 7.83, near weak side of band", source: "Reuters", pub_date: "2026-05-06", link: "#" },
      ],
    },
    windows: computeWindows(series),
  };
}

export function computeWindows(series: SeriesPoint[]): WindowStat[] {
  const want = [7, 30, 90, 365];
  const today = series[series.length - 1].cad_hkd;
  const out: WindowStat[] = [];
  for (const days of want) {
    const slice = series.slice(-days);
    const values = slice.map((d) => d.cad_hkd);
    const min = Math.min(...values);
    const max = Math.max(...values);
    let rank: WindowRank = "median";
    if (today >= max - 1e-9) rank = "best";
    else if (today <= min + 1e-9) rank = "worst";
    out.push({
      days,
      available_days: slice.length,
      min: round(min, 5),
      max: round(max, 5),
      rank,
    });
  }
  return out;
}

export function pickVerdict(windows: WindowStat[]): Verdict | null {
  const bests = windows.filter((w) => w.rank === "best");
  if (bests.length === 0) return null;
  bests.sort((a, b) => b.days - a.days);
  const win = bests[0];
  return {
    rank: "best",
    label: "Best in " + labelFor(win.days),
  };
}

export function labelFor(days: number): string {
  if (days === 7) return "7 days";
  if (days === 30) return "30 days";
  if (days === 90) return "90 days";
  if (days === 365) return "1 year";
  return days + " days";
}

export function positionPct(today: number, min: number, max: number): number {
  if (max - min < 1e-9) return 50;
  return Math.max(0, Math.min(100, ((today - min) / (max - min)) * 100));
}

function isUsable(snap: DashboardData | null | undefined): snap is DashboardData {
  if (!snap?.latest || !Array.isArray(snap.series) || snap.series.length === 0) return false;
  const wti = snap.latest.oil?.WTI?.price;
  const brent = snap.latest.oil?.Brent?.price;
  const hkdcad = snap.latest.rates?.["HKD/CAD"];
  if (typeof wti !== "number" || typeof brent !== "number" || typeof hkdcad !== "number") return false;
  return snap.series.every(
    (p) => typeof p.cad_hkd === "number" && typeof p.wti === "number" && typeof p.brent === "number"
  );
}

export async function loadSnapshot(): Promise<{ snapshot: DashboardData; demo: boolean }> {
  try {
    const res = await fetch("/data/snapshots.json", { cache: "no-store" });
    if (!res.ok) throw new Error("status " + res.status);
    const json = (await res.json()) as DashboardData;
    if (!isUsable(json)) throw new Error("snapshot incomplete");
    return { snapshot: json, demo: false };
  } catch {
    return { snapshot: generateMock(), demo: true };
  }
}
