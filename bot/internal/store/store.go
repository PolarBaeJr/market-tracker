// Package store is the SQLite layer. The schema is unchanged from the original
// Python bot, so an existing market.db opens without a migration.
package store

import (
	"database/sql"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"time"

	_ "modernc.org/sqlite"
)

const schema = `
CREATE TABLE IF NOT EXISTS snapshots (
  date TEXT PRIMARY KEY,
  timestamp TEXT NOT NULL,
  usd_cad REAL, hkd_cad REAL, cad_usd REAL, cad_hkd REAL,
  rates_date TEXT,
  wti_price REAL, wti_prev_close REAL, wti_change_pct REAL, wti_as_of TEXT,
  brent_price REAL, brent_prev_close REAL, brent_change_pct REAL, brent_as_of TEXT,
  wise_mid_rate REAL, wise_effective_rate REAL, wise_fee_hkd REAL,
  wise_send_amount_hkd REAL, wise_received_cad REAL,
  wise_is_mid_market INTEGER, wise_fetched_at TEXT,
  wise_high_effective REAL, wise_high_mid REAL, wise_high_ts TEXT,
  source TEXT
);
CREATE TABLE IF NOT EXISTS news (
  date TEXT NOT NULL,
  position INTEGER NOT NULL,
  topic TEXT, title TEXT, source TEXT, pub_date TEXT, link TEXT,
  PRIMARY KEY (date, position)
);
CREATE TABLE IF NOT EXISTS wise_ticks (
  ts TEXT PRIMARY KEY,
  date TEXT NOT NULL,
  mid_rate REAL, effective_rate REAL, fee_hkd REAL
);
CREATE INDEX IF NOT EXISTS idx_news_date ON news(date);
CREATE INDEX IF NOT EXISTS idx_wise_ticks_date ON wise_ticks(date);
CREATE TABLE IF NOT EXISTS instruments (
  id TEXT PRIMARY KEY,
  kind TEXT NOT NULL,
  source TEXT NOT NULL,
  symbol TEXT NOT NULL,
  display_name TEXT NOT NULL,
  currency TEXT,
  config TEXT,
  include_in_digest INTEGER NOT NULL DEFAULT 1,
  enabled INTEGER NOT NULL DEFAULT 1,
  updated_at TEXT
);
CREATE TABLE IF NOT EXISTS price_ticks (
  instrument_id TEXT NOT NULL,
  ts TEXT NOT NULL,
  price REAL NOT NULL,
  PRIMARY KEY (instrument_id, ts),
  FOREIGN KEY (instrument_id) REFERENCES instruments(id) ON DELETE CASCADE
);
CREATE INDEX IF NOT EXISTS idx_price_ticks_instrument_ts ON price_ticks(instrument_id, ts);
CREATE TABLE IF NOT EXISTS daily_close (
  instrument_id TEXT NOT NULL,
  date TEXT NOT NULL,
  open REAL, high REAL, low REAL, close REAL, volume REAL,
  PRIMARY KEY (instrument_id, date),
  FOREIGN KEY (instrument_id) REFERENCES instruments(id) ON DELETE CASCADE
);
-- When each price was last fetched. price_ticks.ts can be the trade time, which
-- is legitimately old while a market is closed.
CREATE TABLE IF NOT EXISTS price_fetches (
  instrument_id TEXT PRIMARY KEY,
  fetched_at TEXT NOT NULL,
  FOREIGN KEY (instrument_id) REFERENCES instruments(id) ON DELETE CASCADE
);
CREATE TABLE IF NOT EXISTS holdings (
  instrument_id TEXT PRIMARY KEY,
  shares REAL NOT NULL,
  cost_basis REAL NOT NULL,
  notes TEXT,
  FOREIGN KEY (instrument_id) REFERENCES instruments(id) ON DELETE CASCADE
);
CREATE TABLE IF NOT EXISTS settings (key TEXT PRIMARY KEY, value TEXT);
CREATE TABLE IF NOT EXISTS pending_choices (
  token TEXT PRIMARY KEY,
  user_id TEXT,
  payload TEXT NOT NULL,
  created_at TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS alerts_state (
  ymd TEXT NOT NULL,
  kind TEXT NOT NULL,
  scope TEXT NOT NULL,
  value REAL,
  fired_at TEXT,
  PRIMARY KEY (ymd, kind, scope)
);
-- Embeds behind the Prev/Next buttons on digest and hourly messages.
CREATE TABLE IF NOT EXISTS paged_messages (
  token TEXT PRIMARY KEY,
  pages TEXT NOT NULL,
  created_at TEXT NOT NULL
);
`

type Store struct {
	db   *sql.DB
	path string
}

// Open opens (creating if needed) the database at path.
func Open(path string) (*Store, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, err
	}
	// Immediate transactions take the write lock up front. A deferred one that
	// reads first fails with "database is locked" instead of waiting its turn
	// when another process, such as a CLI command, is writing.
	q := url.Values{"_pragma": {"busy_timeout(5000)", "journal_mode(WAL)", "foreign_keys(1)"}, "_txlock": {"immediate"}}
	db, err := sql.Open("sqlite", (&url.URL{Scheme: "file", Opaque: (&url.URL{Path: path}).EscapedPath(), RawQuery: q.Encode()}).String())
	if err != nil {
		return nil, err
	}
	// A single connection serialises writers inside the process. Callers must
	// finish reading one result set before starting another query.
	db.SetMaxOpenConns(1)
	if _, err := db.Exec(schema); err != nil {
		db.Close()
		return nil, fmt.Errorf("open %s: %w", path, err)
	}
	return &Store{db: db, path: path}, nil
}

func (s *Store) Close() error { return s.db.Close() }

// Path is the database file location.
func (s *Store) Path() string { return s.path }

const dayLayout = "2006-01-02"

// Stamp formats t as UTC ISO-8601 with a fixed width, so that string order
// matches time order and matches rows written by the Python version.
func Stamp(t time.Time) string {
	return t.UTC().Format("2006-01-02T15:04:05.000000-07:00")
}

// Day formats t's calendar date in its own location.
func Day(t time.Time) string { return t.Format(dayLayout) }

// ParseDay parses YYYY-MM-DD.
func ParseDay(day string) (time.Time, error) { return time.Parse(dayLayout, day) }

// AddDays shifts a YYYY-MM-DD date by n days.
func AddDays(day string, n int) string {
	t, err := ParseDay(day)
	if err != nil {
		return day
	}
	return Day(t.AddDate(0, 0, n))
}

func collect[T any](s *Store, scan func(*sql.Rows, *T) error, query string, args ...any) ([]T, error) {
	rows, err := s.db.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []T
	for rows.Next() {
		var v T
		if err := scan(rows, &v); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

// first returns nil when the query yields no rows.
func first[T any](s *Store, scan func(*sql.Rows, *T) error, query string, args ...any) (*T, error) {
	all, err := collect(s, scan, query, args...)
	if err != nil || len(all) == 0 {
		return nil, err
	}
	return &all[0], nil
}

func (s *Store) tx(fn func(*sql.Tx) error) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := fn(tx); err != nil {
		return err
	}
	return tx.Commit()
}
