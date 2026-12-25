package store

import (
	"database/sql"
	"time"
)

type Instrument struct {
	ID              string
	Kind            string
	Source          string
	Symbol          string
	Name            string
	Currency        string
	IncludeInDigest bool
	Enabled         bool
}

type Holding struct {
	Instrument
	Shares    float64
	CostBasis float64
}

const instrumentCols = `i.id, i.kind, i.source, i.symbol, i.display_name, COALESCE(i.currency,''), i.include_in_digest, i.enabled`

func (i *Instrument) dest() []any {
	return []any{&i.ID, &i.Kind, &i.Source, &i.Symbol, &i.Name, &i.Currency, &i.IncludeInDigest, &i.Enabled}
}

func scanInstrument(r *sql.Rows, i *Instrument) error { return r.Scan(i.dest()...) }

func nullable(v string) any {
	if v == "" {
		return nil
	}
	return v
}

func (s *Store) Instruments(enabledOnly bool) ([]Instrument, error) {
	q := `SELECT ` + instrumentCols + ` FROM instruments i`
	if enabledOnly {
		q += ` WHERE i.enabled=1`
	}
	return collect(s, scanInstrument, q+` ORDER BY i.kind, i.display_name`)
}

// Instrument returns nil when id is unknown.
func (s *Store) Instrument(id string) (*Instrument, error) {
	return first(s, scanInstrument, `SELECT `+instrumentCols+` FROM instruments i WHERE i.id=?`, id)
}

func (s *Store) SaveInstrument(i Instrument) error {
	_, err := s.db.Exec(`INSERT INTO instruments
	  (id, kind, source, symbol, display_name, currency, include_in_digest, enabled, updated_at)
	  VALUES (?,?,?,?,?,?,?,?,?)
	  ON CONFLICT(id) DO UPDATE SET kind=excluded.kind, source=excluded.source, symbol=excluded.symbol,
	    display_name=excluded.display_name, currency=excluded.currency,
	    include_in_digest=excluded.include_in_digest, enabled=excluded.enabled, updated_at=excluded.updated_at`,
		i.ID, i.Kind, i.Source, i.Symbol, i.Name, nullable(i.Currency), i.IncludeInDigest, i.Enabled, Stamp(time.Now()))
	return err
}

func changed(res sql.Result, err error) (bool, error) {
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n > 0, err
}

// DeleteInstrument removes an instrument; history and holdings cascade.
func (s *Store) DeleteInstrument(id string) (bool, error) {
	return changed(s.db.Exec(`DELETE FROM instruments WHERE id=?`, id))
}

func (s *Store) SetInstrumentEnabled(id string, on bool) (bool, error) {
	return changed(s.db.Exec(`UPDATE instruments SET enabled=? WHERE id=?`, on, id))
}

// Holdings lists positions in enabled instruments.
func (s *Store) Holdings() ([]Holding, error) {
	return collect(s, func(r *sql.Rows, h *Holding) error {
		return r.Scan(append(h.dest(), &h.Shares, &h.CostBasis)...)
	}, `SELECT `+instrumentCols+`, h.shares, h.cost_basis
	    FROM holdings h JOIN instruments i ON i.id=h.instrument_id
	    WHERE i.enabled=1 ORDER BY i.kind, i.display_name`)
}

func (s *Store) SaveHolding(id string, shares, cost float64, notes string) error {
	_, err := s.db.Exec(`INSERT INTO holdings (instrument_id, shares, cost_basis, notes) VALUES (?,?,?,?)
	  ON CONFLICT(instrument_id) DO UPDATE SET shares=excluded.shares,
	    cost_basis=excluded.cost_basis, notes=excluded.notes`, id, shares, cost, nullable(notes))
	return err
}

func (s *Store) DeleteHolding(id string) (bool, error) {
	return changed(s.db.Exec(`DELETE FROM holdings WHERE instrument_id=?`, id))
}

// Quote is a fetched price. Everything except Price and TS is optional.
type Quote struct {
	Price                   float64
	TS                      string
	Open, High, Low, Volume *float64
}

