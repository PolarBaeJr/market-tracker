import { useEffect, useMemo, useRef, useState } from "react";
import { formatDateShort } from "@/lib/marketData";
import type { DashboardData } from "@/types";

type Topic = { id: string; label: string; count: number };

function TopicSelect({
  value,
  onChange,
  topics,
}: {
  value: string;
  onChange: (id: string) => void;
  topics: Topic[];
}) {
  const [open, setOpen] = useState(false);
  const ref = useRef<HTMLDivElement | null>(null);

  useEffect(() => {
    function handler(e: MouseEvent) {
      if (ref.current && !ref.current.contains(e.target as Node)) setOpen(false);
    }
    document.addEventListener("click", handler);
    return () => document.removeEventListener("click", handler);
  }, []);

  return (
    <div className={"topic-select" + (open ? " is-open" : "")} ref={ref}>
      <button
        className="topic-select__trigger"
        onClick={() => setOpen((v) => !v)}
        aria-haspopup="listbox"
        aria-expanded={open}
      >
        <span className="topic-select__label">Topic</span>
        <span className="topic-select__value">{value}</span>
        <svg className="topic-select__caret" viewBox="0 0 10 6" aria-hidden="true">
          <path
            d="M1 1 L5 5 L9 1"
            fill="none"
            stroke="currentColor"
            strokeWidth="1.5"
            strokeLinecap="round"
            strokeLinejoin="round"
          />
        </svg>
      </button>
      {open && (
        <div className="topic-select__menu" role="listbox">
          {topics.map((t) => (
            <button
              key={t.id}
              className="topic-select__item"
              role="option"
              aria-selected={value === t.label}
              onClick={() => {
                onChange(t.id);
                setOpen(false);
              }}
            >
              <span>{t.label}</span>
              <span className="topic-select__count num">{t.count}</span>
            </button>
          ))}
        </div>
      )}
    </div>
  );
}

type Props = {
  snapshot: DashboardData;
};

export function NewsPage({ snapshot }: Props) {
  const news = snapshot.latest.news || [];
  const [topic, setTopic] = useState("all");

  const knownBuckets = ["USD CAD", "Oil", "HKD"];
  const counts = useMemo(() => {
    const c: Record<string, number> = { all: news.length, other: 0 };
    knownBuckets.forEach((b) => (c[b] = 0));
    for (const n of news) {
      if (knownBuckets.includes(n.topic)) c[n.topic]++;
      else c.other++;
    }
    return c;
  }, [news]);

  const topics: Topic[] = [
    { id: "all", label: "All topics", count: counts.all },
    { id: "USD CAD", label: "USD CAD", count: counts["USD CAD"] || 0 },
    { id: "Oil", label: "Oil", count: counts["Oil"] || 0 },
    { id: "HKD", label: "HKD", count: counts["HKD"] || 0 },
    { id: "other", label: "Other", count: counts.other },
  ];

  const filtered = useMemo(() => {
    if (topic === "all") return news;
    if (topic === "other") return news.filter((n) => !knownBuckets.includes(n.topic));
    return news.filter((n) => n.topic === topic);
  }, [news, topic]);

  const selectedLabel = topics.find((t) => t.id === topic)?.label || "All topics";

  return (
    <>
      <section className="page-hero page-hero--news">
        <div className="page-hero__row">
          <div>
            <div className="page-hero__eyebrow">Headlines</div>
            <div className="page-hero__title">{filtered.length} {filtered.length === 1 ? "story" : "stories"}</div>
            <p className="page-hero__blurb">Macro context that might move HKD/CAD or oil. Filter by topic to drill in.</p>
          </div>
          <div className="page-hero__actions">
            <TopicSelect value={selectedLabel} onChange={setTopic} topics={topics} />
          </div>
        </div>
      </section>

      <section className="panel news-page">
        {filtered.length === 0 ? (
          <div className="news__loading">No stories under this topic.</div>
        ) : (
          <ol className="news-list">
            {filtered.map((n, i) => (
              <li key={i} className="news-list__item">
                <a href={n.link} target="_blank" rel="noopener" className="news-list__link">
                  <span className="news-list__date num">{formatDateShort(n.pub_date)}</span>
                  <span className="news-list__topic">{n.topic}</span>
                  <span className="news-list__title">{n.title}</span>
                  <span className="news-list__source">{n.source}</span>
                </a>
              </li>
            ))}
          </ol>
        )}
      </section>
    </>
  );
}
