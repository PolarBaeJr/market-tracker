package sources

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"time"

	utls "github.com/refraction-networking/utls"
	"golang.org/x/net/http2"
)

// chromeUA must name the same version as chromeHello.
const chromeUA = "Mozilla/5.0 (X11; Linux x86_64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/133.0.0.0 Safari/537.36"

var chromeHello = utls.HelloChrome_133

// chromeTransport opens connections with Chrome's TLS handshake. Yahoo refuses
// clients by how they connect, which is why the Python yfinance library does
// the same. If such a connection fails, the ordinary transport is used.
type chromeTransport struct {
	h2    *http2.Transport
	plain http.RoundTripper
}

// NewChromeClient returns a client for Yahoo. roots is nil outside tests.
func NewChromeClient(roots *x509.CertPool) *http.Client {
	dial := func(ctx context.Context, network, addr string, _ *tls.Config) (net.Conn, error) {
		host, _, err := net.SplitHostPort(addr)
		if err != nil {
			return nil, err
		}
		raw, err := (&net.Dialer{Timeout: 10 * time.Second}).DialContext(ctx, network, addr)
		if err != nil {
			return nil, err
		}
		conn := utls.UClient(raw, &utls.Config{ServerName: host, RootCAs: roots}, chromeHello)
		if err := conn.HandshakeContext(ctx); err != nil {
			raw.Close()
			return nil, err
		}
		if p := conn.ConnectionState().NegotiatedProtocol; p != "h2" {
			conn.Close()
			return nil, fmt.Errorf("server chose protocol %q, not h2", p)
		}
		return conn, nil
	}
	return &http.Client{Timeout: 15 * time.Second, Transport: &chromeTransport{h2: &http2.Transport{DialTLSContext: dial}, plain: http.DefaultTransport}}
}

func (t *chromeTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	c := r.Clone(r.Context())
	c.Header.Set("User-Agent", chromeUA)
	c.Header.Set("Accept", "*/*")
	c.Header.Set("Accept-Language", "en-US,en;q=0.9")
	resp, err := t.h2.RoundTrip(c)
	if err == nil || r.Context().Err() != nil {
		return resp, err
	}
	slog.Debug("chrome-style connection failed; using the ordinary one", "err", err)
	return t.plain.RoundTrip(r) // GET only, so repeating it is safe
}
