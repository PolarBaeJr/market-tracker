import { useEffect, useRef } from "react";
import Chart from "chart.js/auto";
import { formatDateShort } from "@/lib/marketData";
import { makeChartTheme } from "@/lib/chartTheme";
import type { SeriesPoint } from "@/types";

type Props = {
  series: SeriesPoint[];
  range: number;
};

export function FxChart({ series, range }: Props) {
  const ref = useRef<HTMLCanvasElement | null>(null);
  const chartRef = useRef<Chart | null>(null);

  useEffect(() => {
    if (!ref.current) return;
    const theme = makeChartTheme();
    const slice = series.slice(-range);

    const ctx = ref.current.getContext("2d");
    if (!ctx) return;
    const grad = ctx.createLinearGradient(0, 0, 0, 280);
    grad.addColorStop(0, "rgba(240,240,238,0.10)");
    grad.addColorStop(1, "rgba(240,240,238,0.0)");

    if (chartRef.current) chartRef.current.destroy();

    chartRef.current = new Chart(ctx, {
      type: "line",
      data: {
        labels: slice.map((d) => d.date),
        datasets: [{
          label: "HKD/CAD",
          data: slice.map((d) => d.cad_hkd),
          borderColor: theme.chartLine,
          backgroundColor: grad,
          fill: true,
          pointBackgroundColor: theme.fg,
          pointBorderColor: theme.bg,
        }],
      },
      options: {
        responsive: true,
        maintainAspectRatio: false,
        interaction: { mode: "index", intersect: false },
        plugins: {
          legend: { display: false },
          tooltip: {
            backgroundColor: theme.bgElev,
            borderColor: theme.line,
            borderWidth: 1,
            titleColor: theme.fgMuted,
            titleFont: { family: theme.fontSans, size: 11, weight: 500 },
            bodyColor: theme.fg,
            bodyFont: { family: theme.fontMono, size: 12 },
            padding: 10,
            cornerRadius: 6,
            displayColors: false,
            boxPadding: 4,
            callbacks: {
              title: (items) => formatDateShort(items[0].label),
              label: (item) => "1 HKD = " + Number(item.parsed.y).toFixed(5) + " CAD",
            },
          },
        },
        scales: {
          x: {
            grid: { display: false },
            ticks: {
              color: theme.fgFaint,
              font: { family: theme.fontMono, size: 10 },
              maxRotation: 0,
              autoSkipPadding: 24,
              callback: function (v) {
                const label = this.getLabelForValue(v as number);
                return formatDateShort(label);
              },
            },
          },
          y: {
            position: "right",
            grid: { color: theme.lineSoft, drawTicks: false },
            border: { display: false },
            ticks: {
              color: theme.fgFaint,
              font: { family: theme.fontMono, size: 10 },
              padding: 8,
              callback: (v) => Number(v).toFixed(4),
            },
          },
        },
        elements: {
          point: { radius: 0, hoverRadius: 4, hoverBorderWidth: 2 },
          line: { borderWidth: 1.5, tension: 0.25 },
        },
      },
    });

    return () => {
      if (chartRef.current) chartRef.current.destroy();
    };
  }, [series, range]);

  return <canvas ref={ref} id="fx-chart"></canvas>;
}
