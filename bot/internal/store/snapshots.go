package store

import (
	"database/sql"
	"encoding/json"
	"time"
)

// JSON tags below are the dashboard's contract (website/src/types.ts).

type Rates struct {
	Date   *string  `json:"date,omitempty"`
	USDCAD *float64 `json:"USD/CAD,omitempty"`
	HKDCAD *float64 `json:"HKD/CAD,omitempty"`
	CADUSD *float64 `json:"CAD/USD,omitempty"`
	CADHKD *float64 `json:"CAD/HKD,omitempty"`
}

type OilQuote struct {
	Price     *float64 `json:"price"`
	PrevClose *float64 `json:"prev_close"`
	ChangePct *float64 `json:"change_pct"`
	AsOf      *string  `json:"as_of"`
}

type Oil struct {
	WTI   *OilQuote `json:"WTI,omitempty"`
	Brent *OilQuote `json:"Brent,omitempty"`
}

type WiseQuote struct {
	MidRate       *float64 `json:"mid_rate"`
	EffectiveRate *float64 `json:"effective_rate"`
	FeeHKD        *float64 `json:"fee_hkd"`
	SendAmountHKD *float64 `json:"send_amount_hkd"`
	ReceivedCAD   *float64 `json:"received_cad"`
	IsMidMarket   *bool    `json:"is_mid_market"`
	FetchedAt     *string  `json:"fetched_at"`
}

type NewsItem struct {
	Topic   string `json:"topic"`
	Title   string `json:"title"`
	Source  string `json:"source"`
	PubDate string `json:"pub_date"`
	Link    string `json:"link"`
}

type WiseTick struct {
	TS            string   `json:"ts"`
	MidRate       *float64 `json:"mid_rate"`
	EffectiveRate *float64 `json:"effective_rate"`
	FeeHKD        *float64 `json:"fee_hkd"`
}

type WiseHigh struct {
	EffectiveRate *float64 `json:"effective_rate"`
	MidRate       *float64 `json:"mid_rate"`
	TS            *string  `json:"ts"`
}

// Snapshot is one day's FX/oil/Wise/news state.
type Snapshot struct {
	Day       string     `json:"-"`
	Timestamp string     `json:"timestamp"`
	Rates     Rates      `json:"rates"`
	Oil       Oil        `json:"oil"`
	Wise      *WiseQuote `json:"wise"`
	News      []NewsItem `json:"news"`
	Source    *string    `json:"source,omitempty"`
	WiseTicks []WiseTick `json:"wise_ticks,omitempty"`
	WiseHigh  *WiseHigh  `json:"wise_high,omitempty"`
}

// MarshalJSON writes empty containers rather than null for missing sections.
func (s Snapshot) MarshalJSON() ([]byte, error) {
	type plain Snapshot
	out := struct {
		plain
		Wise any        `json:"wise"`
		News []NewsItem `json:"news"`
	}{plain: plain(s), Wise: struct{}{}, News: s.News}
	if s.Wise != nil {
		out.Wise = s.Wise
	}
	if out.News == nil {
		out.News = []NewsItem{}
	}
	return json.Marshal(out)
}

// WiseEffective returns the current effective rate, or nil.
func (s *Snapshot) WiseEffective() *float64 {
	if s == nil || s.Wise == nil {
		return nil
	}
	return s.Wise.EffectiveRate
}

const snapshotCols = `date, timestamp, usd_cad, hkd_cad, cad_usd, cad_hkd, rates_date,
  wti_price, wti_prev_close, wti_change_pct, wti_as_of,
  brent_price, brent_prev_close, brent_change_pct, brent_as_of,
  wise_mid_rate, wise_effective_rate, wise_fee_hkd, wise_send_amount_hkd,
  wise_received_cad, wise_is_mid_market, wise_fetched_at,
  wise_high_effective, wise_high_mid, wise_high_ts, source`

func scanSnapshot(r *sql.Rows, s *Snapshot) error {
	var wti, brent OilQuote
	var wise WiseQuote
	var high WiseHigh
	if err := r.Scan(&s.Day, &s.Timestamp,
		&s.Rates.USDCAD, &s.Rates.HKDCAD, &s.Rates.CADUSD, &s.Rates.CADHKD, &s.Rates.Date,
		&wti.Price, &wti.PrevClose, &wti.ChangePct, &wti.AsOf,
		&brent.Price, &brent.PrevClose, &brent.ChangePct, &brent.AsOf,
		&wise.MidRate, &wise.EffectiveRate, &wise.FeeHKD, &wise.SendAmountHKD,
		&wise.ReceivedCAD, &wise.IsMidMarket, &wise.FetchedAt,
		&high.EffectiveRate, &high.MidRate, &high.TS, &s.Source); err != nil {
		return err
	}
	if wti.Price != nil {
		s.Oil.WTI = &wti
	}
	if brent.Price != nil {
		s.Oil.Brent = &brent
	}
	if wise != (WiseQuote{}) {
		s.Wise = &wise
	}
	if high.EffectiveRate != nil || high.TS != nil {
		s.WiseHigh = &high
	}
	return nil
}

