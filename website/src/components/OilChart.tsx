import { useEffect, useRef } from "react";
import Chart from "chart.js/auto";
import { formatDateShort } from "@/lib/marketData";
import { makeChartTheme } from "@/lib/chartTheme";
import type { SeriesPoint } from "@/types";

type Props = {
  series: SeriesPoint[];
};

export function OilChart({ series }: Props) {
  const ref = useRef<HTMLCanvasElement | null>(null);
  const chartRef = useRef<Chart | null>(null);

  useEffect(() => {
    if (!ref.current) return;
    const theme = makeChartTheme();
    const slice = series.slice(-90);

    if (chartRef.current) chartRef.current.destroy();

    chartRef.current = new Chart(ref.current, {
      type: "line",
      data: {
        labels: slice.map((d) => d.date),
        datasets: [
          {
            label: "WTI",
            data: slice.map((d) => d.wti),
            borderColor: theme.chartLine,
            borderWidth: 1.4,
            pointBackgroundColor: theme.fg,
            pointBorderColor: theme.bg,
          },
          {
            label: "Brent",
            data: slice.map((d) => d.brent),
            borderColor: theme.chartLine2,
            borderWidth: 1.4,
            borderDash: [3, 3],
            pointBackgroundColor: theme.chartLine2,
            pointBorderColor: theme.bg,
          },
        ],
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
            displayColors: true,
            boxPadding: 4,
            callbacks: {
              title: (items) => formatDateShort(items[0].label),
              label: (item) => item.dataset.label + "  $" + Number(item.parsed.y).toFixed(2),
            },
          },
        },
        scales: {
          x: {
            display: false,
          },
          y: {
            position: "right",
            grid: { color: theme.lineSoft, drawTicks: false },
            border: { display: false },
            ticks: {
              color: theme.fgFaint,
              font: { family: theme.fontMono, size: 10 },
              padding: 8,
              callback: (v) => "$" + Number(v).toFixed(0),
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
  }, [series]);

  return <canvas ref={ref} id="oil-chart"></canvas>;
}
