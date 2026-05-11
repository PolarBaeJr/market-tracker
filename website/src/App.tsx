import { useEffect, useState } from "react";
import { TopBar } from "@/components/TopBar";
import { Footnote } from "@/components/Footnote";
import { TodayPage } from "@/pages/TodayPage";
import { FxPage } from "@/pages/FxPage";
import { OilPage } from "@/pages/OilPage";
import { NewsPage } from "@/pages/NewsPage";
import { PortfolioPage } from "@/pages/PortfolioPage";
import { loadSnapshot, pickVerdict } from "@/lib/marketData";
import type { DashboardData } from "@/types";

type PageId = "today" | "portfolio" | "fx" | "oil" | "news";

const PAGES: PageId[] = ["today", "portfolio", "fx", "oil", "news"];

function Nav({
  active,
  onChange,
  counts,
}: {
  active: PageId;
  onChange: (id: PageId) => void;
  counts: { news: number };
}) {
  const tabs: Array<{ id: PageId; label: string; count?: number }> = [
    { id: "today", label: "Today" },
    { id: "portfolio", label: "Portfolio" },
    { id: "fx", label: "FX" },
    { id: "oil", label: "Oil" },
    { id: "news", label: "News", count: counts.news },
  ];
  return (
    <nav className="nav" role="tablist" aria-label="Sections">
      {tabs.map((t) => (
        <button
          key={t.id}
          role="tab"
          aria-selected={active === t.id}
          className="nav__tab"
          onClick={() => onChange(t.id)}
        >
          <span>{t.label}</span>
          {t.count != null && <span className="nav__count num">{t.count}</span>}
        </button>
      ))}
    </nav>
  );
}

function Brand() {
  return (
    <div className="topbar__brand">
      <span className="brand-mark" aria-hidden="true"></span>
      <span className="brand-name">Market Tracker</span>
    </div>
  );
}

function EmptyState({ message }: { message: string }) {
  return (
    <div className="app">
      <header className="topbar"><Brand /></header>
      <main>
        <section className="hero">
          <div>
            <div className="hero__pair">No data</div>
            <p className="page-hero__blurb">{message}</p>
            <p className="page-hero__blurb" style={{ marginTop: 12 }}>
              Refresh the snapshot from the website folder:
            </p>
            <pre className="num" style={{
              marginTop: 8,
              padding: "12px 14px",
              background: "var(--bg-elev)",
              border: "1px solid var(--line)",
              borderRadius: "var(--radius-sm)",
              color: "var(--fg)",
              fontSize: "var(--type-sm)",
            }}>python3 build_data.py</pre>
            <p className="panel__sub" style={{ marginTop: 12 }}>
              The bot must have run for at least a few days so there are snapshots in <code>~/fx_monitor/snapshots/</code>.
            </p>
          </div>
        </section>
      </main>
    </div>
  );
}

export default function App() {
  const [snapshot, setSnapshot] = useState<DashboardData | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [page, setPage] = useState<PageId>(() => {
    const hash = window.location.hash.replace("#", "");
    return (PAGES as string[]).includes(hash) ? (hash as PageId) : "today";
  });

  useEffect(() => {
    let cancelled = false;
    const refresh = () => {
      loadSnapshot()
        .then(({ snapshot }) => {
          if (cancelled) return;
          setSnapshot(snapshot);
          setError(null);
        })
        .catch((e: unknown) => {
          if (cancelled) return;
          // Soft-fail on background refresh: keep showing the last good snapshot.
          if (!snapshot) setError(e instanceof Error ? e.message : String(e));
        });
    };
    refresh();
    const id = window.setInterval(refresh, 15 * 60 * 1000);
    return () => {
      cancelled = true;
      window.clearInterval(id);
    };
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);

  useEffect(() => {
    window.location.hash = page;
    window.scrollTo({ top: 0, behavior: "instant" });
  }, [page]);

  if (error) return <EmptyState message={error} />;

  if (!snapshot) {
    return (
      <div className="app">
        <header className="topbar">
          <Brand />
          <span className="topbar__updated">
            <span className="topbar__updated-label">Loading</span>
          </span>
        </header>
      </div>
    );
  }

  const { generated_at, latest, windows } = snapshot;
  const verdict = pickVerdict(windows);
  const counts = { news: (latest.news || []).length };

  return (
    <div className="app">
      <TopBar generatedAt={generated_at} verdict={verdict} />
      <Nav active={page} onChange={setPage} counts={counts} />
      <main>
        {page === "today" && <TodayPage snapshot={snapshot} />}
        {page === "portfolio" && <PortfolioPage snapshot={snapshot} />}
        {page === "fx" && <FxPage snapshot={snapshot} />}
        {page === "oil" && <OilPage snapshot={snapshot} />}
        {page === "news" && <NewsPage snapshot={snapshot} />}
      </main>
      <Footnote />
    </div>
  );
}
