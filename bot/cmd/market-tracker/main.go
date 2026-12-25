// Command market-tracker is the bot, scheduler and dashboard server.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"syscall"
	_ "time/tzdata" // the container image has no zoneinfo

	"github.com/PolarBaeJr/market-tracker/bot/internal/app"
	"github.com/PolarBaeJr/market-tracker/bot/internal/discord"
	"github.com/PolarBaeJr/market-tracker/bot/internal/render"
	"github.com/PolarBaeJr/market-tracker/bot/internal/store"
)

const usage = `usage: market-tracker <command>

  serve                      run everything (default)
  daily | tick               run one collection pass
  digest [--dry-run]         update the digest message
  hourly                     update the hourly message in opted-in servers
  quote AMOUNT               convert an HKD amount at today's rates
  probe SYMBOL               test Yahoo and Stooq for a symbol, e.g. AAPL
  export [PATH]              write the dashboard JSON
  backfill [--days N] [--force]
  import DIR                 import legacy snapshot_YYYYMMDD.json files
  sync FILE                  replace the watchlist and holdings from TOML
  register                   register slash commands
  holding set ID --shares N --cost N [--notes TEXT]
  holding remove ID | holding list
  instrument add ID KIND SOURCE SYMBOL NAME [--currency CUR] [--no-digest]
  instrument remove|disable|enable ID | instrument list
`

var errUsage = errors.New("bad arguments; run `market-tracker help`")

func main() {
	args := os.Args[1:]
	if len(args) == 0 {
		args = []string{"serve"}
	}
	if args[0] == "help" || args[0] == "-h" || args[0] == "--help" {
		fmt.Print(usage)
		return
	}
	if err := run(args[0], args[1:]); err != nil {
		slog.Error(err.Error())
		os.Exit(1)
	}
}

func run(cmd string, args []string) error {
	cfg, err := app.ConfigFromEnv()
	if err != nil {
		return err
	}
	a, err := app.New(cfg)
	if err != nil {
		return err
	}
	defer a.Close()

	say := func(text string, err error) error {
		if err == nil {
			fmt.Println(text)
		}
		return err
	}
	switch cmd {
	case "serve":
		ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
		defer stop()
		return a.Serve(ctx)
	case "daily":
		return a.Daily()
	case "tick":
		return a.Tick()
	case "digest":
		fs := flag.NewFlagSet("digest", flag.ContinueOnError)
		dry := fs.Bool("dry-run", false, "print only")
		if err := fs.Parse(args); err != nil {
			return err
		}
		if *dry {
			pages, err := discord.DigestPages(a.Market)
			return say(render.PlainText(pages), err)
		}
		if a.Bot == nil {
			return errors.New("DISCORD_BOT_TOKEN not set")
		}
		ch, err := a.Bot.PostDigest()
		fmt.Printf("targeted %d channel(s)\n", len(ch))
		return err
	case "hourly":
		if a.Bot == nil {
			return errors.New("DISCORD_BOT_TOKEN not set")
		}
		ch, err := a.Bot.PostHourly()
		fmt.Printf("targeted %d channel(s)\n", len(ch))
		return err
	case "register":
		if a.Bot == nil {
			return errors.New("DISCORD_BOT_TOKEN not set")
		}
		return a.Bot.Register()
	case "quote":
		if len(args) != 1 {
			return errUsage
		}
		amount, err := strconv.ParseFloat(args[0], 64)
		if err != nil {
			return errUsage
		}
		return say(a.Market.QuoteText(amount))
	case "probe":
		if len(args) != 1 {
			return errUsage
		}
		return say(a.Market.Sources.Probe(args[0]), nil)
	case "export":
		path := a.DataFile()
		if len(args) > 0 {
			path = args[0]
		}
		return say("wrote "+path, a.Market.Export(path))
	case "backfill":
		fs := flag.NewFlagSet("backfill", flag.ContinueOnError)
		days, force := fs.Int("days", 365, "days back from today"), fs.Bool("force", false, "overwrite existing rows")
		if err := fs.Parse(args); err != nil {
			return err
		}
		written, skipped, err := a.Market.Backfill(*days, *force)
		return say(fmt.Sprintf("wrote %d rows, skipped %d existing", written, skipped), err)
	case "import":
		if len(args) != 1 {
			return errUsage
		}
		return importLegacy(a.Market.Store, args[0])
	case "sync":
		if len(args) != 1 {
			return errUsage
		}
		raw, err := os.ReadFile(args[0])
		if err != nil {
			return err
		}
		n, err := a.Market.SyncConfig(raw)
		return say(fmt.Sprintf("synced %d instruments", n), err)
	case "holding":
		return holding(a, args, say)
	case "instrument":
		return instrument(a, args, say)
	}
	return errUsage
}

func holding(a *app.App, args []string, say func(string, error) error) error {
	switch {
	case len(args) == 1 && args[0] == "list":
		return say(a.Market.ListHoldings())
	case len(args) == 2 && args[0] == "remove":
		return say(a.Market.RemoveHolding(args[1]))
	case len(args) >= 2 && args[0] == "set":
		fs := flag.NewFlagSet("holding set", flag.ContinueOnError)
		shares, cost := fs.Float64("shares", -1, "share count"), fs.Float64("cost", -1, "average cost per share")
		notes := fs.String("notes", "", "optional note")
		if err := fs.Parse(args[2:]); err != nil {
			return err
		}
		if *shares < 0 || *cost < 0 {
			return errors.New("--shares and --cost are required")
		}
		return say(a.Market.SetHolding(args[1], *shares, *cost, *notes))
	}
	return errUsage
}

func instrument(a *app.App, args []string, say func(string, error) error) error {
	switch {
	case len(args) == 1 && args[0] == "list":
		return say(a.Market.ListInstruments())
	case len(args) >= 6 && args[0] == "add":
		fs := flag.NewFlagSet("instrument add", flag.ContinueOnError)
		currency, skip := fs.String("currency", "", "native currency"), fs.Bool("no-digest", false, "leave out of the digest")
		if err := fs.Parse(args[6:]); err != nil {
			return err
		}
		return say(a.Market.AddInstrument(store.Instrument{ID: args[1], Kind: args[2], Source: args[3],
			Symbol: args[4], Name: args[5], Currency: *currency, IncludeInDigest: !*skip}))
	case len(args) == 2:
		return say(a.Market.ChangeInstrument(args[0], args[1]))
	}
	return errUsage
}

// importLegacy loads the per-day JSON files that predate SQLite. Days already
// in the database are left alone.
func importLegacy(st *store.Store, dir string) error {
	files, err := filepath.Glob(filepath.Join(dir, "snapshot_????????.json"))
	if err != nil {
		return err
	}
	n := 0
	for _, f := range files {
		d := filepath.Base(f)[len("snapshot_"):]
		day := d[:4] + "-" + d[4:6] + "-" + d[6:8]
		if _, err := store.ParseDay(day); err != nil {
			continue
		}
		if exists, err := st.HasSnapshot(day); err != nil {
			return err
		} else if exists {
			continue
		}
		raw, err := os.ReadFile(f)
		if err != nil {
			return err
		}
		snap := store.Snapshot{}
		if err := json.Unmarshal(raw, &snap); err != nil {
			slog.Warn("skipping unreadable file", "file", f, "err", err)
			continue
		}
		snap.Day = day
		if err := st.SaveSnapshot(&snap); err != nil {
			return err
		}
		n++
	}
	fmt.Printf("imported %d of %d snapshots\n", n, len(files))
	return nil
}
