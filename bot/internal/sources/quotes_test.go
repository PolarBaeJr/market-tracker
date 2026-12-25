package sources

import (
	"io"
	"net/http"
	"strings"
	"testing"
	"time"
)

type site func(*http.Request) (int, string)

func (s site) RoundTrip(r *http.Request) (*http.Response, error) {
	code, body := s(r)
	return &http.Response{StatusCode: code, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(body)), Request: r}, nil
}

func TestYahooFallsBackToStooq(t *testing.T) {
	for _, c := range []struct {
		name            string
		status          int
		traded          time.Time
		quotes, toYahoo int
	}{
		{"refused", 429, time.Now(), 2, 2}, // both hosts once, then left alone
		{"broken", 500, time.Now(), 2, 6},
		{"stooq too old", 429, time.Now().AddDate(0, 0, -9), 0, 2},
	} {
		yahoo := 0
		client := New("", "")
		client.Pause = 0
		client.HTTP.Transport = site(func(r *http.Request) (int, string) {
			if strings.Contains(r.URL.Host, "yahoo") {
				yahoo++
				return c.status, ""
			}
			return 200, "Symbol,Date,Time,Open,High,Low,Close,Volume\nX," + c.traded.UTC().Format("2006-01-02,15:04:05") + ",1,3,1,42,5\n"
		})
		got := client.Quotes("yfinance", []string{"AAPL", "0700.HK", "SHOP.TO"})
		if len(got) != c.quotes || yahoo != c.toYahoo {
			t.Errorf("%s: %d quotes and %d yahoo requests, want %d and %d", c.name, len(got), yahoo, c.quotes, c.toYahoo)
		}
		if c.quotes > 0 && got["AAPL"].Price != 42 {
			t.Errorf("%s: got %+v", c.name, got["AAPL"])
		}
	}
}

func TestStooqSymbol(t *testing.T) {
	for yahoo, want := range map[string]string{
		"AAPL": "aapl.us", "BRK-B": "brk-b.us", "0700.HK": "700.hk", "7203.T": "7203.jp", "600519.SS": "600519.cn", "^GSPC": "^spx",
		"SHOP.TO": "", "300750.SZ": "", "BTC-USD": "", "CAD=X": "", "^N225": "",
	} {
		if got := stooqSymbol(yahoo); got != want {
			t.Errorf("%s: got %q, want %q", yahoo, got, want)
		}
	}
}
