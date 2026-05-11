import { formatMoney, formatPct, formatRate, formatRelativeTime } from "@/lib/marketData";
import type { DashboardData, InstrumentBlock, Position } from "@/types";

function deltaClass(n: number | null | undefined): "up" | "down" | "flat" {
  if (n == null) return "flat";
  if (n > 0.005) return "up";
  if (n < -0.005) return "down";
  return "flat";
}

function PositionsTable({ positions }: { positions: Position[] }) {
  if (positions.length === 0) {
    return (
      <p className="panel__sub">
        No holdings configured. Edit{" "}
        <code>/var/lib/fx_monitor/instruments.toml</code> on the Pi and add a
        <code>[[holding]]</code> block, then restart the container.
      </p>
    );
  }
  return (
    <div className="positions-table" role="table">
      <div className="positions-table__head" role="row">
        <div role="columnheader">Instrument</div>
        <div role="columnheader">Shares</div>
        <div role="columnheader">Last</div>
        <div role="columnheader">Today</div>
        <div role="columnheader">Cost basis</div>
        <div role="columnheader">P/L</div>
        <div role="columnheader">P/L %</div>
        <div role="columnheader">Value (CAD)</div>
      </div>
      {positions.map((p) => (
        <div className="positions-table__row" role="row" key={p.instrument_id}>
          <div role="cell">
            <div className="positions-table__name">{p.display_name}</div>
            <div className="positions-table__sub">
              {p.kind} · {p.currency ?? "—"}
            </div>
          </div>
          <div className="num" role="cell">{p.shares.toLocaleString()}</div>
          <div className="num" role="cell">{formatRate(p.last_price, 2)}</div>
          <div className="num" role="cell" data-direction={deltaClass(p.day_change_pct)}>
            {formatPct(p.day_change_pct)}
          </div>
          <div className="num" role="cell">{formatMoney(p.cost_basis, 2)}</div>
          <div className="num" role="cell" data-direction={deltaClass(p.pl_native)}>
            {formatMoney(p.pl_native, 2)}
          </div>
          <div className="num" role="cell" data-direction={deltaClass(p.pl_pct)}>
            {formatPct(p.pl_pct)}
          </div>
          <div className="num" role="cell">
            {p.market_value_cad != null ? formatMoney(p.market_value_cad, 2) : "—"}
          </div>
        </div>
      ))}
    </div>
  );
}

function InstrumentCard({ inst }: { inst: InstrumentBlock }) {
  const price = inst.latest?.price;
  const prev = inst.prev_close?.close;
  const change =
    price != null && prev != null && prev !== 0 ? ((price - prev) / prev) * 100 : null;
  const high = inst.today_range?.high;
  const low = inst.today_range?.low;
  return (
    <div className="instrument-card">
      <div className="instrument-card__head">
        <div className="instrument-card__name">{inst.display_name}</div>
        <div className="instrument-card__meta">
          {inst.kind} · {inst.currency ?? "—"} ·{" "}
          <span className="instrument-card__source">{inst.source}</span>
        </div>
      </div>
      <div className="instrument-card__price num">{formatRate(price ?? null, 2)}</div>
      <div className="instrument-card__delta" data-direction={deltaClass(change)}>
        {formatPct(change)} <span className="instrument-card__delta-context">vs prev close</span>
      </div>
      <div className="instrument-card__range">
        <span>Today's range</span>
        <span className="num">
          {formatRate(low ?? null, 2)} – {formatRate(high ?? null, 2)}
        </span>
      </div>
      <div className="instrument-card__ts">
        {inst.latest ? formatRelativeTime(inst.latest.ts) : "no data"}
      </div>
    </div>
  );
}

export function PortfolioPage({ snapshot }: { snapshot: DashboardData }) {
  const portfolio = snapshot.portfolio ?? { positions: [], totals: { market_value_cad: null, cost_cad: null, pl_cad: null, pl_pct: null } };
  const instruments = snapshot.instruments ?? [];
  const totals = portfolio.totals;

  return (
    <>
      <section className="page-hero">
        <div className="page-hero__main">
          <div className="page-hero__primary">
            <div className="page-hero__eyebrow">Portfolio value (CAD)</div>
            <div className="page-hero__rate num">
              {totals.market_value_cad != null ? formatMoney(totals.market_value_cad, 2) : "—"}
            </div>
            <div className="page-hero__sub">
              <span className="hero__delta" data-direction={deltaClass(totals.pl_pct)}>
                <span>{formatMoney(totals.pl_cad, 2)} {formatPct(totals.pl_pct)}</span>
                <span className="hero__delta-context">unrealized P/L</span>
              </span>
            </div>
          </div>
          <div className="page-hero__secondary">
            <div className="page-hero__eyebrow">Cost basis (CAD)</div>
            <div className="page-hero__rate page-hero__rate--sm num">
              {totals.cost_cad != null ? formatMoney(totals.cost_cad, 2) : "—"}
            </div>
            <div className="page-hero__sub">
              <span className="hero__delta-context">{portfolio.positions.length} positions</span>
            </div>
          </div>
        </div>
      </section>

      <section className="panel">
        <header className="panel__head">
          <div className="panel__head-left">
            <h2 className="panel__title">Positions</h2>
            <p className="panel__sub">Latest prices, day change vs previous close, and P/L versus cost basis.</p>
          </div>
        </header>
        <PositionsTable positions={portfolio.positions} />
      </section>

      <section className="panel">
        <header className="panel__head">
          <div className="panel__head-left">
            <h2 className="panel__title">Watchlist</h2>
            <p className="panel__sub">
              Every tracked instrument, including those without an explicit holding.
            </p>
          </div>
        </header>
        <div className="instrument-grid">
          {instruments.length === 0 && (
            <p className="panel__sub">
              No instruments configured yet. Add{" "}
              <code>[[instrument]]</code> blocks to{" "}
              <code>/var/lib/fx_monitor/instruments.toml</code>.
            </p>
          )}
          {instruments.map((inst) => <InstrumentCard key={inst.id} inst={inst} />)}
        </div>
      </section>
    </>
  );
}
