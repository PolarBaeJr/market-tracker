package sources

import (
	"encoding/xml"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/PolarBaeJr/market-tracker/bot/internal/store"
)

// WiseSendHKD is the sample transfer size used for the Wise quote.
const WiseSendHKD = 10000

// NewsQueries are the Google News searches behind the dashboard headlines.
var NewsQueries = []string{
	"USD CAD forecast",
	"Canadian dollar oil",
	"Iran oil Strait Hormuz",
	"Bank of Canada rate decision",
	"Federal Reserve rate cut",
	"USMCA trade Canada",
}

const bocURL = "https://www.bankofcanada.ca/valet/observations/FXUSDCAD,FXHKDCAD/json"

func (c *Client) boc(query url.Values) ([]store.Rates, error) {
	type value struct {
		V string `json:"v"`
	}
	var data struct {
		Observations []struct {
			D   string `json:"d"`
			USD value  `json:"FXUSDCAD"`
			HKD value  `json:"FXHKDCAD"`
		} `json:"observations"`
	}
	if err := c.getJSON(bocURL, query, browserUA, &data); err != nil {
		return nil, err
	}
	var out []store.Rates
	for _, o := range data.Observations {
		usd, err1 := strconv.ParseFloat(o.USD.V, 64)
		hkd, err2 := strconv.ParseFloat(o.HKD.V, 64)
		if err1 != nil || err2 != nil || usd <= 0 || hkd <= 0 {
			continue
		}
		out = append(out, store.Rates{Date: ptr(o.D), USDCAD: &usd, HKDCAD: &hkd, CADUSD: ptr(1 / usd), CADHKD: ptr(1 / hkd)})
	}
	if len(out) == 0 {
		return nil, errors.New("bank of canada returned no usable observations")
	}
	return out, nil
}

// Rates returns the latest Bank of Canada daily rates.
func (c *Client) Rates() (store.Rates, error) {
	obs, err := c.boc(url.Values{"recent": {"1"}})
	if err != nil {
		return store.Rates{}, err
	}
	return obs[0], nil
}

// RatesBetween returns daily rates for an inclusive date range.
func (c *Client) RatesBetween(start, end string) ([]store.Rates, error) {
	return c.boc(url.Values{"start_date": {start}, "end_date": {end}})
}

// Oil returns the latest FRED WTI and Brent closes.
func (c *Client) Oil() store.Oil {
	if c.FredKey == "" {
		slog.Warn("FRED_API_KEY not set; skipping oil")
		return store.Oil{}
	}
	fetch := func(series string) *store.OilQuote {
		q, err := c.fred(series)
		if err != nil {
			slog.Warn("oil fetch failed", "series", series, "err", err)
		}
		return q
	}
	return store.Oil{WTI: fetch("DCOILWTICO"), Brent: fetch("DCOILBRENTEU")}
}

func (c *Client) fred(series string) (*store.OilQuote, error) {
	var data struct {
		Observations []struct {
			Date  string `json:"date"`
			Value string `json:"value"`
		} `json:"observations"`
	}
	err := c.getJSON("https://api.stlouisfed.org/fred/series/observations", url.Values{
		"series_id": {series}, "api_key": {c.FredKey}, "file_type": {"json"},
		"sort_order": {"desc"}, "limit": {"10"},
	}, browserUA, &data)
	if err != nil {
		return nil, err
	}
	var vals []float64
	var asOf string
	for _, o := range data.Observations {
		v, err := strconv.ParseFloat(o.Value, 64) // holidays are "."
		if err != nil {
			continue
		}
		if len(vals) == 0 {
			asOf = o.Date
		}
		vals = append(vals, v)
	}
	if len(vals) < 2 || vals[1] == 0 {
		return nil, errors.New("fewer than 2 valid observations")
	}
	round := func(v float64) *float64 { return ptr(math.Round(v*100) / 100) }
	return &store.OilQuote{
		Price: round(vals[0]), PrevClose: round(vals[1]),
		ChangePct: round((vals[0] - vals[1]) / vals[1] * 100), AsOf: &asOf,
	}, nil
}

