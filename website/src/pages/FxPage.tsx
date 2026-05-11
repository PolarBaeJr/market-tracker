import type { CSSProperties } from "react";
import {
  direction,
  formatRate,
  labelFor,
  positionPct,
} from "@/lib/marketData";
import { WindowRow } from "@/components/WindowRow";
import { FxHistoryPanel } from "@/components/FxHistoryPanel";
import { NewsPanel } from "@/components/NewsPanel";
import type { DashboardData, SeriesPoint } from "@/types";

type SliceStats = { min: number; max: number; avg: number; std: number };

function statsForSlice(series: SeriesPoint[], n: number): SliceStats {
  const slice = series.slice(-n).map((d) => d.cad_hkd);
  if (slice.length === 0) return { min: 0, max: 0, avg: 0, std: 0 };
  const min = Math.min(...slice);
  const max = Math.max(...slice);
  const avg = slice.reduce((a, b) => a + b, 0) / slice.length;
  const variance = slice.reduce((a, b) => a + (b - avg) ** 2, 0) / slice.length;
  return { min, max, avg, std: Math.sqrt(variance) };
}

type Props = {
  snapshot: DashboardData;
};

export function FxPage({ snapshot }: Props) {
  const { series, latest, windows } = snapshot;
  const today = latest.rates["HKD/CAD"];
  const yesterday = series[series.length - 2]?.cad_hkd ?? today;
  const deltaPct = ((today - yesterday) / yesterday) * 100;
  const dir = direction(deltaPct, 0.005);
  const sign = deltaPct > 0 ? "+" : deltaPct < 0 ? "−" : "";

  const usdCadToday = latest.rates["USD/CAD"];
  const usdCadYesterday = series[series.length - 2]?.usd_cad ?? usdCadToday;
  const usdDelta = ((usdCadToday - usdCadYesterday) / usdCadYesterday) * 100;
  const usdDir = direction(usdDelta, 0.005);

  const ranges = [7, 30, 90, 365];
  const stats = ranges.map((n) => ({ days: n, ...statsForSlice(series, n) }));

  return (
    <>
      <section className="page-hero">
        <div className="page-hero__row">
          <div>
            <div className="page-hero__eyebrow">HKD → CAD</div>
            <div className="page-hero__rate num">{formatRate(today, 5)}</div>
            <div className="page-hero__sub">
              <span className="hero__delta" data-direction={dir}>
                <svg className="hero__delta-arrow" viewBox="0 0 8 8" aria-hidden="true">
                  <path d="M4 1 L7 5 L1 5 Z" fill="currentColor" />
                </svg>
                <span>{sign}{Math.abs(deltaPct).toFixed(2)}%</span>
                <span className="hero__delta-context">vs yesterday</span>
              </span>
            </div>
          </div>
          <div className="page-hero__secondary">
            <div className="page-hero__eyebrow">USD → CAD</div>
            <div className="page-hero__rate page-hero__rate--sm num">{formatRate(usdCadToday, 4)}</div>
            <div className="page-hero__sub">
              <span className="hero__delta" data-direction={usdDir}>
                <span>{usdDelta > 0 ? "+" : "−"}{Math.abs(usdDelta).toFixed(2)}%</span>
                <span className="hero__delta-context">vs yesterday</span>
              </span>
            </div>
          </div>
        </div>

        <div className="hero__windows-section" style={{ marginTop: 28 }}>
          <div className="hero__windows-header">
            <span>BoC daily HKD/CAD windows</span>
            <span className="hero__windows-header-note">official rate, weekdays only</span>
          </div>
          <div className="hero__windows" role="list">
            {windows.map((w) => <WindowRow key={w.days} win={w} today={today} />)}
          </div>
        </div>
      </section>

      <FxHistoryPanel series={series} />

      <section className="panel">
        <header className="panel__head">
          <div className="panel__head-left">
            <h2 className="panel__title">Window statistics</h2>
            <p className="panel__sub">Min, max, average and volatility across each lookback.</p>
          </div>
        </header>
        <div className="stats-grid">
          {stats.map((s) => {
            const pos = positionPct(today, s.min, s.max);
            return (
              <div className="stat-card" key={s.days}>
                <div className="stat-card__label">{labelFor(s.days)}</div>
                <div className="stat-card__rows">
                  <div><span>Low</span><span className="num">{formatRate(s.min, 5)}</span></div>
                  <div><span>High</span><span className="num">{formatRate(s.max, 5)}</span></div>
                  <div><span>Average</span><span className="num">{formatRate(s.avg, 5)}</span></div>
                  <div><span>Volatility (σ)</span><span className="num">{(s.std * 10000).toFixed(1)} bp</span></div>
                </div>
                <div className="stat-card__position">
                  <div className="stat-card__position-bar">
                    <span style={{ "--pos": pos + "%" } as CSSProperties}></span>
                  </div>
                  <span className="stat-card__position-label num">{pos.toFixed(0)}% of range</span>
                </div>
              </div>
            );
          })}
        </div>
      </section>

      <NewsPanel
        news={(latest.news || []).filter((n) => /usd|cad|hkd/i.test(n.topic))}
        compact
        title="FX headlines"
        sub="Filtered to USD CAD and HKD topics."
      />
    </>
  );
}
