export function formatRate(n: number | null | undefined, digits = 5): string {
  if (n === null || n === undefined || Number.isNaN(n)) return "—";
  return n.toFixed(digits);
}

export function formatPct(n: number | null | undefined): string {
  if (n === null || n === undefined || Number.isNaN(n)) return "—";
  const sign = n >= 0 ? "+" : "";
  return `${sign}${n.toFixed(1)}%`;
}

export function formatDate(iso: string): string {
  const d = new Date(iso);
  if (Number.isNaN(d.getTime())) return iso;
  return d.toLocaleDateString(undefined, { month: "short", day: "numeric" });
}

export function formatRelative(iso: string): string {
  const d = new Date(iso);
  if (Number.isNaN(d.getTime())) return iso;
  const seconds = Math.round((Date.now() - d.getTime()) / 1000);
  const abs = Math.abs(seconds);
  const future = seconds < 0;
  const fmt = (n: number, unit: string) => {
    const plural = n === 1 ? "" : "s";
    return future ? `in ${n} ${unit}${plural}` : `${n} ${unit}${plural} ago`;
  };
  if (abs < 60) return future ? "in a moment" : "just now";
  if (abs < 3600) return fmt(Math.round(abs / 60), "minute");
  if (abs < 86400) return fmt(Math.round(abs / 3600), "hour");
  if (abs < 86400 * 30) return fmt(Math.round(abs / 86400), "day");
  if (abs < 86400 * 365) return fmt(Math.round(abs / (86400 * 30)), "month");
  return fmt(Math.round(abs / (86400 * 365)), "year");
}
