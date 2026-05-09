import { direction } from "@/lib/marketData";
import { OilChart } from "@/components/OilChart";
import type { OilPoint, SeriesPoint, Snapshot } from "@/types";

type Props = {
  oil: Snapshot["oil"];
  series: SeriesPoint[];
};

export function OilPanel({ oil, series }: Props) {
  const items: Array<{ sym: string; data: OilPoint }> = [
    { sym: "WTI", data: oil.WTI },
    { sym: "Brent", data: oil.Brent },
  ];

  return (
    <section className="panel panel--oil" aria-labelledby="oil-heading">
      <header className="panel__head">
        <div className="panel__head-left">
          <h2 id="oil-heading" className="panel__title">Crude oil</h2>
          <p className="panel__sub">Loonie correlate. Higher oil tends to lift CAD.</p>
        </div>
      </header>

      <div className="oil">
        <div className="oil__stats">
          {items.map(({ sym, data }) => {
            const dir = direction(data.change_pct, 0.05);
            const sign = data.change_pct > 0 ? "+" : data.change_pct < 0 ? "−" : "";
            return (
              <div className="oil__stat" key={sym} data-symbol={sym}>
                <span className="oil__stat-name">{sym}</span>
                <span className="oil__stat-price num">${data.price.toFixed(2)}</span>
                <span className="oil__stat-change" data-direction={dir}>
                  {sign}{Math.abs(data.change_pct).toFixed(2)}%
                </span>
              </div>
            );
          })}
        </div>
        <div className="oil__chart">
          <OilChart series={series} />
        </div>
      </div>
    </section>
  );
}
