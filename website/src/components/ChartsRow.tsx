import {
  CartesianGrid,
  Line,
  LineChart,
  ResponsiveContainer,
  Tooltip,
  XAxis,
  YAxis,
} from "recharts";
import { Card, CardContent, CardHeader, CardTitle } from "@/components/ui/card";
import { formatDate, formatRate } from "@/lib/format";
import type { SeriesPoint } from "@/types";

type Props = {
  series: SeriesPoint[];
};

type TipPayload = {
  payload: SeriesPoint;
  value: number;
  name: string;
  color: string;
}[];

function FxTooltip({
  active,
  payload,
  label,
}: {
  active?: boolean;
  payload?: TipPayload;
  label?: string;
}) {
  if (!active || !payload?.length) return null;
  return (
    <div className="rounded-md border border-border bg-popover px-3 py-2 font-mono text-xs text-popover-foreground shadow-md">
      <div className="text-muted-foreground">{label && formatDate(label)}</div>
      {payload.map((p) => (
        <div key={p.name} className="tabular-nums" style={{ color: p.color }}>
          {p.name} {formatRate(p.value, p.name === "HKD/CAD" ? 5 : 2)}
        </div>
      ))}
    </div>
  );
}

export function ChartsRow({ series }: Props) {
  const fxData = series.filter((s) => s.cad_hkd !== null);
  const oilData = series.filter((s) => s.wti !== null || s.brent !== null);

  return (
    <div className="grid gap-4 lg:grid-cols-2">
      <Card>
        <CardHeader className="pb-2">
          <CardTitle className="text-sm font-medium text-muted-foreground">
            HKD / CAD
          </CardTitle>
        </CardHeader>
        <CardContent>
          <div className="h-64">
            <ResponsiveContainer width="100%" height="100%">
              <LineChart data={fxData} margin={{ top: 8, right: 12, left: 0, bottom: 0 }}>
                <CartesianGrid stroke="hsl(var(--border))" strokeDasharray="2 4" vertical={false} />
                <XAxis
                  dataKey="date"
                  tick={{ fill: "hsl(var(--muted-foreground))", fontSize: 11 }}
                  tickFormatter={formatDate}
                  axisLine={false}
                  tickLine={false}
                  minTickGap={32}
                />
                <YAxis
                  tick={{ fill: "hsl(var(--muted-foreground))", fontSize: 11 }}
                  domain={["auto", "auto"]}
                  axisLine={false}
                  tickLine={false}
                  width={60}
                  tickFormatter={(v: number) => v.toFixed(4)}
                />
                <Tooltip content={<FxTooltip />} />
                <Line
                  type="monotone"
                  dataKey="cad_hkd"
                  name="HKD/CAD"
                  stroke="hsl(var(--chart-1))"
                  strokeWidth={1.75}
                  dot={false}
                  isAnimationActive={false}
                  connectNulls
                />
              </LineChart>
            </ResponsiveContainer>
          </div>
        </CardContent>
      </Card>

      <Card>
        <CardHeader className="pb-2">
          <CardTitle className="text-sm font-medium text-muted-foreground">
            WTI and Brent
          </CardTitle>
        </CardHeader>
        <CardContent>
          <div className="h-64">
            <ResponsiveContainer width="100%" height="100%">
              <LineChart data={oilData} margin={{ top: 8, right: 12, left: 0, bottom: 0 }}>
                <CartesianGrid stroke="hsl(var(--border))" strokeDasharray="2 4" vertical={false} />
                <XAxis
                  dataKey="date"
                  tick={{ fill: "hsl(var(--muted-foreground))", fontSize: 11 }}
                  tickFormatter={formatDate}
                  axisLine={false}
                  tickLine={false}
                  minTickGap={32}
                />
                <YAxis
                  tick={{ fill: "hsl(var(--muted-foreground))", fontSize: 11 }}
                  domain={["auto", "auto"]}
                  axisLine={false}
                  tickLine={false}
                  width={40}
                />
                <Tooltip content={<FxTooltip />} />
                <Line
                  type="monotone"
                  dataKey="wti"
                  name="WTI"
                  stroke="hsl(var(--chart-1))"
                  strokeWidth={1.75}
                  dot={false}
                  isAnimationActive={false}
                  connectNulls
                />
                <Line
                  type="monotone"
                  dataKey="brent"
                  name="Brent"
                  stroke="hsl(var(--chart-2))"
                  strokeWidth={1.75}
                  dot={false}
                  isAnimationActive={false}
                  connectNulls
                />
              </LineChart>
            </ResponsiveContainer>
          </div>
        </CardContent>
      </Card>
    </div>
  );
}