// fill loads news and Wise ticks for a snapshot row.
func (s *Store) fill(snap *Snapshot, err error) (*Snapshot, error) {
	if err != nil || snap == nil {
		return nil, err
	}
	snap.News, err = collect(s, func(r *sql.Rows, n *NewsItem) error {
		return r.Scan(&n.Topic, &n.Title, &n.Source, &n.PubDate, &n.Link)
	}, `SELECT COALESCE(topic,''), COALESCE(title,''), COALESCE(source,''),
	      COALESCE(pub_date,''), COALESCE(link,'') FROM news WHERE date=? ORDER BY position`, snap.Day)
	if err != nil {
		return nil, err
	}
	snap.WiseTicks, err = collect(s, func(r *sql.Rows, t *WiseTick) error {
		return r.Scan(&t.TS, &t.MidRate, &t.EffectiveRate, &t.FeeHKD)
	}, `SELECT ts, mid_rate, effective_rate, fee_hkd FROM wise_ticks WHERE date=? ORDER BY ts`, snap.Day)
	return snap, err
}

// Snapshot returns the row for day with news and ticks, or nil.
func (s *Store) Snapshot(day string) (*Snapshot, error) {
	return s.fill(first(s, scanSnapshot, `SELECT `+snapshotCols+` FROM snapshots WHERE date=?`, day))
}

// PreviousSnapshot returns the latest row strictly before day, or nil.
func (s *Store) PreviousSnapshot(day string) (*Snapshot, error) {
	return s.fill(first(s, scanSnapshot,
		`SELECT `+snapshotCols+` FROM snapshots WHERE date<? ORDER BY date DESC LIMIT 1`, day))
}

// Snapshots returns every row in date order, without news or ticks.
func (s *Store) Snapshots() ([]Snapshot, error) {
	return collect(s, scanSnapshot, `SELECT `+snapshotCols+` FROM snapshots ORDER BY date`)
}

// HasSnapshot reports whether a row exists for day.
func (s *Store) HasSnapshot(day string) (bool, error) {
	var n int
	err := s.db.QueryRow(`SELECT COUNT(*) FROM snapshots WHERE date=?`, day).Scan(&n)
	return n > 0, err
}

