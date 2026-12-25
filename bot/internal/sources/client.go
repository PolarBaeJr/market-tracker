// Package sources fetches rates, prices and headlines from public endpoints.
package sources

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/PolarBaeJr/market-tracker/bot/internal/store"
)

const (
	botUA     = "market-tracker-bot/1.0"
	browserUA = "Mozilla/5.0 (X11; Linux aarch64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/120.0 Safari/537.36"
	maxBody   = 8 << 20
)

// Client talks to every upstream source.
type Client struct {
	HTTP          *http.Client
	Yahoo         *http.Client // used for Yahoo when set
	FredKey       string
	TwelveDataKey string
	// Pause is the delay between per-symbol requests to the same host.
	Pause time.Duration
}

func New(fredKey, twelveDataKey string) *Client {
	return &Client{
		HTTP:          &http.Client{Timeout: 15 * time.Second},
		FredKey:       fredKey,
		TwelveDataKey: twelveDataKey,
		Pause:         150 * time.Millisecond,
	}
}

type statusError struct {
	url  string
	code int
}

func (e *statusError) Error() string {
	return fmt.Sprintf("GET %s: %d %s", e.url, e.code, http.StatusText(e.code))
}

// blocked reports whether the site is refusing this client altogether.
func blocked(err error) bool {
	var se *statusError
	return errors.As(err, &se) && (se.code == http.StatusTooManyRequests || se.code == http.StatusForbidden || se.code == http.StatusUnauthorized)
}

// get never includes the query string in errors, since it can hold API keys.
func (c *Client) get(base string, query url.Values, ua string) ([]byte, error) {
	u := base
	if len(query) > 0 {
		u += "?" + query.Encode()
	}
	req, err := http.NewRequest(http.MethodGet, u, nil)
	if err != nil {
		return nil, fmt.Errorf("GET %s: bad url", base)
	}
	req.Header.Set("User-Agent", ua)
	client := c.HTTP
	if c.Yahoo != nil && strings.HasSuffix(req.URL.Hostname(), ".finance.yahoo.com") {
		client = c.Yahoo
	}
	resp, err := client.Do(req)
	if err != nil {
		var ue *url.Error
		if errors.As(err, &ue) {
			err = ue.Err
		}
		return nil, fmt.Errorf("GET %s: %w", base, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, &statusError{base, resp.StatusCode}
	}
	return io.ReadAll(io.LimitReader(resp.Body, maxBody))
}

func (c *Client) getJSON(base string, query url.Values, ua string, out any) error {
	raw, err := c.get(base, query, ua)
	if err != nil {
		return err
	}
	if err := json.Unmarshal(raw, out); err != nil {
		return fmt.Errorf("decode %s: %w", base, err)
	}
	return nil
}

// Quotes fetches the latest price for each symbol. Symbols that fail are
// logged and left out of the result.
func (c *Client) Quotes(source string, symbols []string) map[string]store.Quote {
	switch source {
	case "stooq":
		return c.each(symbols, c.stooqQuote)
	case "yfinance":
		return c.yahooQuotes(symbols)
	case "coingecko":
		return c.coingeckoQuotes(symbols)
	case "twelvedata":
		return c.twelveDataQuotes(symbols)
	}
	slog.Warn("unknown quote source", "source", source)
	return nil
}

func (c *Client) each(symbols []string, fetch func(string) (*store.Quote, error)) map[string]store.Quote {
	out := map[string]store.Quote{}
	for i, sym := range symbols {
		if i > 0 {
			time.Sleep(c.Pause)
		}
		q, err := fetch(sym)
		if err != nil {
			slog.Warn("quote failed", "symbol", sym, "err", err)
			continue
		}
		out[sym] = *q
	}
	return out
}

func ptr[T any](v T) *T { return &v }
