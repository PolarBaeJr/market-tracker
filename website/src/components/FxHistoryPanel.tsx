import { useState } from "react";
import { FxChart } from "@/components/FxChart";
import type { SeriesPoint } from "@/types";

type Props = {
  series: SeriesPoint[];
};

export function FxHistoryPanel({ series }: Props) {
  const [range, setRange] = useState(90);
  const ranges = [
    { days: 30, label: "30d" },
    { days: 90, label: "90d" },
    { days: 365, label: "1y" },
  ];
  const tooSparse = series.length < 7;

  return (
    <section className="panel panel--fx" aria-labelledby="fx-heading">
      <header className="panel__head">
        <div className="panel__head-left">
          <h2 id="fx-heading" className="panel__title">HKD / CAD history</h2>
          <p className="panel__sub">CAD per HKD, daily close from Bank of Canada.</p>
        </div>
        <div className="panel__range" role="tablist" aria-label="Chart range">
          {ranges.map((r) => (
            <button
              key={r.days}
              className="panel__range-btn"
              role="tab"
              aria-selected={range === r.days}
              onClick={() => setRange(r.days)}
            >
              {r.label}
            </button>
          ))}
        </div>
      </header>
      {tooSparse ? (
        <div className="panel__chart-empty">
          <p>Less than 7 days of data available. Chart will appear once <code>data/snapshots.json</code> has more history.</p>
        </div>
      ) : (
        <div className="panel__chart">
          <FxChart series={series} range={range} />
        </div>
      )}
    </section>
  );
}
