export function cssVar(name: string, fallback: string): string {
  const v = getComputedStyle(document.documentElement).getPropertyValue(name).trim();
  return v || fallback;
}

export type ChartTheme = {
  fg: string;
  fgMuted: string;
  fgFaint: string;
  line: string;
  lineSoft: string;
  bg: string;
  bgElev: string;
  accent: string;
  chartLine: string;
  chartLine2: string;
  fontSans: string;
  fontMono: string;
};

export function makeChartTheme(): ChartTheme {
  return {
    fg: cssVar("--fg", "#f0f0ee"),
    fgMuted: cssVar("--fg-muted", "#aaa"),
    fgFaint: cssVar("--fg-faint", "#888"),
    line: cssVar("--line", "#333"),
    lineSoft: cssVar("--line-soft", "#222"),
    bg: cssVar("--bg", "#101012"),
    bgElev: cssVar("--bg-elev", "#1a1a1d"),
    accent: cssVar("--accent", "#5fd17a"),
    chartLine: cssVar("--chart-line", "#f0f0ee"),
    chartLine2: cssVar("--chart-line-2", "#d8a360"),
    fontSans: cssVar("--font-sans", "system-ui").replace(/^"+|"+$/g, ""),
    fontMono: cssVar("--font-mono", "monospace"),
  };
}
