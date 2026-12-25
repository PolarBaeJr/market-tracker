package sources

import (
	"cmp"
	"log/slog"
	"regexp"
	"strings"
)

// Candidate is an instrument that might match a user's /track query.
type Candidate struct {
	Source   string `json:"source"`
	Symbol   string `json:"symbol"`
	Kind     string `json:"kind"`
	Currency string `json:"currency"`
	Name     string `json:"display_name"`
	Exchange string `json:"exchange"`
}

// ID is the instrument id the candidate would be stored under.
func (c Candidate) ID() string { return c.Source + ":" + c.Symbol }

var (
	stooqCurrency = map[string]string{
		"us": "USD", "hk": "HKD", "jp": "JPY", "cn": "CNY", "uk": "GBP",
		"de": "EUR", "fr": "EUR", "pl": "PLN", "au": "AUD", "sw": "CHF",
	}
	yahooCurrency = map[string]string{
		"HK": "HKD", "SZ": "CNY", "SS": "CNY", "T": "JPY", "KS": "KRW", "KQ": "KRW",
		"SI": "SGD", "TO": "CAD", "V": "CAD", "NE": "CAD", "AX": "AUD", "L": "GBP", "DE": "EUR",
		"PA": "EUR", "AS": "EUR", "MI": "EUR", "MC": "EUR", "SW": "CHF", "TW": "TWD",
		"BK": "THB", "JK": "IDR", "MX": "MXN", "TA": "ILS", "JO": "ZAR",
	}
	yahooKind  = map[string]string{"EQUITY": "stock", "ETF": "etf", "INDEX": "index", "MUTUALFUND": "fund"}
	twelveKind = map[string]string{"Common Stock": "stock", "ETF": "etf", "Index": "index", "Bond": "bond"}
	shortTick  = regexp.MustCompile(`^[a-z0-9.\-]{1,6}$`)
)

func suffix(symbol string) string {
	if i := strings.LastIndex(symbol, "."); i >= 0 {
		return symbol[i+1:]
	}
	return ""
}

// Detect returns ranked matches for a free-form query such as "AAPL",
// "bitcoin", "0700.HK" or "^SPX".
func (c *Client) Detect(query string, limit int) []Candidate {
	q := strings.TrimSpace(query)
	if q == "" {
		return nil
	}
	lower, upper := strings.ToLower(q), strings.ToUpper(q)
	var out []Candidate
	seen := map[string]bool{}
	add := func(cand Candidate) {
		if len(out) < limit && !seen[cand.ID()] {
			seen[cand.ID()] = true
			out = append(out, cand)
		}
	}
	onStooq := func(sym string) bool {
		_, err := c.stooqQuote(sym)
		return err == nil
	}
	isIndex := strings.HasPrefix(lower, "^")

	if isIndex && onStooq(lower) {
		add(Candidate{Source: "stooq", Symbol: lower, Kind: "index", Currency: "USD", Name: upper, Exchange: "index"})
	}

	// An exact crypto match ranks first so BTC does not resolve to a stock.
	// Fuzzy crypto matches only appear at the end.
	var fuzzy *coin
	if !isIndex && !strings.Contains(lower, ".") {
		fuzzy = c.coingeckoSearch(q)
	}
	asCandidate := func(h *coin) Candidate {
		return Candidate{Source: "coingecko", Symbol: h.ID, Kind: "crypto", Currency: "USD", Name: cmp.Or(h.Name, q), Exchange: "crypto"}
	}
	if fuzzy != nil && (strings.EqualFold(fuzzy.ID, q) || strings.EqualFold(fuzzy.Symbol, q) || strings.EqualFold(fuzzy.Name, q)) {
		add(asCandidate(fuzzy))
	}

	hits, err := c.yahooSearch(q)
	if err != nil {
		slog.Warn("yahoo search failed", "err", err)
	}
	for _, h := range hits {
		if h.Symbol == "" || h.QuoteType == "CRYPTOCURRENCY" {
			continue
		}
		add(Candidate{
			Source: "yfinance", Symbol: h.Symbol,
			Kind:     cmp.Or(yahooKind[strings.ToUpper(h.QuoteType)], "stock"),
			Currency: cmp.Or(yahooCurrency[strings.ToUpper(suffix(h.Symbol))], "USD"),
			Name:     cmp.Or(h.LongName, h.ShortName, h.Symbol),
			Exchange: cmp.Or(h.ExchDisp, h.Exchange),
		})
	}

	// Stooq also covers symbols that Yahoo search misses.
	if len(out) < limit && !isIndex {
		if ccy := stooqCurrency[suffix(lower)]; ccy != "" {
			if onStooq(lower) {
				add(Candidate{Source: "stooq", Symbol: lower, Kind: "stock", Currency: ccy, Name: upper, Exchange: strings.ToUpper(suffix(lower))})
			}
		} else if shortTick.MatchString(lower) && !strings.Contains(lower, ".") && onStooq(lower+".us") {
			add(Candidate{Source: "stooq", Symbol: lower + ".us", Kind: "stock", Currency: "USD", Name: upper, Exchange: "US"})
		}
	}

	if len(out) < limit {
		for _, h := range c.twelveDataSearch(q) {
			if h.Symbol != "" {
				add(Candidate{Source: "twelvedata", Symbol: h.Symbol, Kind: cmp.Or(twelveKind[h.Type], "stock"),
					Currency: h.Currency, Name: cmp.Or(h.Name, h.Symbol), Exchange: h.Exchange})
			}
		}
	}
	if fuzzy != nil {
		add(asCandidate(fuzzy))
	}
	return out
}