// SaveSnapshot replaces the row (and news) for snap.Day and adds any ticks.
func (s *Store) SaveSnapshot(snap *Snapshot) error {
	wti, brent, wise, high := &OilQuote{}, &OilQuote{}, &WiseQuote{}, &WiseHigh{}
	if snap.Oil.WTI != nil {
		wti = snap.Oil.WTI
	}
	if snap.Oil.Brent != nil {
		brent = snap.Oil.Brent
	}
	if snap.Wise != nil {
		wise = snap.Wise
	}
	if snap.WiseHigh != nil {
		high = snap.WiseHigh
	}
	return s.tx(func(tx *sql.Tx) error {
		if _, err := tx.Exec(`INSERT OR REPLACE INTO snapshots (`+snapshotCols+`)
		  VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
			snap.Day, snap.Timestamp,
			snap.Rates.USDCAD, snap.Rates.HKDCAD, snap.Rates.CADUSD, snap.Rates.CADHKD, snap.Rates.Date,
			wti.Price, wti.PrevClose, wti.ChangePct, wti.AsOf,
			brent.Price, brent.PrevClose, brent.ChangePct, brent.AsOf,
			wise.MidRate, wise.EffectiveRate, wise.FeeHKD, wise.SendAmountHKD,
			wise.ReceivedCAD, wise.IsMidMarket, wise.FetchedAt,
			high.EffectiveRate, high.MidRate, high.TS, snap.Source); err != nil {
			return err
		}
		if _, err := tx.Exec(`DELETE FROM news WHERE date=?`, snap.Day); err != nil {
			return err
		}
		for i, n := range snap.News {
			if _, err := tx.Exec(`INSERT INTO news (date, position, topic, title, source, pub_date, link)
			  VALUES (?,?,?,?,?,?,?)`, snap.Day, i, n.Topic, n.Title, n.Source, n.PubDate, n.Link); err != nil {
				return err
			}
		}
		for _, t := range snap.WiseTicks {
			if _, err := tx.Exec(`INSERT OR IGNORE INTO wise_ticks (ts, date, mid_rate, effective_rate, fee_hkd)
			  VALUES (?,?,?,?,?)`, t.TS, snap.Day, t.MidRate, t.EffectiveRate, t.FeeHKD); err != nil {
				return err
			}
		}
		return nil
	})
}

// AddWiseTick records an intraday Wise quote.
func (s *Store) AddWiseTick(day string, t WiseTick) error {
	_, err := s.db.Exec(`INSERT OR IGNORE INTO wise_ticks (ts, date, mid_rate, effective_rate, fee_hkd)
	  VALUES (?,?,?,?,?)`, t.TS, day, t.MidRate, t.EffectiveRate, t.FeeHKD)
	return err
}

// UpdateWise refreshes the live quote on an existing row.
func (s *Store) UpdateWise(day string, w *WiseQuote) error {
	_, err := s.db.Exec(`UPDATE snapshots SET wise_mid_rate=?, wise_effective_rate=?, wise_fee_hkd=?,
	  wise_send_amount_hkd=?, wise_received_cad=?, wise_is_mid_market=?, wise_fetched_at=?, timestamp=?
	  WHERE date=?`, w.MidRate, w.EffectiveRate, w.FeeHKD, w.SendAmountHKD, w.ReceivedCAD,
		w.IsMidMarket, w.FetchedAt, Stamp(time.Now()), day)
	return err
}

// UpdateWiseHigh records a new high-water mark for the day.
func (s *Store) UpdateWiseHigh(day string, h WiseHigh) error {
	_, err := s.db.Exec(`UPDATE snapshots SET wise_high_effective=?, wise_high_mid=?, wise_high_ts=? WHERE date=?`,
		h.EffectiveRate, h.MidRate, h.TS, day)
	return err
}

// UpdateOil refreshes whichever oil series are present in o.
func (s *Store) UpdateOil(day string, o Oil) error {
	for prefix, q := range map[string]*OilQuote{"wti": o.WTI, "brent": o.Brent} {
		if q == nil {
			continue
		}
		if _, err := s.db.Exec(`UPDATE snapshots SET `+prefix+`_price=?, `+prefix+`_prev_close=?, `+
			prefix+`_change_pct=?, `+prefix+`_as_of=? WHERE date=?`,
			q.Price, q.PrevClose, q.ChangePct, q.AsOf, day); err != nil {
			return err
		}
	}
	return nil
}

// Point is a dated value.
type Point struct {
	Date  string
	Value float64
}

// HKDCADSeries is the BoC HKD/CAD history in date order.
func (s *Store) HKDCADSeries() ([]Point, error) {
	return collect(s, func(r *sql.Rows, p *Point) error { return r.Scan(&p.Date, &p.Value) },
		`SELECT date, hkd_cad FROM snapshots WHERE hkd_cad IS NOT NULL ORDER BY date`)
}

// LatestRate returns the newest BoC rate from currency to CAD, or nil.
func (s *Store) LatestRate(currency string) (*float64, error) {
	var col string
	switch currency {
	case "", "CAD":
		one := 1.0
		return &one, nil
	case "USD":
		col = "usd_cad"
	case "HKD":
		col = "hkd_cad"
	default:
		return nil, nil
	}
	return first(s, func(r *sql.Rows, v *float64) error { return r.Scan(v) },
		`SELECT `+col+` FROM snapshots WHERE `+col+` IS NOT NULL ORDER BY date DESC LIMIT 1`)
}

// WiseExtremes returns the best and worst effective rate before day.
func (s *Store) WiseExtremes(day string) (hi, lo *float64, err error) {
	err = s.db.QueryRow(`SELECT MAX(effective_rate), MIN(effective_rate) FROM wise_ticks
	  WHERE date<? AND effective_rate IS NOT NULL`, day).Scan(&hi, &lo)
	return hi, lo, err
}

// PriorWiseEffective returns the last effective rate from a day before day.
func (s *Store) PriorWiseEffective(day string) (*float64, error) {
	return first(s, func(r *sql.Rows, v *float64) error { return r.Scan(v) },
		`SELECT wise_effective_rate FROM snapshots WHERE date<? AND wise_effective_rate IS NOT NULL
		 ORDER BY date DESC LIMIT 1`, day)
}

const recordedDays = `SELECT date FROM (SELECT date FROM snapshots UNION SELECT date FROM daily_close)`

func scanDay(r *sql.Rows, d *string) error { return r.Scan(d) }

// DaysBefore lists up to limit days with data before day, newest first.
func (s *Store) DaysBefore(day string, limit int) ([]string, error) {
	return collect(s, scanDay, recordedDays+` WHERE date<? ORDER BY date DESC LIMIT ?`, day, limit)
}

// DayAfter is the first day with data after day and before end, or "".
func (s *Store) DayAfter(day, end string) (string, error) {
	d, err := first(s, scanDay, recordedDays+` WHERE date>? AND date<? ORDER BY date LIMIT 1`, day, end)
	if err != nil || d == nil {
		return "", err
	}
	return *d, nil
}
