// Package market holds the bot's domain logic: collecting data, spotting new
// highs and lows, valuing the portfolio and exporting the dashboard file.
package market

import (
	"errors"
	"fmt"
	"log/slog"
	"os"
	"strings"
	"time"

	"github.com/BurntSushi/toml"

	"github.com/PolarBaeJr/market-tracker/bot/internal/sources"
	"github.com/PolarBaeJr/market-tracker/bot/internal/store"
)

type Market struct {
	Store   *store.Store
	Sources *sources.Client
	Loc     *time.Location
	// Now is replaceable in tests.
	Now func() time.Time
}

func New(s *store.Store, c *sources.Client, loc *time.Location) *Market {
	return &Market{Store: s, Sources: c, Loc: loc, Now: time.Now}
}

// LocalNow is the current time in the bot's time zone.
func (m *Market) LocalNow() time.Time { return m.Now().In(m.Loc) }

// Today is the current local date as YYYY-MM-DD.
func (m *Market) Today() string { return store.Day(m.LocalNow()) }

// RunDaily takes the full daily snapshot: rates, oil, Wise and news.
func (m *Market) RunDaily() error {
	today := m.Today()
	existing, err := m.Store.Snapshot(today)
	if err != nil {
		return err
	}
	rates, err := m.Sources.Rates()
	if err != nil {
		slog.Warn("rates fetch failed", "err", err)
	}
	snap := &store.Snapshot{
		Day: today, Timestamp: store.Stamp(m.Now()),
		Rates: rates, Oil: m.Sources.Oil(), Wise: m.Sources.Wise(), News: m.Sources.News(2),
	}
	if snap.Rates.HKDCAD == nil && snap.Oil.WTI == nil && snap.Oil.Brent == nil && existing == nil {
		return errors.New("rates and oil both unavailable; no snapshot written")
	}
	// A rerun (every container start does one) must not erase what the day
	// already has when a source is down.
	if existing != nil {
		snap.WiseHigh = existing.WiseHigh
		if snap.Rates.HKDCAD == nil {
			snap.Rates = existing.Rates
		}
		if snap.Oil.WTI == nil {
			snap.Oil.WTI = existing.Oil.WTI
		}
		if snap.Oil.Brent == nil {
			snap.Oil.Brent = existing.Oil.Brent
		}
		if snap.Wise == nil {
			snap.Wise = existing.Wise
		}
		if len(snap.News) == 0 {
			snap.News = existing.News
		}
	}
	if err := m.Store.SaveSnapshot(snap); err != nil {
		return err
	}
	slog.Info("daily snapshot saved", "day", today, "news", len(snap.News), "wise", snap.Wise != nil)
	return m.recordWise(today, snap.Wise)
}

// TickFX refreshes oil and Wise on today's snapshot. It does nothing until the
// daily run has created one.
func (m *Market) TickFX() error {
	today := m.Today()
	ok, err := m.Store.HasSnapshot(today)
	if err != nil || !ok {
		return err
	}
	if err := m.Store.UpdateOil(today, m.Sources.Oil()); err != nil {
		return err
	}
	w := m.Sources.Wise()
	if w == nil {
		return nil
	}
	if err := m.Store.UpdateWise(today, w); err != nil {
		return err
	}
	return m.recordWise(today, w)
}

func same(a, b *float64) bool {
	if a == nil || b == nil {
		return a == b
	}
	return *a == *b
}

// recordWise appends a tick when the quote moved and raises the day's high.
func (m *Market) recordWise(day string, w *store.WiseQuote) error {
	if w == nil {
		return nil
	}
	snap, err := m.Store.Snapshot(day)
	if err != nil || snap == nil {
		return err
	}
	var last store.WiseTick
	if n := len(snap.WiseTicks); n > 0 {
		last = snap.WiseTicks[n-1]
	}
	ts := store.Stamp(m.Now())
	if w.FetchedAt != nil {
		ts = *w.FetchedAt
	}
	if last.TS == "" || !same(last.EffectiveRate, w.EffectiveRate) || !same(last.MidRate, w.MidRate) {
		if err := m.Store.AddWiseTick(day, store.WiseTick{TS: ts, MidRate: w.MidRate, EffectiveRate: w.EffectiveRate, FeeHKD: w.FeeHKD}); err != nil {
			return err
		}
	}
	if w.EffectiveRate == nil {
		return nil
	}
	if h := snap.WiseHigh; h == nil || h.EffectiveRate == nil || *w.EffectiveRate > *h.EffectiveRate {
		return m.Store.UpdateWiseHigh(day, store.WiseHigh{EffectiveRate: w.EffectiveRate, MidRate: w.MidRate, TS: &ts})
	}
	return nil
}

