import type {
  DashboardData,
  SeriesPoint,
  Verdict,
  WindowRank,
  WindowStat,
} from "@/types";

export class SnapshotUnavailableError extends Error {
  constructor(message: string) {
    super(message);
    this.name = "SnapshotUnavailableError";
  }
}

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

export async function loadSnapshot(): Promise<{ snapshot: DashboardData }> {
  let res: Response;
  try {
    res = await fetch("/data/snapshots.json", { cache: "no-store" });
  } catch (e) {
    throw new SnapshotUnavailableError(e instanceof Error ? e.message : String(e));
  }
  if (!res.ok) {
    throw new SnapshotUnavailableError(
      res.status === 404 ? "No snapshot file yet." : "Snapshot fetch failed (" + res.status + ")."
    );
  }
  let json: DashboardData;
  try {
    json = (await res.json()) as DashboardData;
  } catch {
    throw new SnapshotUnavailableError("Snapshot file is not valid JSON.");
  }
  if (!isUsable(json)) {
    throw new SnapshotUnavailableError("Snapshot is missing fields. Run the bot for a few days then rebuild.");
  }
  return { snapshot: json };
}
