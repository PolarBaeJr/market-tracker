import { useEffect, useRef } from "react";
import Chart from "chart.js/auto";
import { direction, formatDateShort } from "@/lib/marketData";
import { cssVar } from "@/lib/chartTheme";
import { NewsPanel } from "@/components/NewsPanel";
import type { DashboardData, OilPoint, SeriesPoint } from "@/types";

function OilSparkline({ data, color }: { data: number[]; color: string }) {
  const ref = useRef<HTMLCanvasElement | null>(null);
  const chartRef = useRef<Chart | null>(null);

  useEffect(() => {
    if (!ref.current) return;
    if (chartRef.current) chartRef.current.destroy();
    chartRef.current = new Chart(ref.current, {
      type: "line",
      data: {
        labels: data.map((_, i) => i),
        datasets: [{
          data,
          borderColor: color,
          borderWidth: 1.4,
          pointRadius: 0,
          tension: 0.25,
          fill: false,
        }],
      },
      options: {
        responsive: true,
        maintainAspectRatio: false,
        plugins: { legend: { display: false }, tooltip: { enabled: false } },
        scales: { x: { display: false }, y: { display: false } },
        elements: { line: { borderCapStyle: "round" } },
      },
    });
    return () => {
      if (chartRef.current) chartRef.current.destroy();
    };
  }, [data, color]);

  return <canvas ref={ref}></canvas>;
}

function OilCard({
  symbol,
  data,
  series,
  accent,
}: {
  symbol: "WTI" | "Brent";
  data: OilPoint | undefined;
  series: SeriesPoint[];
  accent: string;
}) {
  const key = symbol.toLowerCase() as "wti" | "brent";
  const last90 = series.slice(-90).map((d) => d[key]).filter((v): v is number => typeof v === "number");
  const last30 = series.slice(-30).map((d) => d[key]).filter((v): v is number => typeof v === "number");
  const high30 = last30.length ? Math.max(...last30) : null;
  const low30 = last30.length ? Math.min(...last30) : null;
  const change = data?.change_pct;
  const price = data?.price;
  const prevClose = data?.prev_close;
  const sign = (change ?? 0) > 0 ? "+" : (change ?? 0) < 0 ? "−" : "";
  const dir = typeof change === "number" ? direction(change, 0.05) : "flat";
  const fmtMoney = (v: number | null | undefined) =>
    typeof v === "number" ? `$${v.toFixed(2)}` : "—";

  return (
    <div className="oil-card">
      <div className="oil-card__head">
        <div>
          <div className="oil-card__name">{symbol}</div>
          <div className="oil-card__sub">{symbol === "WTI" ? "West Texas Intermediate" : "North Sea benchmark"}</div>
        </div>
        <div className="oil-card__price-block">
          <div className="oil-card__price num">{fmtMoney(price)}</div>
          <div className="oil__stat-change" data-direction={dir}>
            {typeof change === "number" ? `${sign}${Math.abs(change).toFixed(2)}% today` : "no live tick"}
          </div>
        </div>
      </div>
      <div className="oil-card__spark">
        {last90.length >= 2 ? (
          <OilSparkline data={last90} color={accent} />
        ) : (
          <div style={{ height: "100%", display: "flex", alignItems: "center", justifyContent: "center", color: "var(--fg-faint)", fontSize: "var(--type-xs)" }}>
            no history
          </div>
        )}
      </div>
      <div className="oil-card__stats">
        <div><span>Prev close</span><span className="num">{fmtMoney(prevClose)}</span></div>
        <div><span>30d high</span><span className="num">{fmtMoney(high30)}</span></div>
        <div><span>30d low</span><span className="num">{fmtMoney(low30)}</span></div>
        <div><span>30d range</span><span className="num">{high30 != null && low30 != null ? `$${(high30 - low30).toFixed(2)}` : "—"}</span></div>
      </div>
    </div>
  );
}

type Props = {
  snapshot: DashboardData;
};

