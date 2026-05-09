import { useEffect, useState } from "react";
import { TopBar } from "@/components/TopBar";
import { Footnote } from "@/components/Footnote";
import { TodayPage } from "@/pages/TodayPage";
import { FxPage } from "@/pages/FxPage";
import { OilPage } from "@/pages/OilPage";
import { NewsPage } from "@/pages/NewsPage";
import { loadSnapshot, pickVerdict } from "@/lib/marketData";
import type { DashboardData } from "@/types";

type PageId = "today" | "fx" | "oil" | "news";

const PAGES: PageId[] = ["today", "fx", "oil", "news"];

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

export default function App() {
  const [snapshot, setSnapshot] = useState<DashboardData | null>(null);
  const [demo, setDemo] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [page, setPage] = useState<PageId>(() => {
    const hash = window.location.hash.replace("#", "");
    return (PAGES as string[]).includes(hash) ? (hash as PageId) : "today";
  });

  useEffect(() => {
    let cancelled = false;
    loadSnapshot()
      .then(({ snapshot, demo }) => {
        if (cancelled) return;
        setSnapshot(snapshot);
        setDemo(demo);
      })
      .catch((e: unknown) => {
        if (cancelled) return;
        setError(e instanceof Error ? e.message : String(e));
      });
    return () => {
      cancelled = true;
    };
  }, []);

  useEffect(() => {
    window.location.hash = page;
    window.scrollTo({ top: 0, behavior: "instant" });
  }, [page]);

  if (error) {
    return (
      <div className="app">
        <header className="topbar">
          <div className="topbar__brand">
            <span className="brand-mark" aria-hidden="true"></span>
            <span className="brand-name">Market Tracker</span>
          </div>
        </header>
        <main>
          <section className="hero">
            <div>
              <p className="panel__sub">Could not load snapshot.</p>
              <p className="num" style={{ color: "var(--negative)" }}>{error}</p>
            </div>
          </section>
        </main>
      </div>
    );
  }

  if (!snapshot) {
    return (
      <div className="app">
        <header className="topbar">
          <div className="topbar__brand">
            <span className="brand-mark" aria-hidden="true"></span>
            <span className="brand-name">Market Tracker</span>
          </div>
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
        {page === "fx" && <FxPage snapshot={snapshot} />}
        {page === "oil" && <OilPage snapshot={snapshot} />}
        {page === "news" && <NewsPage snapshot={snapshot} />}
      </main>
      <Footnote demo={demo} />
    </div>
  );
}
