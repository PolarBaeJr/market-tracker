import { direction } from "@/lib/marketData";
import { OilChart } from "@/components/OilChart";
import type { OilPoint, SeriesPoint, Snapshot } from "@/types";

type Props = {
  oil: Snapshot["oil"];
  series: SeriesPoint[];
};

export function OilPanel({ oil, series }: Props) {
  const items: Array<{ sym: string; data: OilPoint | undefined }> = [
    { sym: "WTI", data: oil?.WTI },
    { sym: "Brent", data: oil?.Brent },
  ];
  const hasAny = items.some((i) => i.data && typeof i.data.price === "number");
  const hasSeriesOil = series.some(
    (p) => typeof p.wti === "number" && typeof p.brent === "number"
  );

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
            const price = data?.price;
            const change = data?.change_pct;
            const dir = typeof change === "number" ? direction(change, 0.05) : "flat";
            const sign = (change ?? 0) > 0 ? "+" : (change ?? 0) < 0 ? "−" : "";
            return (
              <div className="oil__stat" key={sym} data-symbol={sym}>
                <span className="oil__stat-name">{sym}</span>
                <span className="oil__stat-price num">
                  {typeof price === "number" ? `$${price.toFixed(2)}` : "—"}
                </span>
                <span className="oil__stat-change" data-direction={dir}>
                  {typeof change === "number"
                    ? `${sign}${Math.abs(change).toFixed(2)}%`
                    : ""}
                </span>
              </div>
            );
          })}
        </div>
        {hasSeriesOil ? (
          <div className="oil__chart">
            <OilChart series={series} />
          </div>
        ) : (
          <div className="panel__chart-empty" style={{ height: 160 }}>
            <p>{hasAny ? "Not enough oil history yet." : "Oil data unavailable. The bot's oil source returned nothing."}</p>
          </div>
        )}
      </div>
    </section>
  );
}
