import { useMemo } from "react";
import { formatDateShort } from "@/lib/marketData";
import type { NewsItem } from "@/types";

type Props = {
  news: NewsItem[];
  compact?: boolean;
  title?: string;
  sub?: string;
};

export function NewsPanel({
  news,
  compact = false,
  title = "Headlines",
  sub = "Macro context, grouped by topic.",
}: Props) {
  const groups = useMemo(() => {
    const map = new Map<string, NewsItem[]>();
    for (const item of news) {
      const k = item.topic || "Other";
      if (!map.has(k)) map.set(k, []);
      map.get(k)!.push(item);
    }
    return [...map.entries()].map(([topic, items]) => ({ topic, items }));
  }, [news]);

  return (
    <section
      className={"panel panel--news" + (compact ? " panel--news-compact" : "")}
      aria-labelledby="news-heading"
    >
      <header className="panel__head">
        <div className="panel__head-left">
          <h2 id="news-heading" className="panel__title">{title}</h2>
          <p className="panel__sub">{sub}</p>
        </div>
      </header>
      {groups.length === 0 ? (
        <div className="news__loading">No headlines today.</div>
      ) : (
        <div className="news">
          {groups.map(({ topic, items }) => (
            <div className="news__group" key={topic}>
              <div className="news__group-head">
                <span>{topic}</span>
                <span className="news__group-count num">{items.length}</span>
              </div>
              <div className="news__list">
                {items.map((it, i) => (
                  <a key={i} className="news__item" href={it.link} target="_blank" rel="noopener">
                    <span className="news__item-date">{formatDateShort(it.pub_date)}</span>
                    <span>
                      <span className="news__item-title">{it.title}</span>
                      <span className="news__item-source">{it.source}</span>
                    </span>
                  </a>
                ))}
              </div>
            </div>
          ))}
        </div>
      )}
    </section>
  );
}
