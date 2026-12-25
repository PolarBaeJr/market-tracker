// Package discord posts to channels and answers slash commands via discordgo.
package discord

import (
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"sync"
	"syscall"
	"time"

	"github.com/bwmarrin/discordgo"

	"github.com/PolarBaeJr/market-tracker/bot/internal/market"
	"github.com/PolarBaeJr/market-tracker/bot/internal/store"
)

type Config struct {
	Token     string
	AppID     string // looked up from the token when empty
	GuildID   string // registers commands to one server instead of globally
	ChannelID string // forces alerts and digests into one channel
}

type Bot struct {
	cfg    Config
	s      *discordgo.Session
	market *market.Market
	store  *store.Store

	mu     sync.Mutex
	userID string
}

func New(cfg Config, m *market.Market) (*Bot, error) {
	s, err := discordgo.New("Bot " + cfg.Token)
	if err != nil {
		return nil, err
	}
	// Slash commands arrive without any intents.
	s.Identify.Intents = discordgo.IntentsNone
	s.Identify.Presence = discordgo.GatewayStatusUpdate{
		Status: "online",
		Game:   discordgo.Activity{Name: "the market", Type: discordgo.ActivityTypeWatching},
	}
	// discordgo resends a request after a 502, but Discord may already have
	// created the message by then. Retrying is handled in PublishLive.
	s.MaxRestRetries = 0
	b := &Bot{cfg: cfg, s: s, market: m, store: m.Store}
	s.AddHandler(func(s *discordgo.Session, i *discordgo.InteractionCreate) {
		b.Handle(i.Interaction, func(r *discordgo.InteractionResponse) error { return s.InteractionRespond(i.Interaction, r) })
	})
	s.AddHandler(func(_ *discordgo.Session, r *discordgo.Ready) {
		slog.Info("discord gateway ready", "user", r.User.Username)
	})
	return b, nil
}

// Connect opens the gateway, retrying until it succeeds or stop closes.
// discordgo reconnects by itself after the first success.
func (b *Bot) Connect(stop <-chan struct{}) {
	for wait := time.Second; ; wait = min(wait*2, 5*time.Minute) {
		err := b.s.Open()
		if err == nil {
			return
		}
		slog.Error("discord gateway connect failed", "err", err, "retry_in", wait)
		select {
		case <-stop:
			return
		case <-time.After(wait):
		}
	}
}

func (b *Bot) Close() { b.s.Close() }

// self is the bot's own user id.
func (b *Bot) self() (string, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.userID == "" {
		u, err := b.s.User("@me")
		if err != nil {
			return "", err
		}
		b.userID = u.ID
	}
	return b.userID, nil
}

// Register replaces the bot's slash commands with the current set.
func (b *Bot) Register() error {
	app := b.cfg.AppID
	if app == "" {
		var err error
		if app, err = b.self(); err != nil {
			return err
		}
	}
	done, err := b.s.ApplicationCommandBulkOverwrite(app, b.cfg.GuildID, commands)
	if err == nil {
		slog.Info("slash commands registered", "count", len(done), "guild", b.cfg.GuildID)
	}
	return err
}

// ----- channel resolution -----

const defaultChannelsKey = "default_channels"

// Setting keys that hold a per-guild channel choice.
const (
	alertChannel  = "alert_channel:"
	digestChannel = "digest_channel:"
	hourlyChannel = "hourly_channel:"
)

// defaults is the cached map of guild id to automatically chosen channel.
func (b *Bot) defaults() (map[string]string, error) {
	raw, err := b.store.Setting(defaultChannelsKey)
	out := map[string]string{}
	if err == nil && raw != "" && json.Unmarshal([]byte(raw), &out) != nil {
		out = map[string]string{}
	}
	return out, err
}

func (b *Bot) saveDefaults(m map[string]string) error {
	raw, err := json.Marshal(m)
	if err != nil {
		return err
	}
	return b.store.SetSetting(defaultChannelsKey, string(raw))
}

// guildChannels returns the first configured override in prefixes for each
// guild, then fallback if given. Results never contain the same channel twice.
func (b *Bot) guildChannels(prefixes []string, useDefault bool) ([]string, error) {
	cached, err := b.defaults()
	if err != nil {
		return nil, err
	}
	var guilds []string
	list, err := b.s.UserGuilds(200, "", "", false)
	if err != nil {
		slog.Warn("could not list guilds; using cached ones", "err", err)
		for id := range cached {
			guilds = append(guilds, id)
		}
	}
	for _, g := range list {
		guilds = append(guilds, g.ID)
	}
	var out []string
	seen := map[string]bool{}
	learned := false
	for _, g := range guilds {
		ch := ""
		for _, p := range prefixes {
			if ch == "" {
				if ch, err = b.store.Setting(p + g); err != nil {
					return nil, err
				}
			}
		}
		if ch == "" && useDefault {
			if ch = cached[g]; ch == "" {
				if ch = b.pickChannel(g); ch != "" {
					cached[g], learned = ch, true
				}
			}
		}
		if ch != "" && !seen[ch] {
			seen[ch] = true
			out = append(out, ch)
		}
	}
	if learned {
		err = b.saveDefaults(cached)
	} else {
		err = nil
	}
	return out, err
}

// pickChannel prefers the system channel, then the topmost text channel.
func (b *Bot) pickChannel(guild string) string {
	if g, err := b.s.Guild(guild); err == nil && g.SystemChannelID != "" {
		return g.SystemChannelID
	}
	list, err := b.s.GuildChannels(guild)
	if err != nil {
		slog.Warn("could not list channels", "guild", guild, "err", err)
		return ""
	}
	var best *discordgo.Channel
	for _, c := range list {
		if (c.Type == discordgo.ChannelTypeGuildText || c.Type == discordgo.ChannelTypeGuildNews) && (best == nil || c.Position < best.Position) {
			best = c
		}
	}
	if best == nil {
		return ""
	}
	return best.ID
}

func (b *Bot) alertChannels() ([]string, error) {
	if b.cfg.ChannelID != "" {
		return []string{b.cfg.ChannelID}, nil
	}
	return b.guildChannels([]string{alertChannel}, true)
}

func (b *Bot) digestChannels() ([]string, error) {
	if b.cfg.ChannelID != "" {
		return []string{b.cfg.ChannelID}, nil
	}
	return b.guildChannels([]string{digestChannel, alertChannel}, true)
}

// hourlyChannels only returns guilds that ran `/digest hourly state:on`.
// DISCORD_CHANNEL_ID deliberately does not count as opting in.
func (b *Bot) hourlyChannels() ([]string, error) {
	return b.guildChannels([]string{hourlyChannel}, false)
}

// ----- error classification -----

func apiCode(err error) int {
	var re *discordgo.RESTError
	if errors.As(err, &re) && re.Message != nil {
		return re.Message.Code
	}
	return 0
}

// rejected reports whether Discord definitely refused the request. Timeouts
// and 5xx responses are ambiguous: the message may exist anyway.
func rejected(err error) bool {
	var re *discordgo.RESTError
	return errors.As(err, &re) && re.Response != nil && re.Response.StatusCode < 500
}

// lock holds an exclusive file lock, so the server and any CLI command run
// with `docker exec` cannot both decide to post.
func (b *Bot) lock() (func(), error) {
	f, err := os.OpenFile(b.store.Path()+".post.lock", os.O_CREATE|os.O_RDWR, 0o644)
	if err != nil {
		return nil, err
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX); err != nil {
		f.Close()
		return nil, fmt.Errorf("lock: %w", err)
	}
	return func() { f.Close() }, nil
}
