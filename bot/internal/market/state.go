package market

import "github.com/PolarBaeJr/market-tracker/bot/internal/store"

// Entity is the current state of one tracked thing, ready to render.
type Entity struct {
	ID        string
	Category  string
	Kind      string
	Name      string
	Currency  string
	Current   float64
	Peak      float64
	Trough    float64
	PrevClose *float64
	Markers   []string
	InDigest  bool
}

// Categories in display order.
var Categories = []string{"HKD/CAD", "Wise", "Stocks", "ETF", "Bonds", "Crypto", "Indices", "Commodities", "FX", "Other"}

var kindCategory = map[string]string{
	"stock": "Stocks", "etf": "ETF", "bond": "Bonds", "crypto": "Crypto",
	"index": "Indices", "commodity": "Commodities", "fx_pair": "FX", "wise_quote": "Wise",
}

// Entities returns HKD/CAD, Wise and every enabled instrument with a price.
func (m *Market) Entities() ([]Entity, error) { return m.EntitiesOn(m.Today()) }

// EntitiesOn is Entities for a given day. For past days Current is the last
// value recorded that day.
func (m *Market) EntitiesOn(day string) ([]Entity, error) {
	past := day < m.Today()
	fired, err := m.Store.AlertsOn(day)
	if err != nil {
		return nil, err
	}
	snap, err := m.Store.Snapshot(day)
	if err != nil {
		return nil, err
	}
	if snap == nil && !past {
		// Before the 9:00 run, keep showing the latest rates.
		if snap, err = m.Store.PreviousSnapshot(day); err != nil {
			return nil, err
		}
	}
	var out []Entity
	if snap != nil {
		if cur := snap.Rates.HKDCAD; cur != nil {
			prev, err := m.Store.PreviousSnapshot(snap.Day)
			if err != nil {
				return nil, err
			}
			e := Entity{Category: "HKD/CAD", Name: "HKD/CAD", Current: *cur, Peak: *cur, Trough: *cur, Markers: markers(fired, "hkd_cad_")}
			if prev != nil {
				e.PrevClose = prev.Rates.HKDCAD
			}
			out = append(out, e)
		}
		if cur := snap.WiseEffective(); cur != nil {
			e := Entity{Category: "Wise", Name: "Wise effective", Current: *cur, Peak: *cur, Trough: *cur, Markers: markers(fired, "wise_effective_")}
			for _, t := range snap.WiseTicks {
				if t.EffectiveRate != nil {
					e.Peak, e.Trough = max(e.Peak, *t.EffectiveRate), min(e.Trough, *t.EffectiveRate)
				}
			}
			if e.PrevClose, err = m.Store.PriorWiseEffective(snap.Day); err != nil {
				return nil, err
			}
			out = append(out, e)
		}
	}
	list, err := m.Store.Instruments(true)
	if err != nil {
		return nil, err
	}
	for _, i := range list {
		c, err := m.dayPrices(i.ID, day, past)
		if err != nil {
			return nil, err
		}
		if c == nil {
			continue
		}
		e := Entity{ID: i.ID, Category: kindCategory[i.Kind], Kind: i.Kind, Name: i.Name, Currency: i.Currency,
			Current: c.Close, Peak: c.High, Trough: c.Low,
			Markers: markers(fired, "inst:"+i.ID+":"), InDigest: i.IncludeInDigest}
		if e.Category == "" {
			e.Category = "Other"
		}
		prev, err := m.Store.PreviousClose(i.ID, day)
		if err != nil {
			return nil, err
		}
		if prev != nil {
			e.PrevClose = &prev.Close
		}
		out = append(out, e)
	}
	return out, nil
}

// dayPrices is the close, high and low for day, or nil when there is no price.
// Today comes from live ticks, past days from the daily history.
func (m *Market) dayPrices(id, day string, past bool) (*store.Close, error) {
	if past {
		return m.Store.CloseOn(id, day)
	}
	latest, err := m.Store.LatestPrice(id)
	if err != nil || latest == nil {
		return nil, err
	}
	c := &store.Close{Close: latest.Price, High: latest.Price, Low: latest.Price}
	rng, err := m.Store.DayRange(id, day)
	if rng != nil {
		c.High, c.Low = rng.High, rng.Low
	}
	return c, err
}

// Pct is the percentage change from b to a, or nil if it is undefined.
func Pct(a float64, b *float64) *float64 {
	if b == nil || *b == 0 {
		return nil
	}
	v := (a - *b) / *b * 100
	return &v
}

type Position struct {
	InstrumentID   string   `json:"instrument_id"`
	Name           string   `json:"display_name"`
	Kind           string   `json:"kind"`
	Currency       *string  `json:"currency"`
	Shares         float64  `json:"shares"`
	CostBasis      float64  `json:"cost_basis"`
	LastPrice      *float64 `json:"last_price"`
	LastTS         *string  `json:"last_ts"`
	PrevClose      *float64 `json:"prev_close"`
	DayChangePct   *float64 `json:"day_change_pct"`
	MarketValue    *float64 `json:"market_value"`
	MarketValueCAD *float64 `json:"market_value_cad"`
	CostTotal      float64  `json:"cost_total"`
	PLNative       *float64 `json:"pl_native"`
	PLPct          *float64 `json:"pl_pct"`
	FXToCAD        *float64 `json:"fx_to_cad"`
}

type Totals struct {
	MarketValueCAD *float64 `json:"market_value_cad"`
	CostCAD        *float64 `json:"cost_cad"`
	PLCAD          *float64 `json:"pl_cad"`
	PLPct          *float64 `json:"pl_pct"`
}

type Portfolio struct {
	Positions []Position `json:"positions"`
	Totals    Totals     `json:"totals"`
}

// Portfolio values every holding as of day. CAD totals cover only positions
// that have both a price and a BoC rate, so value and cost stay comparable.
func (m *Market) Portfolio(day string) (Portfolio, error) {
	p := Portfolio{Positions: []Position{}}
	holdings, err := m.Store.Holdings()
	if err != nil {
		return p, err
	}
	var value, cost float64
	priced := false
	for _, h := range holdings {
		pos := Position{InstrumentID: h.ID, Name: h.Name, Kind: h.Kind, Shares: h.Shares, CostBasis: h.CostBasis, CostTotal: h.CostBasis * h.Shares}
		if h.Currency != "" {
			pos.Currency = &h.Currency
		}
		last, err := m.Store.LatestPrice(h.ID)
		if err != nil {
			return p, err
		}
		prev, err := m.Store.PreviousClose(h.ID, day)
		if err != nil {
			return p, err
		}
		if pos.FXToCAD, err = m.Store.LatestRate(h.Currency); err != nil {
			return p, err
		}
		if prev != nil {
			pos.PrevClose = &prev.Close
		}
		if last != nil {
			mv := last.Price * h.Shares
			pl := mv - pos.CostTotal
			pos.LastPrice, pos.LastTS, pos.MarketValue, pos.PLNative = &last.Price, &last.TS, &mv, &pl
			pos.DayChangePct = Pct(last.Price, pos.PrevClose)
			pos.PLPct = Pct(mv, &pos.CostTotal)
			if pos.FXToCAD != nil {
				cad := mv * *pos.FXToCAD
				pos.MarketValueCAD = &cad
				value += cad
				cost += pos.CostTotal * *pos.FXToCAD
				priced = true
			}
		}
		p.Positions = append(p.Positions, pos)
	}
	if priced {
		pl := value - cost
		p.Totals = Totals{MarketValueCAD: &value, CostCAD: &cost, PLCAD: &pl, PLPct: Pct(value, &cost)}
	}
	return p, nil
}