// TickInstruments fetches a price for every enabled instrument.
func (m *Market) TickInstruments() error {
	list, err := m.Store.Instruments(true)
	if err != nil {
		return err
	}
	symbols := map[string][]string{}
	for _, i := range list {
		symbols[i.Source] = append(symbols[i.Source], i.Symbol)
	}
	fetched := map[string]map[string]store.Quote{}
	for source, syms := range symbols {
		fetched[source] = m.Sources.Quotes(source, syms)
	}
	quotes := map[string]store.Quote{}
	for _, i := range list {
		q, ok := fetched[i.Source][i.Symbol]
		if !ok {
			q, ok = fetched[i.Source][strings.ToLower(i.Symbol)]
		}
		if ok {
			quotes[i.ID] = q
		}
	}
	slog.Info("instrument tick", "updated", len(quotes), "tracked", len(list))
	return m.Store.SaveQuotes(m.Today(), m.Now(), quotes)
}

// Backfill imports up to days of historical BoC rates. Existing rows are kept
// unless force is set.
func (m *Market) Backfill(days int, force bool) (written, skipped int, err error) {
	today := m.Today()
	obs, err := m.Sources.RatesBetween(store.AddDays(today, -days), today)
	if err != nil {
		return 0, 0, err
	}
	src := "boc-backfill"
	for _, r := range obs {
		day := *r.Date
		t, err := store.ParseDay(day)
		if err != nil {
			continue
		}
		exists, err := m.Store.HasSnapshot(day)
		if err != nil {
			return written, skipped, err
		}
		if exists && !force {
			skipped++
			continue
		}
		if err := m.Store.SaveSnapshot(&store.Snapshot{Day: day, Timestamp: store.Stamp(t), Rates: r, Source: &src}); err != nil {
			return written, skipped, err
		}
		written++
	}
	return written, skipped, nil
}

// SyncConfig loads instruments and holdings from TOML and makes the database
// match: missing instruments are disabled and missing holdings are removed.
func (m *Market) SyncConfig(raw []byte) (int, error) {
	var cfg struct {
		Instrument []struct {
			ID       string `toml:"id"`
			Kind     string `toml:"kind"`
			Source   string `toml:"source"`
			Symbol   string `toml:"symbol"`
			Name     string `toml:"display_name"`
			Currency string `toml:"currency"`
			Digest   *bool  `toml:"include_in_digest"`
			Enabled  *bool  `toml:"enabled"`
		} `toml:"instrument"`
		Holding []struct {
			Instrument string  `toml:"instrument"`
			Shares     float64 `toml:"shares"`
			CostBasis  float64 `toml:"cost_basis"`
			Notes      string  `toml:"notes"`
		} `toml:"holding"`
	}
	if err := toml.Unmarshal(raw, &cfg); err != nil {
		return 0, err
	}
	keep := map[string]bool{}
	for _, i := range cfg.Instrument {
		if i.ID == "" || i.Source == "" || i.Symbol == "" {
			return 0, fmt.Errorf("instrument %q needs id, source and symbol", i.ID)
		}
		keep[i.ID] = true
		if err := m.Store.SaveInstrument(store.Instrument{
			ID: i.ID, Kind: i.Kind, Source: i.Source, Symbol: i.Symbol, Name: i.Name, Currency: i.Currency,
			IncludeInDigest: i.Digest == nil || *i.Digest, Enabled: i.Enabled == nil || *i.Enabled,
		}); err != nil {
			return 0, err
		}
	}
	held := map[string]bool{}
	for _, h := range cfg.Holding {
		held[h.Instrument] = true
		if err := m.Store.SaveHolding(h.Instrument, h.Shares, h.CostBasis, h.Notes); err != nil {
			return 0, fmt.Errorf("holding %s: %w", h.Instrument, err)
		}
	}
	holdings, err := m.Store.Holdings()
	if err != nil {
		return 0, err
	}
	for _, h := range holdings {
		if !held[h.ID] {
			if _, err := m.Store.DeleteHolding(h.ID); err != nil {
				return 0, err
			}
		}
	}
	all, err := m.Store.Instruments(true)
	if err != nil {
		return 0, err
	}
	for _, i := range all {
		if !keep[i.ID] {
			if _, err := m.Store.SetInstrumentEnabled(i.ID, false); err != nil {
				return 0, err
			}
		}
	}
	return len(cfg.Instrument), nil
}

// SeedIfEmpty syncs from path on first boot, creating it from example if
// needed. After that the database is authoritative.
func (m *Market) SeedIfEmpty(path string, example []byte) error {
	list, err := m.Store.Instruments(false)
	if err != nil || len(list) > 0 {
		return err
	}
	raw, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		raw = example
		err = os.WriteFile(path, example, 0o644)
	}
	if err != nil {
		return err
	}
	n, err := m.SyncConfig(raw)
	slog.Info("seeded instruments", "count", n, "from", path)
	return err
}