// Wise returns a live HKD to CAD quote. If the comparison endpoint breaks it
// falls back to the mid-market rate alone, and returns nil if both fail.
func (c *Client) Wise() *store.WiseQuote {
	q, err := c.wiseComparison()
	if err == nil {
		return q
	}
	slog.Warn("wise comparison failed; trying live rate", "err", err)
	var live struct {
		Value float64 `json:"value"`
	}
	err = c.getJSON("https://wise.com/rates/live", url.Values{"source": {"HKD"}, "target": {"CAD"}}, browserUA, &live)
	if err != nil || live.Value <= 0 {
		slog.Warn("wise live rate failed", "err", err)
		return nil
	}
	return &store.WiseQuote{
		MidRate: &live.Value, SendAmountHKD: ptr(float64(WiseSendHKD)),
		IsMidMarket: ptr(true), FetchedAt: ptr(store.Stamp(time.Now())),
	}
}

func (c *Client) wiseComparison() (*store.WiseQuote, error) {
	type quote struct {
		Rate          float64  `json:"rate"`
		Fee           float64  `json:"fee"`
		Received      float64  `json:"receivedAmount"`
		PaymentMethod string   `json:"paymentMethod"`
		MidMarket     *bool    `json:"isConsideredMidMarketRate"`
		Markup        *float64 `json:"markup"`
	}
	var data struct {
		Providers []struct {
			Alias  string  `json:"alias"`
			Name   string  `json:"name"`
			Quotes []quote `json:"quotes"`
		} `json:"providers"`
	}
	err := c.getJSON("https://wise.com/gateway/v3/comparisons", url.Values{
		"sourceCurrency": {"HKD"}, "targetCurrency": {"CAD"}, "sendAmount": {strconv.Itoa(WiseSendHKD)},
	}, browserUA, &data)
	if err != nil {
		return nil, err
	}
	for _, p := range data.Providers {
		if (p.Alias != "wise" && p.Name != "Wise") || len(p.Quotes) == 0 {
			continue
		}
		best := p.Quotes[0]
		found := false
		for _, q := range p.Quotes {
			if strings.EqualFold(q.PaymentMethod, "BANK_TRANSFER") && (!found || q.Fee < best.Fee) {
				best, found = q, true
			}
		}
		if best.Rate <= 0 || best.Received <= 0 {
			return nil, errors.New("wise quote has no rate or received amount")
		}
		mid := best.Markup != nil && *best.Markup == 0
		if best.MidMarket != nil {
			mid = *best.MidMarket
		}
		return &store.WiseQuote{
			MidRate: &best.Rate, FeeHKD: &best.Fee, ReceivedCAD: &best.Received,
			SendAmountHKD: ptr(float64(WiseSendHKD)), EffectiveRate: ptr(best.Received / WiseSendHKD),
			IsMidMarket: &mid, FetchedAt: ptr(store.Stamp(time.Now())),
		}, nil
	}
	return nil, errors.New("no Wise quote in comparisons response")
}

// News returns up to perQuery headlines per topic, without repeats.
func (c *Client) News(perQuery int) []store.NewsItem {
	var out []store.NewsItem
	seen := map[string]bool{}
	for _, query := range NewsQueries {
		items, err := c.rss(query)
		if err != nil {
			slog.Warn("news fetch failed", "query", query, "err", err)
			continue
		}
		for _, it := range items[:min(perQuery, len(items))] {
			if it.Title == "" || seen[it.Title] {
				continue
			}
			seen[it.Title] = true
			out = append(out, it)
		}
	}
	return out
}

func (c *Client) rss(query string) ([]store.NewsItem, error) {
	raw, err := c.get("https://news.google.com/rss/search",
		url.Values{"q": {query}, "hl": {"en"}, "gl": {"CA"}, "ceid": {"CA:en"}}, browserUA)
	if err != nil {
		return nil, err
	}
	var feed struct {
		Items []struct {
			Title   string `xml:"title"`
			Source  string `xml:"source"`
			PubDate string `xml:"pubDate"`
			Link    string `xml:"link"`
		} `xml:"channel>item"`
	}
	if err := xml.Unmarshal(raw, &feed); err != nil {
		return nil, fmt.Errorf("parse rss: %w", err)
	}
	var out []store.NewsItem
	for _, it := range feed.Items {
		out = append(out, store.NewsItem{
			Topic: query, Title: strings.TrimSpace(it.Title), Source: strings.TrimSpace(it.Source),
			PubDate: strings.TrimSpace(it.PubDate), Link: strings.TrimSpace(it.Link),
		})
	}
	return out, nil
}
