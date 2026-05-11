import { direction } from "@/lib/marketData";
import { formatRate } from "@/lib/marketData";
import { WindowRow } from "@/components/WindowRow";
import type { Snapshot, WindowStat } from "@/types";

type Props = {
  today: number;
  yesterday: number;
  wise: Snapshot["wise"];
  windows: WindowStat[];
};

export function Hero({ today, yesterday, wise, windows }: Props) {
  const deltaAbs = today - yesterday;
  const deltaPct = (deltaAbs / yesterday) * 100;
  const dir = direction(deltaPct, 0.005);
  const sign = deltaPct > 0 ? "+" : deltaPct < 0 ? "−" : "";
  const deltaText = sign + Math.abs(deltaPct).toFixed(2) + "%";

  return (
    <section className="hero" aria-label="Today">
      <div className="hero__lede">
        <div className="hero__pair">
          <span className="hero__pair-from">HKD</span>
          <svg className="hero__pair-arrow" viewBox="0 0 24 12" aria-hidden="true">
            <path
              d="M2 6 L20 6 M14 1 L20 6 L14 11"
              fill="none"
              stroke="currentColor"
              strokeWidth="1.4"
              strokeLinecap="round"
              strokeLinejoin="round"
            />
          </svg>
          <span className="hero__pair-to">CAD</span>
        </div>

        <div className="hero__rate">
          <span className="hero__rate-value">{formatRate(today, 5)}</span>
        </div>

        <div className="hero__sub">
          <span className="hero__delta" data-direction={dir}>
            <svg className="hero__delta-arrow" viewBox="0 0 8 8" aria-hidden="true">
              <path d="M4 1 L7 5 L1 5 Z" fill="currentColor" />
            </svg>
            <span>{deltaText}</span>
            <span className="hero__delta-context">vs yesterday</span>
          </span>
          <span className="hero__sub-divider" aria-hidden="true">·</span>
          <span className="hero__wise-inline">
            Wise gives you{" "}
            <span className="num">{formatRate(wise.effective_rate, 5)}</span>
            {" "}after fees
          </span>
        </div>
      </div>

      <div className="hero__windows-section">
        <div className="hero__windows-header">
          <span>BoC daily HKD/CAD windows</span>
          <span className="hero__windows-header-note">official rate, weekdays only</span>
        </div>
        <div className="hero__windows" role="list">
          {windows.map((w) => (
            <WindowRow key={w.days} win={w} today={today} />
          ))}
        </div>
      </div>
    </section>
  );
}