// SaveQuotes writes a price tick, day's OHLC and the fetch time per instrument id.
func (s *Store) SaveQuotes(day string, fetched time.Time, quotes map[string]Quote) error {
	return s.tx(func(tx *sql.Tx) error {
		for id, q := range quotes {
			// The instrument may have been removed while quotes were in flight.
			var n int
			if err := tx.QueryRow(`SELECT COUNT(*) FROM instruments WHERE id=?`, id).Scan(&n); err != nil {
				return err
			}
			if n == 0 {
				continue
			}
			if _, err := tx.Exec(`INSERT OR REPLACE INTO price_ticks (instrument_id, ts, price) VALUES (?,?,?)`,
				id, q.TS, q.Price); err != nil {
				return err
			}
			if _, err := tx.Exec(`INSERT INTO daily_close (instrument_id, date, open, high, low, close, volume)
			  VALUES (?,?,?,?,?,?,?)
			  ON CONFLICT(instrument_id, date) DO UPDATE SET
			    open=COALESCE(excluded.open, daily_close.open),
			    high=COALESCE(MAX(daily_close.high, excluded.high), excluded.high, daily_close.high),
			    low=COALESCE(MIN(daily_close.low, excluded.low), excluded.low, daily_close.low),
			    close=excluded.close,
			    volume=COALESCE(excluded.volume, daily_close.volume)`,
				id, day, q.Open, q.High, q.Low, q.Price, q.Volume); err != nil {
				return err
			}
			if _, err := tx.Exec(`INSERT OR REPLACE INTO price_fetches (instrument_id, fetched_at) VALUES (?,?)`,
				id, Stamp(fetched)); err != nil {
				return err
			}
		}
		return nil
	})
}

type PriceTick struct {
	TS    string  `json:"ts"`
	Price float64 `json:"price"`
}

func scanTick(r *sql.Rows, t *PriceTick) error { return r.Scan(&t.TS, &t.Price) }

func (s *Store) LatestPrice(id string) (*PriceTick, error) {
	return first(s, scanTick, `SELECT ts, price FROM price_ticks WHERE instrument_id=? ORDER BY ts DESC LIMIT 1`, id)
}

// PriceFetched is when the latest price was fetched, or "" if not recorded.
func (s *Store) PriceFetched(id string) (string, error) {
	v, err := first(s, func(r *sql.Rows, v *string) error { return r.Scan(v) },
		`SELECT fetched_at FROM price_fetches WHERE instrument_id=?`, id)
	if err != nil || v == nil {
		return "", err
	}
	return *v, nil
}

type DayRange struct {
	First   float64 `json:"first"`
	Last    float64 `json:"last"`
	High    float64 `json:"high"`
	Low     float64 `json:"low"`
	FirstTS string  `json:"first_ts"`
	LastTS  string  `json:"last_ts"`
	Count   int     `json:"count"`
}

// DayRange summarises day's ticks, or returns nil when there are none.
func (s *Store) DayRange(id, day string) (*DayRange, error) {
	ticks, err := collect(s, scanTick, `SELECT ts, price FROM price_ticks
	  WHERE instrument_id=? AND ts>=? AND ts<? ORDER BY ts`,
		id, day+"T00:00:00", AddDays(day, 1)+"T00:00:00")
	if err != nil || len(ticks) == 0 {
		return nil, err
	}
	a, z := ticks[0], ticks[len(ticks)-1]
	r := &DayRange{First: a.Price, Last: z.Price, High: a.Price, Low: a.Price, FirstTS: a.TS, LastTS: z.TS, Count: len(ticks)}
	for _, t := range ticks {
		r.High, r.Low = max(r.High, t.Price), min(r.Low, t.Price)
	}
	return r, nil
}

type Close struct {
	Date  string  `json:"date"`
	Close float64 `json:"close"`
	High  float64 `json:"-"`
	Low   float64 `json:"-"`
}

func scanClose(r *sql.Rows, c *Close) error { return r.Scan(&c.Date, &c.Close, &c.High, &c.Low) }

const closeQuery = `SELECT date, close, COALESCE(high, close), COALESCE(low, close)
  FROM daily_close WHERE instrument_id=? AND close IS NOT NULL`

// Closes returns the full daily history in date order.
func (s *Store) Closes(id string) ([]Close, error) {
	return collect(s, scanClose, closeQuery+` ORDER BY date`, id)
}

// CloseOn returns day's row, or nil.
func (s *Store) CloseOn(id, day string) (*Close, error) {
	return first(s, scanClose, closeQuery+` AND date=?`, id, day)
}

// ClosesBefore returns daily history strictly before day.
func (s *Store) ClosesBefore(id, day string) ([]Close, error) {
	return collect(s, scanClose, closeQuery+` AND date<? ORDER BY date`, id, day)
}

// PreviousClose is the last close before day, falling back to the last earlier tick.
func (s *Store) PreviousClose(id, day string) (*Close, error) {
	c, err := first(s, scanClose, closeQuery+` AND date<? ORDER BY date DESC LIMIT 1`, id, day)
	if err != nil || c != nil {
		return c, err
	}
	t, err := first(s, scanTick, `SELECT ts, price FROM price_ticks WHERE instrument_id=? AND ts<?
	  ORDER BY ts DESC LIMIT 1`, id, day+"T00:00:00")
	if err != nil || t == nil {
		return nil, err
	}
	return &Close{Date: t.TS[:min(10, len(t.TS))], Close: t.Price}, nil
}
