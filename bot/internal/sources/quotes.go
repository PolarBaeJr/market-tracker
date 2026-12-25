package sources

import (
	"bytes"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/PolarBaeJr/market-tracker/bot/internal/store"
)

func parseFloat(s string) *float64 {
	v, err := strconv.ParseFloat(strings.TrimSpace(s), 64)
	if err != nil {
		return nil
	}
	return &v
}

// ----- Stooq (one symbol per request, free, no key) -----

func (c *Client) stooqQuote(symbol string) (*store.Quote, error) {
	raw, err := c.get("https://stooq.com/q/l/",
		url.Values{"s": {symbol}, "f": {"sd2t2ohlcv"}, "h": {""}, "e": {"csv"}}, botUA)
	if err != nil {
		return nil, err
	}
	r := csv.NewReader(bytes.NewReader(raw))
	r.FieldsPerRecord = -1
	rows, err := r.ReadAll()
	if err != nil {
		return nil, err
	}
	// Symbol,Date,Time,Open,High,Low,Close,Volume
	if len(rows) < 2 || len(rows[1]) < 7 {
		return nil, errors.New("unexpected stooq response")
	}
	row := rows[1]
	price := parseFloat(row[6])
	if price == nil {
		return nil, errors.New("stooq has no price")
	}
	ts := time.Now()
	if t, err := time.Parse("2006-01-02 15:04:05", row[1]+" "+row[2]); err == nil {
		ts = t
	}
	q := &store.Quote{Price: *price, TS: store.Stamp(ts), Open: parseFloat(row[3]), High: parseFloat(row[4]), Low: parseFloat(row[5])}
	if len(row) > 7 {
		q.Volume = parseFloat(row[7])
	}
	return q, nil
}

// ----- Yahoo chart API (stored as source "yfinance") -----

// yahooQuotes falls back to Stooq for symbols that Yahoo does not return. Once
// Yahoo refuses the client it is left alone for the rest of the run.
func (c *Client) yahooQuotes(symbols []string) map[string]store.Quote {
	refused := false
	return c.each(symbols, func(sym string) (*store.Quote, error) {
		err := errors.New("yahoo is refusing requests")
		if !refused {
			var q *store.Quote
			if q, err = c.yahooQuote(sym); err == nil {
				return q, nil
			}
			if refused = blocked(err); refused {
				slog.Warn("yahoo is refusing requests; using stooq where possible", "err", err)
			}
		}
		alt := stooqSymbol(sym)
		if alt == "" {
			return nil, fmt.Errorf("%w (no stooq equivalent)", err)
		}
		q, err2 := c.stooqQuote(alt)
		if err2 != nil {
			return nil, errors.Join(err, err2)
		}
		// Stooq answers with the last trade however old it is.
		now := time.Now()
		if t, err := time.Parse(time.RFC3339Nano, q.TS); err != nil || now.Sub(t) > 5*24*time.Hour {
			return nil, errors.New("yahoo failed and the stooq price is too old")
		}
		// Stooq's clock runs ahead of UTC. Stamp it like a Yahoo quote so that
		// it cannot outrank the next one.
		q.TS = store.Stamp(now)
		return q, nil
	})
}

var (
	plainUS   = regexp.MustCompile(`^[A-Z]{1,5}(-[A-Z])?$`)
	stooqIdx  = map[string]string{"^GSPC": "^spx", "^NDX": "^ndx", "^DJI": "^dji", "^HSI": "^hsi"}
	stooqExch = map[string]string{"HK": ".hk", "T": ".jp", "SS": ".cn"}
)

