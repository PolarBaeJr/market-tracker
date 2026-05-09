import { Hero } from "@/components/Hero";
import { FxHistoryPanel } from "@/components/FxHistoryPanel";
import { WisePanel } from "@/components/WisePanel";
import { OilPanel } from "@/components/OilPanel";
import { NewsPanel } from "@/components/NewsPanel";
import type { DashboardData } from "@/types";

type Props = {
  snapshot: DashboardData;
};

export function TodayPage({ snapshot }: Props) {
  const { series, latest, windows } = snapshot;
  const today = latest.rates["HKD/CAD"];
  const yesterday = series[series.length - 2]?.cad_hkd ?? today;

  const topNews = (latest.news || []).slice(0, 3);

  return (
    <>
      <Hero today={today} yesterday={yesterday} wise={latest.wise} windows={windows} />
      <FxHistoryPanel series={series} />
      <div className="row row--split">
        <WisePanel wise={latest.wise} wiseHigh={latest.wise_high} wiseTicks={latest.wise_ticks} />
        <OilPanel oil={latest.oil} series={series} />
      </div>
      <NewsPanel news={topNews} compact title="Recent headlines" sub="Top three. See the News tab for everything." />
    </>
  );
}
