import { cn } from "@/lib/utils";
import { formatRate } from "@/lib/format";

type Props = {
  min: number | null;
  max: number | null;
  today: number | null | undefined;
  days: number;
  rank: "best" | "worst" | "median" | null;
  availableDays: number;
};

export function WindowRangeBar({ min, max, today, days, rank, availableDays }: Props) {
  const sparse = availableDays < days;
  const hasData =
    min !== null && max !== null && today !== null && today !== undefined;

  let pct = 50;
  if (hasData && max! > min!) {
    pct = Math.max(0, Math.min(100, ((today! - min!) / (max! - min!)) * 100));
  }

  const markerColor =
    rank === "best"
      ? "bg-emerald-500"
      : rank === "worst"
        ? "bg-red-500"
        : "bg-foreground";

  const rankLabel =
    rank === "best"
      ? "best"
      : rank === "worst"
        ? "worst"
        : rank === "median"
          ? "median"
          : "—";

  return (
    <div className="flex flex-col gap-1.5">
      <div className="flex items-baseline justify-between text-xs">
        <span className="text-muted-foreground">{days}d</span>
        <span
          className={cn(
            "font-medium tabular-nums",
            rank === "best" && "text-emerald-400",
            rank === "worst" && "text-red-400",
            (rank === "median" || rank === null) && "text-muted-foreground",
          )}
        >
          {rankLabel}
        </span>
      </div>
      <div className="relative h-1.5 rounded-full bg-secondary">
        {hasData && (
          <div
            className={cn(
              "absolute top-1/2 h-3 w-0.5 -translate-x-1/2 -translate-y-1/2 rounded-full",
              markerColor,
            )}
            style={{ left: `${pct}%` }}
          />
        )}
      </div>
      <div className="flex justify-between text-[10px] text-muted-foreground tabular-nums">
        <span>{formatRate(min)}</span>
        <span>{formatRate(max)}</span>
      </div>
      {sparse && (
        <p className="text-[10px] text-muted-foreground">
          only {availableDays} days of history
        </p>
      )}
    </div>
  );
}
