package market

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"

	"github.com/PolarBaeJr/market-tracker/bot/internal/store"
)

type seriesPoint struct {
	Date          string   `json:"date"`
	HKDCAD        *float64 `json:"cad_hkd"` // legacy key name; the value is CAD per HKD
	USDCAD        *float64 `json:"usd_cad"`
	WTI           *float64 `json:"wti"`
	Brent         *float64 `json:"brent"`
	WiseMid       *float64 `json:"wise_mid"`
	WiseEffective *float64 `json:"wise_effective"`
}

type windowStat struct {
	Days      int      `json:"days"`
	Available int      `json:"available_days"`
	Min       *float64 `json:"min"`
	Max       *float64 `json:"max"`
	Rank      *string  `json:"rank"`
}

type instrumentBlock struct {
	ID              string           `json:"id"`
	Kind            string           `json:"kind"`
	Name            string           `json:"display_name"`
	Currency        *string          `json:"currency"`
	Source          string           `json:"source"`
	IncludeInDigest bool             `json:"include_in_digest"`
	Latest          *store.PriceTick `json:"latest"`
	TodayRange      *store.DayRange  `json:"today_range"`
	PrevClose       *store.Close     `json:"prev_close"`
	History         []store.Close    `json:"history"`
}

type dashboard struct {
	GeneratedAt string            `json:"generated_at"`
	Series      []seriesPoint     `json:"series"`
	Latest      any               `json:"latest"`
	Windows     []windowStat      `json:"windows"`
	Instruments []instrumentBlock `json:"instruments"`
	Portfolio   Portfolio         `json:"portfolio"`
}

// windowStats ranks today's value within rolling windows. Higher HKD/CAD is
// better because the user is buying CAD with HKD.
func windowStats(series []store.Point, today string, value *float64) []windowStat {
	var out []windowStat
	for _, days := range []int{7, 30, 90, 365} {
		w := windowStat{Days: days}
		add := func(v float64) {
			if w.Available == 0 {
				w.Min, w.Max = &v, &v
			}
			lo, hi := min(*w.Min, v), max(*w.Max, v)
			w.Min, w.Max = &lo, &hi
			w.Available++
		}
		seen := false
		for _, p := range series {
			if p.Date >= store.AddDays(today, -days) {
				add(p.Value)
				seen = seen || (value != nil && p.Value == *value)
			}
		}
		if value != nil {
			if !seen {
				add(*value)
			}
			rank := "median"
			if *value == *w.Max {
				rank = "best"
			} else if *value == *w.Min {
				rank = "worst"
			}
			w.Rank = &rank
		}
		out = append(out, w)
	}
	return out
}

// Export writes the dashboard JSON atomically.
func (m *Market) Export(path string) error {
	snaps, err := m.Store.Snapshots()
	if err != nil {
		return err
	}
	out := dashboard{GeneratedAt: store.Stamp(m.Now()), Series: []seriesPoint{}, Latest: struct{}{},
		Windows: []windowStat{}, Instruments: []instrumentBlock{}}
	price := func(q *store.OilQuote) *float64 {
		if q == nil {
			return nil
		}
		return q.Price
	}
	for _, s := range snaps {
		p := seriesPoint{Date: s.Day, HKDCAD: s.Rates.HKDCAD, USDCAD: s.Rates.USDCAD, WTI: price(s.Oil.WTI), Brent: price(s.Oil.Brent)}
		if s.Wise != nil {
			p.WiseMid, p.WiseEffective = s.Wise.MidRate, s.Wise.EffectiveRate
		}
		out.Series = append(out.Series, p)
	}
	day := m.Today()
	if len(snaps) > 0 {
		day = snaps[len(snaps)-1].Day
		latest, err := m.Store.Snapshot(day)
		if err != nil {
			return err
		}
		series, err := m.Store.HKDCADSeries()
		if err != nil {
			return err
		}
		out.Latest, out.Windows = latest, windowStats(series, day, latest.Rates.HKDCAD)
	}
	list, err := m.Store.Instruments(true)
	if err != nil {
		return err
	}
	for _, i := range list {
		b := instrumentBlock{ID: i.ID, Kind: i.Kind, Name: i.Name, Source: i.Source, IncludeInDigest: i.IncludeInDigest}
		if i.Currency != "" {
			b.Currency = &i.Currency
		}
		if b.Latest, err = m.Store.LatestPrice(i.ID); err != nil {
			return err
		}
		if b.TodayRange, err = m.Store.DayRange(i.ID, day); err != nil {
			return err
		}
		if b.PrevClose, err = m.Store.PreviousClose(i.ID, day); err != nil {
			return err
		}
		if b.History, err = m.Store.Closes(i.ID); err != nil {
			return err
		}
		if b.History == nil {
			b.History = []store.Close{}
		}
		out.Instruments = append(out.Instruments, b)
	}
	if out.Portfolio, err = m.Portfolio(day); err != nil {
		return err
	}
	raw, err := json.Marshal(out)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// QuoteText describes what amount HKD converts to right now.
func (m *Market) QuoteText(amount float64) (string, error) {
	snap, err := m.Store.Snapshot(m.Today())
	if err != nil {
		return "", err
	}
	if snap == nil {
		rates, err := m.Sources.Rates()
		if err != nil {
			return "", err
		}
		snap = &store.Snapshot{Rates: rates, Wise: m.Sources.Wise()}
	}
	out := fmt.Sprintf("BoC HKD/CAD unavailable for %g HKD.", amount)
	if v := snap.Rates.HKDCAD; v != nil {
		series, err := m.Store.HKDCADSeries()
		if err != nil {
			return "", err
		}
		best := ""
		for _, w := range windowStats(series, m.Today(), v) {
			if *w.Rank == "best" && w.Available >= w.Days {
				best = fmt.Sprintf(", best in %d days", w.Days)
			}
		}
		out = fmt.Sprintf("%g HKD = %.2f CAD at today's BoC HKD/CAD of %.5f%s.", amount, amount**v, *v, best)
	}
	if eff := snap.WiseEffective(); eff != nil {
		return out + fmt.Sprintf(" Wise's effective rate of %.5f would deliver %.2f CAD after fees.", *eff, amount**eff), nil
	}
	return out + " Wise quote unavailable.", nil
}
