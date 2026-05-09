import type { CSSProperties } from "react";
import { formatRate, labelFor, positionPct } from "@/lib/marketData";
import type { WindowStat } from "@/types";

type Props = {
  win: WindowStat;
  today: number;
};

export function WindowRow({ win, today }: Props) {
  const pos = positionPct(today, win.min, win.max);
  return (
    <div className="window-row" data-window={win.days} data-rank={win.rank ?? undefined} role="listitem">
      <span className="window-row__label">{labelFor(win.days)}</span>
      <div className="window-row__track">
        <span className="window-row__min num">{formatRate(win.min, 4)}</span>
        <div className="window-row__bar">
          <span className="window-row__bar-fill"></span>
          <span
            className="window-row__marker"
            style={{ "--pos": pos + "%" } as CSSProperties}
          ></span>
        </div>
        <span className="window-row__max num">{formatRate(win.max, 4)}</span>
      </div>
      <span className="window-row__today num">{formatRate(today, 5)}</span>
    </div>
  );
}