// stooqSymbol translates a Yahoo symbol, or returns "" for markets that
// Stooq's free feed does not cover, such as Toronto and Shenzhen.
func stooqSymbol(yahoo string) string {
	sym := strings.ToUpper(yahoo)
	if idx := stooqIdx[sym]; idx != "" {
		return idx
	}
	if plainUS.MatchString(sym) {
		return strings.ToLower(sym) + ".us"
	}
	base, exch, _ := strings.Cut(sym, ".")
	suf := stooqExch[exch]
	if suf == "" || base == "" {
		return ""
	}
	if exch == "HK" {
		base = strings.TrimLeft(base, "0") // 0700.HK is 700.hk
	}
	return strings.ToLower(base) + suf
}

func (c *Client) yahooQuote(symbol string) (*store.Quote, error) {
	var err error
	for _, host := range []string{"query1", "query2"} {
		var q *store.Quote
		if q, err = c.yahooChart(host, symbol); err == nil {
			return q, nil
		}
	}
	return nil, err
}

// Probe reports what each source says about a Yahoo symbol.
func (c *Client) Probe(symbol string) string {
	line := func(name string, q *store.Quote, err error) string {
		if err != nil {
			return fmt.Sprintf("%-6s FAILED  %v\n", name, err)
		}
		return fmt.Sprintf("%-6s ok      %g\n", name, q.Price)
	}
	q, err := c.yahooQuote(symbol)
	out := line("yahoo", q, err)
	alt := stooqSymbol(symbol)
	if alt == "" {
		return out + "stooq  has no equivalent for this symbol"
	}
	q, err = c.stooqQuote(alt)
	return out + strings.TrimSpace(line("stooq", q, err))
}

func (c *Client) yahooChart(host, symbol string) (*store.Quote, error) {
	var data struct {
		Chart struct {
			Result []struct {
				Meta struct {
					Price  *float64 `json:"regularMarketPrice"`
					High   *float64 `json:"regularMarketDayHigh"`
					Low    *float64 `json:"regularMarketDayLow"`
					Volume *float64 `json:"regularMarketVolume"`
				} `json:"meta"`
				Indicators struct {
					Quote []struct {
						Open []*float64 `json:"open"`
					} `json:"quote"`
				} `json:"indicators"`
			} `json:"result"`
		} `json:"chart"`
	}
	// The Chrome-style client replaces this User-Agent with a full one. On an
	// ordinary connection the short form does not claim to be a real browser.
	err := c.getJSON("https://"+host+".finance.yahoo.com/v8/finance/chart/"+url.PathEscape(symbol),
		url.Values{"range": {"1d"}, "interval": {"1d"}}, "Mozilla/5.0", &data)
	if err != nil {
		return nil, err
	}
	if len(data.Chart.Result) == 0 || data.Chart.Result[0].Meta.Price == nil {
		return nil, errors.New("yahoo has no price")
	}
	res := data.Chart.Result[0]
	q := &store.Quote{Price: *res.Meta.Price, TS: store.Stamp(time.Now()), High: res.Meta.High, Low: res.Meta.Low, Volume: res.Meta.Volume}
	if len(res.Indicators.Quote) > 0 {
		if open := res.Indicators.Quote[0].Open; len(open) > 0 {
			q.Open = open[len(open)-1]
		}
	}
	return q, nil
}

type yahooHit struct {
	Symbol    string `json:"symbol"`
	LongName  string `json:"longname"`
	ShortName string `json:"shortname"`
	Exchange  string `json:"exchange"`
	ExchDisp  string `json:"exchDisp"`
	QuoteType string `json:"quoteType"`
}

func (c *Client) yahooSearch(query string) ([]yahooHit, error) {
	var data struct {
		Quotes []yahooHit `json:"quotes"`
	}
	err := c.getJSON("https://query2.finance.yahoo.com/v1/finance/search", url.Values{"q": {query}}, "Mozilla/5.0", &data)
	return data.Quotes, err
}

// ----- CoinGecko (symbols are coin ids such as "bitcoin") -----

