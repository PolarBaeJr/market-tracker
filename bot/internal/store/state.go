package store

import (
	"database/sql"
	"encoding/json"
	"errors"
	"time"
)

// Setting returns "" when key is unset.
func (s *Store) Setting(key string) (string, error) {
	var v sql.NullString
	err := s.db.QueryRow(`SELECT value FROM settings WHERE key=?`, key).Scan(&v)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	return v.String, err
}

func (s *Store) SetSetting(key, value string) error {
	_, err := s.db.Exec(`INSERT INTO settings (key, value) VALUES (?,?)
	  ON CONFLICT(key) DO UPDATE SET value=excluded.value`, key, value)
	return err
}

func (s *Store) DeleteSettings(keys ...string) error {
	for _, k := range keys {
		if _, err := s.db.Exec(`DELETE FROM settings WHERE key=?`, k); err != nil {
			return err
		}
	}
	return nil
}

// ----- alert history -----

type FiredAlert struct {
	Kind, Scope string
	Value       float64
}

// AlertFired reports whether an alert was already recorded in bucket.
func (s *Store) AlertFired(bucket, kind, scope string) (bool, error) {
	var n int
	err := s.db.QueryRow(`SELECT COUNT(*) FROM alerts_state WHERE ymd=? AND kind=? AND scope=?`, bucket, kind, scope).Scan(&n)
	return n > 0, err
}

func (s *Store) RecordAlert(bucket, kind, scope string, value float64) error {
	_, err := s.db.Exec(`INSERT OR IGNORE INTO alerts_state (ymd, kind, scope, value, fired_at) VALUES (?,?,?,?,?)`,
		bucket, kind, scope, value, Stamp(time.Now()))
	return err
}

// FiredExtremes returns the highest and lowest value ever fired for a scope.
func (s *Store) FiredExtremes(kind, scope string) (hi, lo *float64, err error) {
	err = s.db.QueryRow(`SELECT MAX(value), MIN(value) FROM alerts_state WHERE kind=? AND scope=?`, kind, scope).Scan(&hi, &lo)
	return hi, lo, err
}

// AlertsOn lists everything that fired on day, including hourly buckets.
func (s *Store) AlertsOn(day string) ([]FiredAlert, error) {
	return collect(s, func(r *sql.Rows, a *FiredAlert) error { return r.Scan(&a.Kind, &a.Scope, &a.Value) },
		`SELECT kind, scope, COALESCE(value,0) FROM alerts_state WHERE substr(ymd,1,10)=?`, day)
}

// ----- post claims -----

// Claim atomically reserves key and reports whether the caller won it. Each
// scheduled post claims its slot before sending, so a restart or a second
// process cannot send it again.
func (s *Store) Claim(key string) (bool, error) {
	if _, err := s.db.Exec(`DELETE FROM post_claims WHERE claimed_at<?`, Stamp(time.Now().AddDate(0, 0, -30))); err != nil {
		return false, err
	}
	return changed(s.db.Exec(`INSERT OR IGNORE INTO post_claims (key, claimed_at) VALUES (?,?)`, key, Stamp(time.Now())))
}

// Unclaim releases key after a post that definitely did not go out.
func (s *Store) Unclaim(key string) error {
	_, err := s.db.Exec(`DELETE FROM post_claims WHERE key=?`, key)
	return err
}

// ----- interactive state -----

// SavePages stores the rendered pages of a digest or hourly message.
func (s *Store) SavePages(token string, pages any) error {
	raw, err := json.Marshal(pages)
	if err != nil {
		return err
	}
	if _, err := s.db.Exec(`DELETE FROM paged_messages WHERE created_at<?`, Stamp(time.Now().AddDate(0, 0, -30))); err != nil {
		return err
	}
	_, err = s.db.Exec(`INSERT OR REPLACE INTO paged_messages (token, pages, created_at) VALUES (?,?,?)`,
		token, string(raw), Stamp(time.Now()))
	return err
}

// LoadPages decodes stored pages into out and reports whether they exist.
func (s *Store) LoadPages(token string, out any) (bool, error) {
	return s.loadJSON(out, `SELECT pages FROM paged_messages WHERE token=?`, token)
}

// SaveChoice stores a pending picker for one hour.
func (s *Store) SaveChoice(token, userID string, payload any) error {
	raw, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	_, err = s.db.Exec(`INSERT OR REPLACE INTO pending_choices (token, user_id, payload, created_at) VALUES (?,?,?,?)`,
		token, userID, string(raw), Stamp(time.Now()))
	return err
}

// LoadChoice decodes a pending picker into out and reports whether it is live.
func (s *Store) LoadChoice(token string, out any) (bool, error) {
	if _, err := s.db.Exec(`DELETE FROM pending_choices WHERE created_at<?`, Stamp(time.Now().Add(-time.Hour))); err != nil {
		return false, err
	}
	return s.loadJSON(out, `SELECT payload FROM pending_choices WHERE token=?`, token)
}

// TakeChoice removes a picker and reports whether this caller removed it, so a
// double click only acts once.
func (s *Store) TakeChoice(token string) (bool, error) {
	return changed(s.db.Exec(`DELETE FROM pending_choices WHERE token=?`, token))
}

func (s *Store) loadJSON(out any, query, arg string) (bool, error) {
	var raw string
	err := s.db.QueryRow(query, arg).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return true, json.Unmarshal([]byte(raw), out)
}