export function OilPage({ snapshot }: Props) {
  const { series, latest } = snapshot;
  const oil = latest.oil;

  const spreadSeries = series.slice(-90).map((d) => ({
    date: d.date,
    spread: d.brent - d.wti,
  }));

  const spreadRef = useRef<HTMLCanvasElement | null>(null);
  const spreadChartRef = useRef<Chart | null>(null);

  useEffect(() => {
    if (!spreadRef.current) return;
    if (spreadChartRef.current) spreadChartRef.current.destroy();
    const theme = {
      fg: cssVar("--fg", "#f0f0ee"),
      fgFaint: cssVar("--fg-faint", "#888"),
      lineSoft: cssVar("--line-soft", "#222"),
      bg: cssVar("--bg", "#101012"),
      bgElev: cssVar("--bg-elev", "#1a1a1d"),
      line: cssVar("--line", "#333"),
      mono: cssVar("--font-mono", "monospace"),
      sans: cssVar("--font-sans", "system-ui"),
    };
    spreadChartRef.current = new Chart(spreadRef.current, {
      type: "line",
      data: {
        labels: spreadSeries.map((d) => d.date),
        datasets: [{
          data: spreadSeries.map((d) => d.spread),
          borderColor: theme.fg,
          borderWidth: 1.4,
          pointRadius: 0,
          tension: 0.25,
          fill: false,
        }],
      },
      options: {
        responsive: true,
        maintainAspectRatio: false,
        plugins: {
          legend: { display: false },
          tooltip: {
            backgroundColor: theme.bgElev,
            borderColor: theme.line,
            borderWidth: 1,
            titleColor: theme.fgFaint,
            titleFont: { family: theme.sans, size: 11 },
            bodyColor: theme.fg,
            bodyFont: { family: theme.mono, size: 12 },
            displayColors: false,
            cornerRadius: 6,
            padding: 10,
            callbacks: {
              title: (items) => formatDateShort(items[0].label),
              label: (item) => "Spread  $" + Number(item.parsed.y).toFixed(2),
            },
          },
        },
        scales: {
          x: {
            grid: { display: false },
            ticks: {
              color: theme.fgFaint,
              font: { family: theme.mono, size: 10 },
              maxRotation: 0,
              autoSkipPadding: 24,
              callback: function (v) { return formatDateShort(this.getLabelForValue(v as number)); },
            },
          },
          y: {
            position: "right",
            grid: { color: theme.lineSoft, drawTicks: false },
            border: { display: false },
            ticks: {
              color: theme.fgFaint,
              font: { family: theme.mono, size: 10 },
              padding: 8,
              callback: (v) => "$" + Number(v).toFixed(1),
            },
          },
        },
      },
    });
    return () => {
      if (spreadChartRef.current) spreadChartRef.current.destroy();
    };
  }, [snapshot]);

  return (
    <>
      <section className="page-hero">
        <div className="page-hero__row">
          <div>
            <div className="page-hero__eyebrow">Crude oil</div>
            <div className="page-hero__title">Loonie's biggest external lever</div>
            <p className="page-hero__blurb">Higher oil prices generally lift CAD because crude is a top Canadian export. Watch the trend, not the headline tick.</p>
          </div>
        </div>
      </section>

      <div className="row row--split row--equal">
        <OilCard symbol="WTI" data={oil.WTI} series={series} accent={cssVar("--fg", "#f0f0ee")} />
        <OilCard symbol="Brent" data={oil.Brent} series={series} accent={cssVar("--chart-line-2", "#d8a360")} />
      </div>

      <section className="panel">
        <header className="panel__head">
          <div className="panel__head-left">
            <h2 className="panel__title">Brent — WTI spread</h2>
            <p className="panel__sub">Premium of Brent over WTI. Widening spread suggests Atlantic supply tightness.</p>
          </div>
          <span className="panel__head-meta num">${(oil.Brent.price - oil.WTI.price).toFixed(2)} today</span>
        </header>
        <div className="panel__chart">
          <canvas ref={spreadRef}></canvas>
        </div>
      </section>

      <NewsPanel
        news={(latest.news || []).filter((n) => /oil/i.test(n.topic))}
        compact
        title="Oil headlines"
        sub="Filtered to oil-related topics."
      />
    </>
  );
}