func (c *Client) coingeckoQuotes(ids []string) map[string]store.Quote {
	var data map[string]struct {
		USD     *float64 `json:"usd"`
		Updated float64  `json:"last_updated_at"`
	}
	err := c.getJSON("https://api.coingecko.com/api/v3/simple/price", url.Values{
		"ids": {strings.Join(ids, ",")}, "vs_currencies": {"usd"}, "include_last_updated_at": {"true"},
	}, botUA, &data)
	if err != nil {
		slog.Warn("coingecko fetch failed", "err", err)
		return nil
	}
	out := map[string]store.Quote{}
	for id, v := range data {
		if v.USD == nil {
			continue
		}
		ts := time.Now()
		if v.Updated > 0 {
			ts = time.Unix(int64(v.Updated), 0)
		}
		out[id] = store.Quote{Price: *v.USD, TS: store.Stamp(ts)}
	}
	return out
}

type coin struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Symbol string `json:"symbol"`
}

// coingeckoSearch returns the top match, or nil.
func (c *Client) coingeckoSearch(query string) *coin {
	var data struct {
		Coins []coin `json:"coins"`
	}
	if err := c.getJSON("https://api.coingecko.com/api/v3/search", url.Values{"query": {query}}, botUA, &data); err != nil {
		slog.Warn("coingecko search failed", "err", err)
		return nil
	}
	if len(data.Coins) == 0 || data.Coins[0].ID == "" {
		return nil
	}
	return &data.Coins[0]
}

// ----- Twelve Data (optional, needs TWELVEDATA_API_KEY) -----

// looseFloat accepts both 1.5 and "1.5"; anything else decodes to nil.
type looseFloat struct{ v *float64 }

func (f *looseFloat) UnmarshalJSON(b []byte) error {
	f.v = parseFloat(strings.Trim(string(b), `"`))
	return nil
}

func (c *Client) twelveDataQuotes(symbols []string) map[string]store.Quote {
	if c.TwelveDataKey == "" {
		return nil
	}
	var raw json.RawMessage
	err := c.getJSON("https://api.twelvedata.com/quote",
		url.Values{"symbol": {strings.Join(symbols, ",")}, "apikey": {c.TwelveDataKey}}, botUA, &raw)
	if err != nil {
		slog.Warn("twelvedata fetch failed", "err", err)
		return nil
	}
	// One symbol comes back flat; several come back keyed by symbol.
	rows := map[string]json.RawMessage{}
	if len(symbols) == 1 {
		rows[symbols[0]] = raw
	} else if err := json.Unmarshal(raw, &rows); err != nil {
		slog.Warn("twelvedata decode failed", "err", err)
		return nil
	}
	out := map[string]store.Quote{}
	for sym, body := range rows {
		var row struct {
			Status, Message                string
			Close, Open, High, Low, Volume looseFloat
			Timestamp                      int64
		}
		if json.Unmarshal(body, &row) != nil || row.Close.v == nil {
			slog.Warn("twelvedata has no price", "symbol", sym, "message", row.Message)
			continue
		}
		ts := time.Now()
		if row.Timestamp > 0 {
			ts = time.Unix(row.Timestamp, 0)
		}
		out[sym] = store.Quote{Price: *row.Close.v, TS: store.Stamp(ts), Open: row.Open.v, High: row.High.v, Low: row.Low.v, Volume: row.Volume.v}
	}
	return out
}

type twelveHit struct {
	Symbol   string `json:"symbol"`
	Name     string `json:"instrument_name"`
	Exchange string `json:"exchange"`
	Currency string `json:"currency"`
	Type     string `json:"instrument_type"`
}

func (c *Client) twelveDataSearch(query string) []twelveHit {
	if c.TwelveDataKey == "" {
		return nil
	}
	var data struct {
		Data []twelveHit `json:"data"`
	}
	if err := c.getJSON("https://api.twelvedata.com/symbol_search",
		url.Values{"symbol": {query}, "apikey": {c.TwelveDataKey}}, botUA, &data); err != nil {
		slog.Warn("twelvedata search failed", "err", err)
	}
	return data.Data
}
