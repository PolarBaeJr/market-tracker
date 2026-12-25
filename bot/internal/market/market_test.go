package market

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	bot "github.com/PolarBaeJr/market-tracker/bot"
	"github.com/PolarBaeJr/market-tracker/bot/internal/sources"
	"github.com/PolarBaeJr/market-tracker/bot/internal/store"
)

// web answers requests whose URL contains a key with that key's body.
type web map[string]string

func (w web) RoundTrip(r *http.Request) (*http.Response, error) {
	for k, body := range w {
		if strings.Contains(r.URL.String(), k) {
			return &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(body)), Request: r}, nil
		}
	}
	return nil, errors.New("offline")
}

func setup(t *testing.T, w web) *Market {
	t.Helper()
	st, err := store.Open(filepath.Join(t.TempDir(), "sub dir", "market.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	src := sources.New("key", "")
	src.HTTP.Transport = w
	src.Pause = 0
	loc, err := time.LoadLocation("America/Toronto")
	if err != nil {
		t.Fatal(err)
	}
	m := New(st, src, loc)
	// 21:00 in Toronto is already the next day in UTC.
	m.Now = func() time.Time { return time.Date(2026, 3, 5, 2, 0, 0, 0, time.UTC) }
	return m
}

func sources1() web {
	return web{
		"bankofcanada":     `{"observations":[{"d":"2026-03-03","FXUSDCAD":{"v":"1.36"},"FXHKDCAD":{"v":"0.175"}}]}`,
		"stlouisfed":       `{"observations":[{"date":"2026-03-02","value":"."},{"date":"2026-03-01","value":"70"},{"date":"2026-02-28","value":"80"}]}`,
		"gateway/v3":       `{"providers":[{"alias":"wise","quotes":[{"rate":0.175,"fee":90,"receivedAmount":1700,"paymentMethod":"CARD"},{"rate":0.175,"fee":60,"receivedAmount":1740,"paymentMethod":"BANK_TRANSFER","isConsideredMidMarketRate":true}]}]}`,
		"news.google.com":  `<rss><channel><item><title>A &amp; B</title><link>l</link><source url="x">Src</source></item></channel></rss>`,
		"finance/chart/AB": `{"chart":{"result":[{"meta":{"regularMarketPrice":10.5,"regularMarketDayHigh":11},"indicators":{"quote":[{"open":[null]}]}}]}}`,
		"stooq.com":        "Symbol,Date,Time,Open,High,Low,Close,Volume\nX.US,2026-03-04,15:00:00,1,3,N/D,2,N/D\n",
		"simple/price":     `{"bitcoin":{"usd":64000,"last_updated_at":1772650000}}`,
	}
}

func TestDailyThenOutageKeepsData(t *testing.T) {
	m := setup(t, sources1())
	if err := m.RunDaily(); err != nil {
		t.Fatal(err)
	}
	check := func(when string) {
		t.Helper()
		s, err := m.Store.Snapshot("2026-03-04") // keyed by local date
		if err != nil || s == nil {
			t.Fatalf("%s: no snapshot (%v)", when, err)
		}
		if *s.Rates.HKDCAD != 0.175 || *s.Oil.WTI.ChangePct != -12.5 || *s.Wise.EffectiveRate != 0.174 || !*s.Wise.IsMidMarket ||
			*s.WiseHigh.EffectiveRate != 0.174 || len(s.WiseTicks) != 1 || len(s.News) != 1 || s.News[0].Title != "A & B" || s.News[0].Source != "Src" {
			raw, _ := json.Marshal(s)
			t.Fatalf("%s: %s", when, raw)
		}
	}
	check("daily")
	if err := m.TickFX(); err != nil { // unchanged quote adds no tick
		t.Fatal(err)
	}
	check("tick")
	m.Sources.HTTP.Transport = web{} // container restart while offline
	if err := m.RunDaily(); err != nil {
		t.Fatal(err)
	}
	check("offline rerun")
}

func TestDailyWithNoSourcesWritesNothing(t *testing.T) {
	m := setup(t, web{})
	if err := m.RunDaily(); err == nil {
		t.Fatal("expected an error")
	}
	if ok, _ := m.Store.HasSnapshot(m.Today()); ok {
		t.Fatal("wrote an empty snapshot")
	}
}

func TestInstrumentTickAndExport(t *testing.T) {
	m := setup(t, sources1())
	for _, i := range []store.Instrument{
		{ID: "y", Kind: "stock", Source: "yfinance", Symbol: "AB", Currency: "USD"},
		{ID: "s", Kind: "etf", Source: "stooq", Symbol: "x.us"},
		{ID: "c", Kind: "crypto", Source: "coingecko", Symbol: "bitcoin", Currency: "USD"},
	} {
		if _, err := m.AddInstrument(i); err != nil {
			t.Fatal(err)
		}
	}
	if err := m.TickInstruments(); err != nil {
		t.Fatal(err)
	}
	for id, want := range map[string]float64{"y": 10.5, "s": 2, "c": 64000} {
		if p, err := m.Store.LatestPrice(id); err != nil || p == nil || p.Price != want {
			t.Errorf("%s: got %v (%v), want %v", id, p, err, want)
		}
	}
	path := filepath.Join(t.TempDir(), "d", "out.json")
	if err := m.Export(path); err != nil {
		t.Fatal(err)
	}
	raw, _ := os.ReadFile(path)
	if s := string(raw); strings.Contains(s, `"series":null`) || !strings.Contains(s, `"latest":{}`) {
		t.Errorf("empty export: %s", s)
	}
	if err := m.RunDaily(); err != nil {
		t.Fatal(err)
	}
	if err := m.Export(path); err != nil {
		t.Fatal(err)
	}
	raw, _ = os.ReadFile(path)
	if !strings.Contains(string(raw), `"HKD/CAD":0.175`) {
		t.Errorf("export: %s", raw)
	}
}

func TestAlertsFireOnce(t *testing.T) {
	m := setup(t, web{})
	for day, v := range map[string]float64{"2025-01-01": 0.180, "2026-03-01": 0.170, "2026-03-04": 0.175} {
		if err := m.Store.SaveSnapshot(&store.Snapshot{Day: day, Timestamp: "x", Rates: store.Rates{HKDCAD: &v}}); err != nil {
			t.Fatal(err)
		}
	}
	for i, want := range []int{1, 0} {
		if n, err := m.Detect(); err != nil || n != want {
			t.Fatalf("run %d fired %d (%v), want %d", i, n, err, want)
		}
	}
	e, err := m.Entities()
	// Not an all-time high, but the best within 365 days.
	if err != nil || len(e) != 1 || len(e[0].Markers) != 1 || e[0].Markers[0] != "365-day high" {
		t.Fatalf("got %+v (%v)", e, err)
	}
}

func TestExampleConfigSeedsOnce(t *testing.T) {
	m := setup(t, web{})
	path := filepath.Join(t.TempDir(), "instruments.toml")
	if err := m.SeedIfEmpty(path, bot.ExampleInstruments); err != nil {
		t.Fatal(err)
	}
	list, _ := m.Store.Instruments(true)
	if len(list) != 8 {
		t.Fatalf("seeded %d instruments, want 8", len(list))
	}
	m.ChangeInstrument("disable", list[0].ID)
	m.SeedIfEmpty(path, bot.ExampleInstruments)
	if list, _ = m.Store.Instruments(true); len(list) != 7 {
		t.Fatal("seeding ran again over the user's changes")
	}
}

func TestErrorsOmitTheQueryString(t *testing.T) {
	// FRED and Twelve Data carry their API keys in the query.
	m := setup(t, web{})
	if _, err := m.Sources.RatesBetween("SECRET", "b"); err == nil || strings.Contains(err.Error(), "SECRET") {
		t.Errorf("query leaked: %v", err)
	}
}

func TestDetectRanksExactCryptoFirst(t *testing.T) {
	w := sources1()
	w["v3/search"] = `{"coins":[{"id":"bitcoin","name":"Bitcoin","symbol":"BTC"}]}`
	w["v1/finance/search"] = `{"quotes":[{"symbol":"BTC-USD","quoteType":"CRYPTOCURRENCY"},{"symbol":"0700.HK","longname":"Tencent","quoteType":"EQUITY"}]}`
	m := setup(t, w)
	got := m.Sources.Detect("btc", 20)
	if len(got) != 3 || got[0].ID() != "coingecko:bitcoin" || got[1].Currency != "HKD" || got[2].ID() != "stooq:btc.us" {
		t.Fatalf("got %+v", got)
	}
}

func TestOldPricesAreMarked(t *testing.T) {
	m := setup(t, sources1())
	if _, err := m.AddInstrument(store.Instrument{ID: "s", Kind: "etf", Source: "stooq", Symbol: "x.us"}); err != nil {
		t.Fatal(err)
	}
	if err := m.TickInstruments(); err != nil {
		t.Fatal(err)
	}
	start := m.Now()
	m.Sources.HTTP.Transport = web{}
	for wait, want := range map[time.Duration]time.Duration{0: 0, 30 * time.Minute: 0, 3 * time.Hour: 3 * time.Hour} {
		m.Now = func() time.Time { return start.Add(wait) }
		if err := m.TickInstruments(); err != nil {
			t.Fatal(err)
		}
		// The quote's own trade time is hours old and must not matter.
		if e, err := m.Entities(); err != nil || len(e) != 1 || e[0].Age != want {
			t.Errorf("after %v: got %+v (%v), want age %v", wait, e, err, want)
		}
	}
}
