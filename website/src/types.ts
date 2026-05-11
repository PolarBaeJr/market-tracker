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

export type InstrumentBlock = {
  id: string;
  kind: string | null;
  display_name: string;
  currency: string | null;
  source: string;
  include_in_digest: boolean;
  latest: { ts: string; price: number } | null;
  today_range: {
    first: number; last: number; high: number; low: number;
    first_ts: string; last_ts: string; count: number;
  } | null;
  prev_close: { date: string; close: number } | null;
  history: { date: string; close: number }[];
};

export type Position = {
  instrument_id: string;
  display_name: string;
  kind: string | null;
  currency: string | null;
  shares: number;
  cost_basis: number;
  last_price: number | null;
  last_ts: string | null;
  prev_close: number | null;
  day_change_pct: number | null;
  market_value: number | null;
  market_value_cad: number | null;
  cost_total: number;
  pl_native: number | null;
  pl_pct: number | null;
  fx_to_cad: number | null;
};

export type PortfolioData = {
  positions: Position[];
  totals: {
    market_value_cad: number | null;
    cost_cad: number | null;
    pl_cad: number | null;
    pl_pct: number | null;
  };
};

export type DashboardData = {
  generated_at: string;
  series: SeriesPoint[];
  latest: Snapshot;
  windows: WindowStat[];
  instruments?: InstrumentBlock[];
  portfolio?: PortfolioData;
};

export type Verdict = {
  rank: "best";
  label: string;
};
