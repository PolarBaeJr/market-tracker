package app

import (
	"crypto/ed25519"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"time"

	"github.com/bwmarrin/discordgo"

	"github.com/PolarBaeJr/market-tracker/bot/internal/discord"
)

type interactionHandler func(*discordgo.Interaction, discord.Responder)

// newHandler serves the dashboard, its data file and Discord interactions.
func newHandler(webRoot, dataFile string, key ed25519.PublicKey, handle interactionHandler) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) { io.WriteString(w, "ok\n") })
	mux.HandleFunc("GET /data/snapshots.json", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		http.ServeFile(w, r, dataFile)
	})
	files := http.FileServer(http.Dir(webRoot))
	mux.HandleFunc("GET /", func(w http.ResponseWriter, r *http.Request) {
		name := filepath.Join(webRoot, filepath.FromSlash(path.Clean("/"+r.URL.Path)))
		if info, err := os.Stat(name); err != nil || info.IsDir() {
			// Client-side routes all load the single-page app.
			http.ServeFile(w, r, filepath.Join(webRoot, "index.html"))
			return
		}
		files.ServeHTTP(w, r)
	})
	if len(key) == ed25519.PublicKeySize && handle != nil {
		mux.HandleFunc("POST /interactions", interactions(key, handle))
	}
	return mux
}

// interactions supports apps that have an Interactions Endpoint URL set in the
// Developer Portal. Discord then sends commands here and not to the gateway.
func interactions(key ed25519.PublicKey, handle interactionHandler) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
		if !discordgo.VerifyInteraction(r, key) {
			http.Error(w, "invalid signature", http.StatusUnauthorized)
			return
		}
		var i discordgo.Interaction
		if err := json.NewDecoder(r.Body).Decode(&i); err != nil {
			http.Error(w, "bad request", http.StatusBadRequest)
			return
		}
		type pending struct {
			resp *discordgo.InteractionResponse
			done chan error
		}
		first := make(chan pending)
		finished := make(chan struct{})
		// Follow-up work outlives this request, so it runs in its own goroutine.
		// Respond returns only once the reply is written, which keeps a
		// follow-up edit from overtaking it.
		go func() {
			defer close(finished)
			handle(&i, func(resp *discordgo.InteractionResponse) error {
				p := pending{resp, make(chan error, 1)}
				select {
				case first <- p:
					return <-p.done
				case <-time.After(3 * time.Second):
					return http.ErrHandlerTimeout
				}
			})
		}()
		select {
		case p := <-first:
			w.Header().Set("Content-Type", "application/json")
			err := json.NewEncoder(w).Encode(p.resp)
			if err == nil {
				err = http.NewResponseController(w).Flush()
			}
			p.done <- err
		case <-finished:
			http.Error(w, "no response", http.StatusInternalServerError)
		case <-time.After(5 * time.Second):
			slog.Warn("interaction handler too slow")
			http.Error(w, "timeout", http.StatusGatewayTimeout)
		}
	}
}
