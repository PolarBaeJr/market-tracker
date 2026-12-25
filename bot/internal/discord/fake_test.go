package discord

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/bwmarrin/discordgo"

	"github.com/PolarBaeJr/market-tracker/bot/internal/market"
	"github.com/PolarBaeJr/market-tracker/bot/internal/sources"
	"github.com/PolarBaeJr/market-tracker/bot/internal/store"
)

type fakeMessage struct {
	ID         string           `json:"id"`
	Author     map[string]any   `json:"author"`
	Embeds     []map[string]any `json:"embeds"`
	Components json.RawMessage  `json:"components"`
}

// fakeDiscord stands in for the REST API underneath the real discordgo client.
type fakeDiscord struct {
	mu       sync.Mutex
	next     int
	channels map[string][]*fakeMessage
	guilds   []string
	edits    int
	webhook  []map[string]any // follow-up edits to interaction replies

	failEdit   int  // status to return for edits
	failSend   int  // status to return for sends, without creating
	loseReply  bool // create the message, then fail the connection
	failSearch bool
}

func (f *fakeDiscord) count(ch string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.channels[ch])
}

func (f *fakeDiscord) RoundTrip(r *http.Request) (*http.Response, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	reply := func(status int, v any) (*http.Response, error) {
		raw, _ := json.Marshal(v)
		return &http.Response{StatusCode: status, Status: http.StatusText(status), Header: http.Header{},
			Body: io.NopCloser(strings.NewReader(string(raw))), Request: r}, nil
	}
	if r.URL.Host != "discord.com" {
		return nil, errors.New("unexpected host " + r.URL.Host)
	}
	var body []byte
	if r.Body != nil {
		body, _ = io.ReadAll(r.Body)
	}
	_, path, _ := strings.Cut(r.URL.Path, "/api/v")
	_, path, _ = strings.Cut(path, "/")
	p := strings.Split(path, "/")
	switch {
	case path == "users/@me":
		return reply(200, map[string]any{"id": "bot"})
	case path == "users/@me/guilds":
		out := []map[string]any{}
		for _, g := range f.guilds {
			out = append(out, map[string]any{"id": g})
		}
		return reply(200, out)
	case p[0] == "guilds" && len(p) == 2:
		return reply(200, map[string]any{"id": p[1], "system_channel_id": "sys-" + p[1]})
	case p[0] == "webhooks":
		var m map[string]any
		json.Unmarshal(body, &m)
		f.webhook = append(f.webhook, m)
		return reply(200, map[string]any{"id": "reply"})
	case p[0] == "channels" && p[2] == "messages":
		ch := p[1]
		switch r.Method {
		case http.MethodGet:
			if f.failSearch {
				return reply(500, map[string]any{})
			}
			out := []*fakeMessage{}
			for i := len(f.channels[ch]) - 1; i >= 0; i-- {
				out = append(out, f.channels[ch][i])
			}
			return reply(200, out)
		case http.MethodPost:
			if f.failSend != 0 {
				return reply(f.failSend, map[string]any{"code": 50013, "message": "no"})
			}
			f.next++
			m := &fakeMessage{ID: fmt.Sprint("m", f.next), Author: map[string]any{"id": "bot"}}
			json.Unmarshal(body, m)
			f.channels[ch] = append(f.channels[ch], m)
			if f.loseReply {
				return nil, errors.New("connection reset")
			}
			return reply(200, m)
		case http.MethodPatch:
			if f.failEdit != 0 {
				return reply(f.failEdit, map[string]any{})
			}
			for _, m := range f.channels[ch] {
				if m.ID == p[3] {
					json.Unmarshal(body, m)
					f.edits++
					return reply(200, m)
				}
			}
			return reply(404, map[string]any{"code": 10008, "message": "Unknown Message"})
		}
	}
	return reply(404, map[string]any{"code": 0, "message": "unhandled " + path})
}

type offline struct{}

func (offline) RoundTrip(*http.Request) (*http.Response, error) { return nil, errors.New("offline") }

var noon = time.Date(2026, 3, 4, 17, 0, 0, 0, time.UTC) // a Wednesday, 12:00 in Toronto

// setup returns a bot whose market has fired an alert today.
func setup(t *testing.T, cfg Config, instruments int) (*Bot, *fakeDiscord) {
	t.Helper()
	st, err := store.Open(filepath.Join(t.TempDir(), "market.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	loc, err := time.LoadLocation("America/Toronto")
	if err != nil {
		t.Fatal(err)
	}
	src := sources.New("", "")
	src.HTTP.Transport = offline{}
	src.Pause = 0
	m := market.New(st, src, loc)
	m.Now = func() time.Time { return noon }
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	old, now := 0.170, 0.175
	must(st.SaveSnapshot(&store.Snapshot{Day: "2026-03-03", Timestamp: "x", Rates: store.Rates{HKDCAD: &old}}))
	must(st.SaveSnapshot(&store.Snapshot{Day: "2026-03-04", Timestamp: "x", Rates: store.Rates{HKDCAD: &now}}))
	for i := range instruments {
		id := fmt.Sprintf("stooq:s%02d.us", i)
		must(st.SaveInstrument(store.Instrument{ID: id, Kind: "stock", Source: "stooq", Symbol: id[6:], Name: id, Currency: "USD", IncludeInDigest: true, Enabled: true}))
		must(st.SaveQuotes("2026-03-04", noon, map[string]store.Quote{id: {Price: 100 + float64(i), TS: store.Stamp(noon)}}))
	}
	cfg.Token = "test"
	b, err := New(cfg, m)
	must(err)
	f := &fakeDiscord{channels: map[string][]*fakeMessage{}, guilds: []string{"g1"}}
	b.s.Client = &http.Client{Transport: f}
	return b, f
}

// press simulates a button click and returns the first response.
func press(b *Bot, id string) *discordgo.InteractionResponse {
	return pressOn(b, "", id)
}

func pressOn(b *Bot, message, id string) *discordgo.InteractionResponse {
	return send(b, &discordgo.Interaction{
		Type: discordgo.InteractionMessageComponent, Message: &discordgo.Message{ID: message}, Data: discordgo.MessageComponentInteractionData{CustomID: id},
	})
}

func command(b *Bot, name string, options ...*discordgo.ApplicationCommandInteractionDataOption) *discordgo.InteractionResponse {
	return send(b, &discordgo.Interaction{
		Type: discordgo.InteractionApplicationCommand, Data: discordgo.ApplicationCommandInteractionData{Name: name, Options: options},
	})
}

func subcommand(name string, kv ...any) *discordgo.ApplicationCommandInteractionDataOption {
	o := &discordgo.ApplicationCommandInteractionDataOption{Name: name, Type: discordgo.ApplicationCommandOptionSubCommand}
	for i := 0; i < len(kv); i += 2 {
		o.Options = append(o.Options, &discordgo.ApplicationCommandInteractionDataOption{Name: kv[i].(string), Value: kv[i+1]})
	}
	return o
}

func send(b *Bot, i *discordgo.Interaction) *discordgo.InteractionResponse {
	i.AppID, i.Token, i.GuildID, i.ChannelID = "app", "tok", "g1", "c1"
	i.Member = &discordgo.Member{User: &discordgo.User{ID: "u1"}}
	var first *discordgo.InteractionResponse
	b.Handle(i, func(r *discordgo.InteractionResponse) error {
		if first == nil {
			first = r
		}
		return nil
	})
	return first
}
