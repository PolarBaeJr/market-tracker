import { useMemo } from "react";
import { formatRelativeTime } from "@/lib/marketData";
import type { Verdict } from "@/types";

type Props = {
  generatedAt: string;
  verdict: Verdict | null;
};

export function TopBar({ generatedAt, verdict }: Props) {
  const updated = useMemo(() => formatRelativeTime(generatedAt), [generatedAt]);
  return (
    <header className="topbar">
      <div className="topbar__brand">
        <span className="brand-mark" aria-hidden="true"></span>
        <span className="brand-name">Market Tracker</span>
      </div>
      <div className="topbar__meta">
        {verdict && (
          <span className="topbar__verdict" data-rank={verdict.rank}>
            <span className="topbar__verdict-dot" aria-hidden="true"></span>
            <span>{verdict.label}</span>
          </span>
        )}
        <span className="topbar__updated">
          <span className="topbar__updated-label">Updated</span>
          <span className="topbar__updated-value">{updated}</span>
        </span>
      </div>
    </header>
  );
}
