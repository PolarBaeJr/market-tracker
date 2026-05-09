export type SeriesPoint = {
  date: string;
  // build_data.py emits this key as `cad_hkd` but the value is the HKD/CAD rate.
  cad_hkd: number;
  usd_cad: number;
  wti: number;
  brent: number;
  wise_mid: number | null;
  wise_effective: number | null;
};

export type WindowStat = {
  days: number;
  available_days: number;
  min: number | null;
  max: number | null;
  rank: "best" | "worst" | "median" | null;
};

export type Snapshot = {
  timestamp: string;
  rates: Record<string, number>;
  oil: Record<string, { price: number; prev_close: number; change_pct: number }>;
  wise: {
    mid_rate?: number;
    fee_hkd?: number | null;
    send_amount_hkd?: number;
    received_cad?: number | null;
    effective_rate?: number | null;
    is_mid_market?: boolean;
    fetched_at?: string;
  };
  news: Array<{ topic: string; title: string; source: string; pub_date: string; link: string }>;
  windows: WindowStat[];
};

export type DashboardData = {
  generated_at: string;
  series: SeriesPoint[];
  latest: Snapshot;
  windows: WindowStat[];
};
