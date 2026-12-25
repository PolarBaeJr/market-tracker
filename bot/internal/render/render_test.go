package render

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/bwmarrin/discordgo"

	"github.com/PolarBaeJr/market-tracker/bot/internal/market"
)

func checkLimits(t *testing.T, pages []*discordgo.MessageEmbed) {
	t.Helper()
	if len(pages) == 0 {
		t.Fatal("no pages")
	}
	for i, p := range pages {
		total := size(p.Title) + size(p.Description) + size(p.Footer.Text)
		for _, f := range p.Fields {
			total += size(f.Name) + size(f.Value)
			if size(f.Value) > 1024 || size(f.Name) > 256 {
				t.Errorf("page %d: field %q is too long", i, f.Name)
			}
			if !strings.HasSuffix(f.Value, "\n```") {
				t.Errorf("page %d: field %q has an open code block", i, f.Name)
			}
		}
		if total > 6000 || len(p.Fields) > 25 {
			t.Errorf("page %d: %d characters, %d fields", i, total, len(p.Fields))
		}
	}
}

func TestEverythingFitsDiscordLimits(t *testing.T) {
	now := time.Date(2026, 3, 4, 12, 0, 0, 0, time.UTC)
	prev, ccy := 60000.0, "USD"
	for _, n := range []int{0, 1, 5, 80} {
		var es []market.Entity
		var p market.Portfolio
		for i := range n {
			name := fmt.Sprintf("%03d %s", i, strings.Repeat("🚀", 60))
			es = append(es, market.Entity{ID: name, Category: market.Categories[2+i%3], Kind: "stock", Name: name, Currency: ccy,
				Current: 64000, Peak: 65000, Trough: 59000, PrevClose: &prev, InDigest: true,
				Markers: []string{"all-time high", "365-day low", "retreat", "below yesterday"}})
			p.Positions = append(p.Positions, market.Position{Name: name, Currency: &ccy, LastPrice: &prev})
		}
		live := Live("t", es, "", now)
		checkLimits(t, live)
		checkLimits(t, Digest(es, p, now))
		all := ""
		for _, pg := range live {
			for _, f := range pg.Fields {
				all += f.Value
			}
		}
		for i := range n {
			if !strings.Contains(all, fmt.Sprintf("%03d ", i)) {
				t.Errorf("n=%d: instrument %d is missing", n, i)
			}
		}
	}
}

func TestFilter(t *testing.T) {
	es := []market.Entity{{Category: "Crypto", Name: "Bitcoin", Current: 1, Peak: 1}, {Category: "Stocks", Name: "Apple", Current: 1, Peak: 1}}
	for q, want := range map[string]int{"": 2, "BIT": 1, "stocks": 1, "zzz": 0} {
		if got := len(Live("t", es, q, time.Now())[0].Fields); got != want {
			t.Errorf("filter %q: %d fields, want %d", q, got, want)
		}
	}
}

func TestCommas(t *testing.T) {
	for v, want := range map[float64]string{0: "0.00", 999.5: "999.50", 1000: "1,000.00", -1234567.891: "-1,234,567.89"} {
		if got := commas(v, 2); got != want {
			t.Errorf("%v: got %s, want %s", v, got, want)
		}
	}
}
