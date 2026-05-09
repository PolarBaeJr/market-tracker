import { useEffect, useState } from "react";
import { Header } from "@/components/Header";
import { TodayHero } from "@/components/TodayHero";
import { ChartsRow } from "@/components/ChartsRow";
import { WiseBreakdown } from "@/components/WiseBreakdown";
import { Headlines } from "@/components/Headlines";
import type { DashboardData } from "@/types";

type State =
  | { kind: "loading" }
  | { kind: "error"; message: string }
  | { kind: "ok"; data: DashboardData };

export default function App() {
  const [state, setState] = useState<State>({ kind: "loading" });

  useEffect(() => {
    let cancelled = false;
    fetch("/data/snapshots.json", { cache: "no-cache" })
      .then(async (r) => {
        if (!r.ok) throw new Error(`HTTP ${r.status}`);
        return (await r.json()) as DashboardData;
      })
      .then((data) => {
        if (!cancelled) setState({ kind: "ok", data });
      })
      .catch((err: unknown) => {
        if (!cancelled) {
          const message = err instanceof Error ? err.message : String(err);
          setState({ kind: "error", message });
        }
      });
    return () => {
      cancelled = true;
    };
  }, []);

  if (state.kind === "loading") {
    return (
      <div className="mx-auto max-w-5xl p-8 text-sm text-muted-foreground">
        Loading.
      </div>
    );
  }
  if (state.kind === "error") {
    return (
      <div className="mx-auto max-w-5xl p-8 text-sm">
        <p className="text-red-400">Could not load data/snapshots.json.</p>
        <p className="mt-1 text-muted-foreground">
          Run <code className="font-mono">python3 build_data.py</code> to
          generate it. ({state.message})
        </p>
      </div>
    );
  }

  const { data } = state;
  const sparseHistory = data.series.length < 7;

  return (
    <div className="mx-auto max-w-6xl px-6 py-8 space-y-6">
      <Header generatedAt={data.generated_at} windows={data.windows} />
      {sparseHistory && (
        <p className="text-xs text-muted-foreground">
          Only {data.series.length} day{data.series.length === 1 ? "" : "s"} of
          history so far.
        </p>
      )}
      <TodayHero data={data} />
      <ChartsRow series={data.series} />
      <WiseBreakdown wise={data.latest?.wise ?? {}} />
      <Headlines news={data.latest?.news ?? []} />
    </div>
  );
}
