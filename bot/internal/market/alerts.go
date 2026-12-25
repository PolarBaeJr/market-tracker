package market

import (
	"math"
	"strings"

	"github.com/PolarBaeJr/market-tracker/bot/internal/store"
)

// Alert kinds as stored in alerts_state.
const (
	NewHigh        = "new_high"
	NewLow         = "new_low"
	Retreat        = "retreat"
	BelowYesterday = "below_yesterday"
)

// A retreat fires once Wise falls this fraction below today's high.
const wiseRetreat = 0.001

const (
	scopeWiseAllTime   = "wise_effective_alltime"
	scopeWiseRetreat   = "wise_effective_retreat"
	scopeWiseYesterday = "wise_effective_below_yesterday"
)

// Windows are ordered most significant first: an all-time high implies all of
// the shorter ones, so only the first match is reported. Zero means unbounded.
var windows = []struct {
	name, label string
	days        int
}{
	{"alltime", "all-time", 0},
	{"365d", "365-day", 365},
	{"90d", "90-day", 90},
	{"30d", "30-day", 30},
	{"7d", "7-day", 7},
}

type alert struct {
	bucket, kind, scope string
	value               float64
}

// Detect records every new high, low or retreat and returns how many fired.
func (m *Market) Detect() (int, error) {
	today := m.Today()
	snap, err := m.Store.Snapshot(today)
	if err != nil {
		return 0, err
	}
	var found []alert
	if snap != nil {
		if v := snap.Rates.HKDCAD; v != nil {
			series, err := m.Store.HKDCADSeries()
			if err != nil {
				return 0, err
			}
			var hist []store.Close
			for _, p := range series {
				if p.Date < today {
					hist = append(hist, store.Close{Date: p.Date, High: p.Value, Low: p.Value})
				}
			}
			found = append(found, m.extremes(today, "hkd_cad_", *v, hist)...)
		}
		wise, err := m.wiseAlerts(today, snap)
		if err != nil {
			return 0, err
		}
		found = append(found, wise...)
	}
	list, err := m.Store.Instruments(true)
	if err != nil {
		return 0, err
	}
	for _, i := range list {
		latest, err := m.Store.LatestPrice(i.ID)
		if err != nil {
			return 0, err
		}
		if latest == nil {
			continue
		}
		hist, err := m.Store.ClosesBefore(i.ID, today)
		if err != nil {
			return 0, err
		}
		for _, a := range m.extremes(today, "inst:"+i.ID+":", latest.Price, hist) {
			hi, lo, err := m.Store.FiredExtremes(a.kind, a.scope)
			if err != nil {
				return 0, err
			}
			if (a.kind == NewHigh && hi != nil && a.value <= *hi) || (a.kind == NewLow && lo != nil && a.value >= *lo) {
				continue
			}
			found = append(found, a)
		}
	}
	fired := 0
	for _, a := range found {
		done, err := m.Store.AlertFired(a.bucket, a.kind, a.scope)
		if err != nil {
			return fired, err
		}
		if done {
			continue
		}
		if err := m.Store.RecordAlert(a.bucket, a.kind, a.scope, a.value); err != nil {
			return fired, err
		}
		fired++
	}
	return fired, nil
}

// extremes returns the widest window that value breaks, for each direction.
func (m *Market) extremes(today, prefix string, value float64, hist []store.Close) []alert {
	var out []alert
	var high, low bool
	for _, w := range windows {
		hi, lo := math.Inf(-1), math.Inf(1)
		cutoff := ""
		if w.days > 0 {
			cutoff = store.AddDays(today, -w.days)
		}
		for _, c := range hist {
			if c.Date >= cutoff {
				hi, lo = max(hi, c.High), min(lo, c.Low)
			}
		}
		if math.IsInf(hi, 0) { // no history in this window
			continue
		}
		if !high && value > hi {
			high = true
			out = append(out, alert{today, NewHigh, prefix + w.name, value})
		}
		if !low && value < lo {
			low = true
			out = append(out, alert{today, NewLow, prefix + w.name, value})
		}
	}
	return out
}

func (m *Market) wiseAlerts(today string, snap *store.Snapshot) ([]alert, error) {
	eff := snap.WiseEffective()
	if eff == nil {
		return nil, nil
	}
	hi, lo, err := m.Store.WiseExtremes(today)
	if err != nil {
		return nil, err
	}
	firedHi, _, err := m.Store.FiredExtremes(NewHigh, scopeWiseAllTime)
	if err != nil {
		return nil, err
	}
	_, firedLo, err := m.Store.FiredExtremes(NewLow, scopeWiseAllTime)
	if err != nil {
		return nil, err
	}
	if hi == nil || (firedHi != nil && *firedHi > *hi) {
		hi = firedHi
	}
	if lo == nil || (firedLo != nil && *firedLo < *lo) {
		lo = firedLo
	}
	var out []alert
	hour := today + m.LocalNow().Format("T15")
	if hi != nil && *eff > *hi {
		out = append(out, alert{hour, NewHigh, scopeWiseAllTime, *eff})
	}
	if lo != nil && *eff < *lo {
		out = append(out, alert{hour, NewLow, scopeWiseAllTime, *eff})
	}
	if h := snap.WiseHigh; h != nil && h.EffectiveRate != nil && *eff < *h.EffectiveRate*(1-wiseRetreat) {
		out = append(out, alert{today, Retreat, scopeWiseRetreat, *eff})
	}
	prior, err := m.Store.PriorWiseEffective(today)
	if err != nil {
		return nil, err
	}
	if prior != nil && *eff < *prior {
		out = append(out, alert{today, BelowYesterday, scopeWiseYesterday, *eff})
	}
	return out, nil
}

// markers turns the alerts that fired for one entity into short badges,
// keeping only the most significant high and low.
func markers(fired []store.FiredAlert, prefix string) []string {
	bestHigh, bestLow := len(windows), len(windows)
	var retreat, below bool
	for _, f := range fired {
		rest, ok := strings.CutPrefix(f.Scope, prefix)
		if !ok {
			continue
		}
		switch f.Kind {
		case Retreat:
			retreat = true
		case BelowYesterday:
			below = true
		case NewHigh, NewLow:
			for i, w := range windows {
				if w.name != rest {
					continue
				}
				if f.Kind == NewHigh {
					bestHigh = min(bestHigh, i)
				} else {
					bestLow = min(bestLow, i)
				}
			}
		}
	}
	var out []string
	if bestHigh < len(windows) {
		out = append(out, windows[bestHigh].label+" high")
	}
	if bestLow < len(windows) {
		out = append(out, windows[bestLow].label+" low")
	}
	if retreat {
		out = append(out, "retreat")
	}
	if below {
		out = append(out, "below yesterday")
	}
	return out
}
