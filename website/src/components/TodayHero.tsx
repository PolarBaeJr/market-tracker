import { Card, CardContent } from "@/components/ui/card";
import { WindowRangeBar } from "@/components/WindowRangeBar";
import { formatRate, formatPct } from "@/lib/format";
import type { DashboardData } from "@/types";

type Props = {
  data: DashboardData;
};

export function TodayHero({ data }: Props) {
  const today = data.latest?.rates?.["HKD/CAD"];
  const series = data.series;

  let delta: number | null = null;
  let deltaPct: number | null = null;
  if (typeof today === "number" && series.length >= 2) {
    const prev = series[series.length - 2]?.cad_hkd;
    if (typeof prev === "number") {
      delta = today - prev;
      deltaPct = (delta / prev) * 100;
    }
  }

  const deltaColor =
    delta === null
      ? "text-muted-foreground"
      : delta >= 0
        ? "text-emerald-400"
        : "text-red-400";

  return (
    <Card>
      <CardContent className="grid gap-6 pt-6 md:grid-cols-[auto_1fr] md:gap-10">
        <div className="flex flex-col justify-between gap-4">
          <div>
            <p className="text-xs uppercase tracking-wider text-muted-foreground">
              HKD / CAD
            </p>
            <div className="mt-2 flex items-baseline gap-3">
              <span className="font-mono text-5xl font-semibold tabular-nums text-foreground">
                {formatRate(today)}
              </span>
            </div>
            <p className={`mt-2 text-sm tabular-nums ${deltaColor}`}>
              {delta === null
                ? "no prior reading"
                : `${delta >= 0 ? "+" : ""}${delta.toFixed(5)} vs yesterday, ${formatPct(deltaPct)}`}
            </p>
          </div>
          <div className="text-xs text-muted-foreground">
            higher is better. 1 HKD buys more CAD.
          </div>
        </div>

        <div className="grid gap-4 sm:grid-cols-2 md:grid-cols-4">
          {data.windows.map((w) => (
            <WindowRangeBar
              key={w.days}
              days={w.days}
              min={w.min}
              max={w.max}
              today={today}
              rank={w.rank}
              availableDays={w.available_days}
            />
          ))}
        </div>
      </CardContent>
    </Card>
  );
}
