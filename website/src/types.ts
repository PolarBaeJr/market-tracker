export type SeriesPoint = {
  date: string;
  cad_hkd: number;
  usd_cad: number;
  wti: number;
  brent: number;
  wise_mid: number | null;
  wise_effective: number | null;
};

export type WindowRank = "best" | "worst" | "median" | null;

export type WindowStat = {
  days: number;
  available_days: number;
  min: number;
  max: number;
  rank: WindowRank;
};

export type OilPoint = {
  price: number;
  prev_close: number;
  change_pct: number;
};

export type NewsItem = {
  topic: string;
  title: string;
  source: string;
  pub_date: string;
  link: string;
};

export type WiseTick = {
  ts: string;
  mid_rate: number | null;
  effective_rate: number | null;
  fee_hkd: number | null;
};

export type WiseHigh = {
  effective_rate: number;
  mid_rate: number | null;
  ts: string;
};

export type Snapshot = {
  timestamp: string;
  rates: Record<string, number>;
  oil: Record<string, OilPoint>;
  wise: {
    mid_rate: number;
    fee_hkd: number;
    send_amount_hkd: number;
    received_cad: number;
    effective_rate: number;
    is_mid_market: boolean;
    fetched_at: string;
  };
  wise_ticks?: WiseTick[];
  wise_high?: WiseHigh;
  news: NewsItem[];
};

export type DashboardData = {
  generated_at: string;
  series: SeriesPoint[];
  latest: Snapshot;
  windows: WindowStat[];
};

export type Verdict = {
  rank: "best";
  label: string;
};
