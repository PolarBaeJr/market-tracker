import { Badge } from "@/components/ui/badge";
import { formatRelative } from "@/lib/format";
import type { WindowStat } from "@/types";

type Props = {
  generatedAt: string;
  windows: WindowStat[];
};

function bestWindow(windows: WindowStat[]): WindowStat | null {
  const eligible = windows.filter(
    (w) => w.rank === "best" && w.available_days >= w.days,
  );
  if (!eligible.length) return null;
  return eligible.reduce((a, b) => (a.days >= b.days ? a : b));
}

export function Header({ generatedAt, windows }: Props) {
  const best = bestWindow(windows);

  return (
    <header className="flex flex-wrap items-end justify-between gap-3 border-b border-border pb-5">
      <div>
        <h1 className="text-2xl font-semibold tracking-tight text-foreground">
          Market Tracker
        </h1>
        <p className="mt-1 text-sm text-muted-foreground">
          Updated {formatRelative(generatedAt)}
        </p>
      </div>
      {best ? (
        <Badge className="bg-emerald-500/15 text-emerald-400 border border-emerald-500/30 hover:bg-emerald-500/20">
          Best in {best.days} days
        </Badge>
      ) : (
        <Badge variant="secondary" className="text-muted-foreground">
          No standout window
        </Badge>
      )}
    </header>
  );
}
