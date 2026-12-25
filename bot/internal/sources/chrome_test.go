package sources

import (
	"crypto/tls"
	"crypto/x509"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
)

func TestChromeClientLooksLikeChrome(t *testing.T) {
	var hello *tls.ClientHelloInfo
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, r.Proto+" "+r.UserAgent())
	}))
	srv.EnableHTTP2 = true
	srv.TLS = &tls.Config{GetConfigForClient: func(h *tls.ClientHelloInfo) (*tls.Config, error) {
		hello = h
		return nil, nil
	}}
	srv.StartTLS()
	defer srv.Close()
	roots := x509.NewCertPool()
	roots.AddCert(srv.Certificate())

	resp, err := NewChromeClient(roots).Get(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	if got := string(body); !strings.HasPrefix(got, "HTTP/2.0 ") || !strings.Contains(got, "Chrome/133") {
		t.Errorf("got %q", got)
	}
	// Chrome puts a random reserved "GREASE" value first (0x?a?a); Go never does.
	if first := hello.CipherSuites[0]; first&0x0f0f != 0x0a0a || !slices.Contains(hello.SupportedProtos, "h2") {
		t.Errorf("handshake is not Chrome's: %x %v", hello.CipherSuites, hello.SupportedProtos)
	}

	// An untrusted certificate must still be refused.
	if resp, err := NewChromeClient(nil).Get(srv.URL); err == nil {
		resp.Body.Close()
		t.Error("accepted an untrusted certificate")
	}
}
