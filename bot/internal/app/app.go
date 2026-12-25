// Package app wires the bot together and runs it as one process. The schedule,
// the gateway, slash commands and the dashboard used to be separate processes
// that could race each other into posting twice.
package app

import (
	"context"
	"crypto/ed25519"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	bot "github.com/PolarBaeJr/market-tracker/bot"
	"github.com/PolarBaeJr/market-tracker/bot/internal/discord"
	"github.com/PolarBaeJr/market-tracker/bot/internal/market"
	"github.com/PolarBaeJr/market-tracker/bot/internal/sources"
	"github.com/PolarBaeJr/market-tracker/bot/internal/store"
)

type Config struct {
	DataDir   string
	WebRoot   string
	Addr      string
	Loc       *time.Location
	PublicKey ed25519.PublicKey
	FredKey   string
	TwelveKey string
	Discord   discord.Config
}

func env(key, fallback string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return fallback
}

// ConfigFromEnv reads the same variables the Python deployment used.
func ConfigFromEnv() (Config, error) {
	home, _ := os.UserHomeDir()
	c := Config{
		DataDir:   env("DATA_DIR", filepath.Join(home, "fx_monitor")),
		WebRoot:   env("WEB_ROOT", "website/dist"),
		Addr:      env("LISTEN_ADDR", ":8080"),
		FredKey:   env("FRED_API_KEY", ""),
		TwelveKey: env("TWELVEDATA_API_KEY", ""),
		Discord: discord.Config{
			Token:     env("DISCORD_BOT_TOKEN", ""),
			AppID:     env("DISCORD_APPLICATION_ID", ""),
			GuildID:   env("DISCORD_GUILD_ID", ""),
			ChannelID: env("DISCORD_CHANNEL_ID", ""),
		},
	}
	var err error
	if c.Loc, err = time.LoadLocation(env("TZ", "America/Toronto")); err != nil {
		return c, fmt.Errorf("TZ: %w", err)
	}
	if raw := env("DISCORD_PUBLIC_KEY", ""); raw != "" {
		key, err := hex.DecodeString(raw)
		if err != nil || len(key) != ed25519.PublicKeySize {
			return c, errors.New("DISCORD_PUBLIC_KEY must be 64 hex characters")
		}
		c.PublicKey = key
	}
	return c, nil
}

type App struct {
	Cfg    Config
	Market *market.Market
	Bot    *discord.Bot // nil without DISCORD_BOT_TOKEN
}

func New(cfg Config) (*App, error) {
	st, err := store.Open(filepath.Join(cfg.DataDir, "market.db"))
	if err != nil {
		return nil, err
	}
	src := sources.New(cfg.FredKey, cfg.TwelveKey)
	// The Chrome-style client connects directly, so behind a proxy the ordinary
	// one is used.
	if env("HTTPS_PROXY", env("https_proxy", "")) == "" {
		src.Yahoo = sources.NewChromeClient(nil)
	}
	a := &App{Cfg: cfg, Market: market.New(st, src, cfg.Loc)}
	if cfg.Discord.Token != "" {
		if a.Bot, err = discord.New(cfg.Discord, a.Market); err != nil {
			return nil, err
		}
	}
	return a, nil
}

func (a *App) Close() { a.Market.Store.Close() }

// DataFile is the dashboard JSON path.
func (a *App) DataFile() string { return filepath.Join(a.Cfg.DataDir, "snapshots.json") }

func (a *App) checkAlerts() error {
	if a.Bot == nil {
		return nil
	}
	return a.Bot.CheckAlerts()
}

// Daily takes the full snapshot, checks alerts and refreshes the dashboard.
func (a *App) Daily() error {
	return errors.Join(a.Market.TickInstruments(), a.Market.RunDaily(), a.checkAlerts(), a.Market.Export(a.DataFile()))
}

// Tick is the light refresh that runs every 15 minutes.
func (a *App) Tick() error {
	return errors.Join(a.Market.TickInstruments(), a.Market.TickFX(), a.checkAlerts(), a.Market.Export(a.DataFile()))
}

// step runs one job, logging errors and surviving panics.
func step(name string, fn func() error) {
	defer func() {
		if p := recover(); p != nil {
			slog.Error("job panicked", "job", name, "panic", p)
		}
	}()
	start := time.Now()
	if err := fn(); err != nil {
		slog.Error("job failed", "job", name, "err", err)
		return
	}
	slog.Info("job done", "job", name, "took", time.Since(start).Round(time.Millisecond))
}

const slotLength = 15 * time.Minute

type jobs struct{ daily, tick, hourly, digest bool }

// due decides what runs for the slot starting at t. haveToday is whether the
// daily snapshot exists; if the 9:00 run failed it is retried every slot.
func due(t time.Time, haveToday bool) jobs {
	h, m := t.Hour(), t.Minute()
	daily := (h == 9 && m == 0) || (h >= 9 && !haveToday)
	weekday := t.Weekday() != time.Saturday && t.Weekday() != time.Sunday
	return jobs{daily: daily, tick: !daily, hourly: m == 0, digest: weekday && h == 16 && m == 0}
}

// schedule runs every slot in order on this goroutine, so jobs never overlap.
func (a *App) schedule(ctx context.Context) {
	next := time.Now().Truncate(slotLength).Add(slotLength)
	for {
		select {
		case <-ctx.Done():
			return
		case <-time.After(time.Until(next)):
		}
		slot := next
		next = next.Add(slotLength)
		late := time.Since(slot)
		if late > time.Hour {
			continue // e.g. the host was suspended
		}
		have, err := a.Market.Store.HasSnapshot(a.Market.Today())
		if err != nil {
			slog.Error("schedule", "err", err)
		}
		j := due(slot.In(a.Cfg.Loc), have)
		if j.daily {
			step("daily", a.Daily)
		} else if late < slotLength {
			step("tick", a.Tick)
		}
		if a.Bot == nil {
			continue
		}
		if j.hourly {
			step("hourly", func() error { _, err := a.Bot.PostHourly(); return err })
		}
		if j.digest {
			step("digest", func() error { _, err := a.Bot.PostDigest(); return err })
		}
	}
}

// Serve runs the dashboard, the Discord bot and the schedule until ctx ends.
func (a *App) Serve(ctx context.Context) error {
	step("seed", func() error {
		return a.Market.SeedIfEmpty(filepath.Join(a.Cfg.DataDir, "instruments.toml"), bot.ExampleInstruments)
	})
	var handle interactionHandler
	if a.Bot != nil {
		handle = a.Bot.Handle
		go func() {
			step("register commands", a.Bot.Register)
			a.Bot.Connect(ctx.Done())
		}()
		defer a.Bot.Close()
	} else {
		slog.Warn("DISCORD_BOT_TOKEN not set; running the dashboard only")
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		step("daily", a.Daily) // fresh data right after a deploy
		a.schedule(ctx)
	}()

	srv := &http.Server{
		Addr:              a.Cfg.Addr,
		Handler:           newHandler(a.Cfg.WebRoot, a.DataFile(), a.Cfg.PublicKey, handle),
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       2 * time.Minute,
	}
	failed := make(chan error, 1)
	go func() { failed <- srv.ListenAndServe() }()
	slog.Info("listening", "addr", a.Cfg.Addr)
	select {
	case err := <-failed:
		return err
	case <-ctx.Done():
	}
	// Let a job that is mid-post finish recording what it sent.
	shut, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	err := srv.Shutdown(shut)
	select {
	case <-done:
	case <-shut.Done():
	}
	return err
}
