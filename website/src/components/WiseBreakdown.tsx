import { Card, CardContent, CardHeader, CardTitle } from "@/components/ui/card";
import { formatRate } from "@/lib/format";
import type { Snapshot } from "@/types";

type Props = {
  wise: Snapshot["wise"];
};

export function WiseBreakdown({ wise }: Props) {
  if (!wise || wise.mid_rate === undefined || wise.mid_rate === null) {
    return null;
  }

  const hasFee =
    wise.fee_hkd !== null &&
    wise.fee_hkd !== undefined &&
    wise.received_cad !== null &&
    wise.received_cad !== undefined &&
    wise.effective_rate !== null &&
    wise.effective_rate !== undefined;

  const mid = wise.mid_rate!;
  const eff = wise.effective_rate;

  let leftPct = 0;
  let rightPct = 100;
  if (hasFee && eff != null) {
    const lo = Math.min(mid, eff);
    const hi = Math.max(mid, eff);
    const range = hi - lo;
    if (range > 0) {
      const padded = range * 0.5;
      const axisLo = lo - padded;
      const axisHi = hi + padded;
      const axisRange = axisHi - axisLo;
      leftPct = ((eff - axisLo) / axisRange) * 100;
      rightPct = ((mid - axisLo) / axisRange) * 100;
    }
  }

  return (
    <Card>
      <CardHeader className="pb-2">
        <CardTitle className="text-sm font-medium text-muted-foreground">
          Wise transfer
        </CardTitle>
      </CardHeader>
      <CardContent className="space-y-4">
        {hasFee ? (
          <p className="font-mono text-sm tabular-nums text-foreground">
            Send{" "}
            <span className="text-foreground">
              {wise.send_amount_hkd?.toLocaleString()} HKD
            </span>
            <span className="text-muted-foreground"> , fee </span>
            <span>{formatRate(wise.fee_hkd, 2)} HKD</span>
            <span className="text-muted-foreground"> , receive </span>
            <span>{formatRate(wise.received_cad, 2)} CAD</span>
          </p>
        ) : (
          <p className="font-mono text-sm tabular-nums text-muted-foreground">
            Mid-market only, fee data unavailable.
          </p>
        )}

        <div className="space-y-2">
          <div className="flex justify-between text-xs text-muted-foreground">
            <span>effective</span>
            <span>mid-market</span>
          </div>
          <div className="relative h-1.5 rounded-full bg-secondary">
            {hasFee && eff != null && (
              <>
                <div
                  className="absolute top-1/2 h-3 w-0.5 -translate-x-1/2 -translate-y-1/2 rounded-full bg-foreground/70"
                  style={{ left: `${leftPct}%` }}
                />
                <div
                  className="absolute top-1/2 h-3 w-0.5 -translate-x-1/2 -translate-y-1/2 rounded-full bg-foreground"
                  style={{ left: `${rightPct}%` }}
                />
              </>
            )}
          </div>
          <div className="flex justify-between font-mono text-xs tabular-nums">
            <span className="text-foreground/80">
              {formatRate(eff)}
            </span>
            <span className="text-foreground">{formatRate(mid)}</span>
          </div>
        </div>
      </CardContent>
    </Card>
  );
}
