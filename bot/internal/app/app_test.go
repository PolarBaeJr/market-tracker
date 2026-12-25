package app

import (
	"bytes"
	"crypto/ed25519"
	"encoding/hex"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/bwmarrin/discordgo"

	"github.com/PolarBaeJr/market-tracker/bot/internal/discord"
)

func TestDue(t *testing.T) {
	at := func(s string) time.Time {
		v, err := time.Parse("2006-01-02 15:04", s)
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	for _, c := range []struct {
		when string
		have bool
		want jobs
	}{
		{"2026-03-04 08:45", false, jobs{tick: true}},
		{"2026-03-04 09:00", true, jobs{daily: true, hourly: true}},
		{"2026-03-04 09:15", false, jobs{daily: true}}, // retry after a failed 9:00
		{"2026-03-04 09:15", true, jobs{tick: true}},
		{"2026-03-04 16:00", true, jobs{tick: true, hourly: true, digest: true}},
		{"2026-03-07 16:00", true, jobs{tick: true, hourly: true}}, // Saturday
	} {
		if got := due(at(c.when), c.have); got != c.want {
			t.Errorf("%s have=%v: got %+v, want %+v", c.when, c.have, got, c.want)
		}
	}
}

func TestWeb(t *testing.T) {
	root := t.TempDir()
	os.WriteFile(filepath.Join(root, "index.html"), []byte("home"), 0o644)
	os.Mkdir(filepath.Join(root, "assets"), 0o755)
	os.WriteFile(filepath.Join(root, "assets", "a.js"), []byte("js"), 0o644)
	data := filepath.Join(t.TempDir(), "snapshots.json")
	os.WriteFile(data, []byte("{}"), 0o644)

	pub, priv, _ := ed25519.GenerateKey(nil)
	followed := make(chan struct{})
	handle := func(i *discordgo.Interaction, respond discord.Responder) {
		if i.Type == discordgo.InteractionPing {
			respond(&discordgo.InteractionResponse{Type: discordgo.InteractionResponsePong})
			return
		}
		if err := respond(&discordgo.InteractionResponse{Type: discordgo.InteractionResponseDeferredMessageUpdate}); err != nil {
			t.Error(err)
		}
		close(followed)
	}
	srv := httptest.NewServer(newHandler(root, data, pub, handle))
	defer srv.Close()

	for path, want := range map[string]string{"/": "home", "/fx": "home", "/assets/": "home", "/assets/a.js": "js", "/data/snapshots.json": "{}", "/healthz": "ok\n"} {
		resp, err := http.Get(srv.URL + path)
		if err != nil {
			t.Fatal(err)
		}
		got, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		if string(got) != want {
			t.Errorf("%s: got %q, want %q", path, got, want)
		}
	}

	post := func(body string, sign bool) (int, string) {
		req, _ := http.NewRequest("POST", srv.URL+"/interactions", bytes.NewBufferString(body))
		sig := make([]byte, ed25519.SignatureSize)
		if sign {
			sig = ed25519.Sign(priv, []byte("123"+body))
		}
		req.Header.Set("X-Signature-Ed25519", hex.EncodeToString(sig))
		req.Header.Set("X-Signature-Timestamp", "123")
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		got, _ := io.ReadAll(resp.Body)
		return resp.StatusCode, string(got)
	}
	if code, _ := post(`{"type":1}`, false); code != 401 {
		t.Errorf("bad signature: got %d", code)
	}
	if code, body := post(`{"type":1}`, true); code != 200 || !strings.Contains(body, `"type":1`) {
		t.Errorf("ping: %d %s", code, body)
	}
	if code, body := post(`{"type":3,"data":{"custom_id":"x","component_type":2}}`, true); code != 200 || !strings.Contains(body, `"type":6`) {
		t.Errorf("deferred: %d %s", code, body)
	}
	select {
	case <-followed:
	case <-time.After(2 * time.Second):
		t.Error("follow-up work never ran")
	}
}

func TestStepSurvivesFailure(t *testing.T) {
	step("panics", func() error { panic("x") })
	step("fails", func() error { return errors.New("x") })
}
