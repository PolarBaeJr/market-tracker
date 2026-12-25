package discord

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"strconv"
	"strings"
	"time"

	"github.com/bwmarrin/discordgo"

	"github.com/PolarBaeJr/market-tracker/bot/internal/market"
	"github.com/PolarBaeJr/market-tracker/bot/internal/render"
	"github.com/PolarBaeJr/market-tracker/bot/internal/store"
)

const liveTitle = "📊 Live Market Snapshot"

func liveKey(channel, day string) string   { return "alert_msg:" + channel + ":" + day }
func filterKey(channel, day string) string { return "alert_filter:" + channel + ":" + day }
func pageKey(channel, day string) string   { return "alert_page:" + channel + ":" + day }

// ----- live message: exactly one per channel per day -----

// CheckAlerts runs detection and refreshes the live message once anything has
// fired today.
func (b *Bot) CheckAlerts() error {
	channels, err := b.alertChannels()
	if err != nil || len(channels) == 0 {
		return err
	}
	fired, err := b.market.Detect()
	if err != nil {
		return err
	}
	if fired > 0 {
		slog.Info("alerts fired", "count", fired)
	}
	all, err := b.store.AlertsOn(b.market.Today())
	if err != nil || len(all) == 0 {
		return err
	}
	return b.publishTo(channels)
}

// PublishLive refreshes the live message in every alert channel.
func (b *Bot) PublishLive() error {
	channels, err := b.alertChannels()
	if err != nil {
		return err
	}
	return b.publishTo(channels)
}

func (b *Bot) publishTo(channels []string) error {
	unlock, err := b.lock()
	if err != nil {
		return err
	}
	defer unlock()
	entities, err := b.market.Entities()
	if err != nil || len(entities) == 0 {
		return err
	}
	var errs []error
	for _, ch := range channels {
		if err := b.publishChannel(ch, entities); err != nil {
			errs = append(errs, fmt.Errorf("live message in %s: %w", ch, err))
		}
	}
	return errors.Join(errs...)
}

// publishChannel edits today's message. It creates one only when it is certain
// that none exists; every uncertain outcome is left for the next tick.
// The caller must hold the lock.
func (b *Bot) publishChannel(channel string, entities []market.Entity) error {
	day := b.market.Today()
	embed, components, err := b.liveView(channel, entities)
	if err != nil {
		return err
	}
	key := liveKey(channel, day)
	id, err := b.store.Setting(key)
	if err != nil {
		return err
	}
	if id == "" {
		// An earlier attempt may have timed out after Discord created it.
		if id, err = b.findLive(channel, day); err != nil {
			return fmt.Errorf("look for existing message: %w", err)
		}
		if id != "" {
			if err := b.store.SetSetting(key, id); err != nil {
				return err
			}
		}
	}
	if id != "" {
		empty, embeds := "", []*discordgo.MessageEmbed{embed}
		_, err := b.s.ChannelMessageEditComplex(&discordgo.MessageEdit{
			Channel: channel, ID: id, Content: &empty, Embeds: &embeds, Components: &components,
		})
		if err == nil {
			return nil
		}
		if apiCode(err) != discordgo.ErrCodeUnknownMessage {
			return err
		}
		// Someone deleted it, so a replacement is not a duplicate.
	}
	msg, err := b.s.ChannelMessageSendComplex(channel, &discordgo.MessageSend{
		Embeds: []*discordgo.MessageEmbed{embed}, Components: components,
	})
	if err != nil {
		// Forget a deleted id so that the next tick searches the channel.
		return errors.Join(err, b.store.DeleteSettings(key))
	}
	return b.store.SetSetting(key, msg.ID)
}

// findLive searches recent messages for this bot's live message for day.
func (b *Bot) findLive(channel, day string) (string, error) {
	me, err := b.self()
	if err != nil {
		return "", err
	}
	msgs, err := b.s.ChannelMessages(channel, 100, "", "", "")
	if err != nil {
		return "", err
	}
	for _, m := range msgs {
		if m.Author == nil || m.Author.ID != me {
			continue
		}
		for _, row := range m.Components {
			r, ok := row.(*discordgo.ActionsRow)
			if !ok {
				continue
			}
			for _, c := range r.Components {
				if btn, ok := c.(*discordgo.Button); ok && btn.CustomID == "alerts_refresh:"+day {
					return m.ID, nil
				}
			}
		}
	}
	return "", nil
}

// liveView renders the channel's current filter and page selection.
func (b *Bot) liveView(channel string, entities []market.Entity) (*discordgo.MessageEmbed, []discordgo.MessageComponent, error) {
	day := b.market.Today()
	filter, err := b.store.Setting(filterKey(channel, day))
	if err != nil {
		return nil, nil, err
	}
	raw, err := b.store.Setting(pageKey(channel, day))
	if err != nil {
		return nil, nil, err
	}
	pages := render.Live(liveTitle, entities, filter, b.market.LocalNow())
	page, _ := strconv.Atoi(raw)
	page = max(0, min(page, len(pages)-1))
	return pages[page], liveComponents(day, page, len(pages), filter != ""), nil
}

func button(label, id, emoji string, style discordgo.ButtonStyle, disabled bool) discordgo.Button {
	b := discordgo.Button{Label: label, CustomID: id, Style: style, Disabled: disabled}
	if emoji != "" {
		b.Emoji = &discordgo.ComponentEmoji{Name: emoji}
	}
	return b
}

func liveComponents(day string, page, total int, filtered bool) []discordgo.MessageComponent {
	filterStyle := discordgo.SecondaryButton
	if filtered {
		filterStyle = discordgo.PrimaryButton
	}
	row := []discordgo.MessageComponent{
		button("Refresh", "alerts_refresh:"+day, "🔄", discordgo.SecondaryButton, false),
		button("Track", "alerts_track:"+day, "➕", discordgo.SuccessButton, false),
		button("Filter", "alerts_filter:"+day, "🔍", filterStyle, false),
	}
	if filtered {
		row = append(row, button("Clear filter", "alerts_clear_filter:"+day, "", discordgo.DangerButton, false))
	}
	return append([]discordgo.MessageComponent{discordgo.ActionsRow{Components: row}}, pager("alerts_page:"+day, page, total)...)
}

// pager is a Prev/Next row, or nothing for a single page.
func pager(prefix string, page, total int) []discordgo.MessageComponent {
	if total <= 1 {
		return []discordgo.MessageComponent{}
	}
	return []discordgo.MessageComponent{discordgo.ActionsRow{Components: []discordgo.MessageComponent{
		button("◀ Prev", fmt.Sprintf("%s:%d", prefix, page-1), "", discordgo.SecondaryButton, page <= 0),
		button(fmt.Sprintf("Page %d / %d", page+1, total), "noop:"+prefix, "", discordgo.SecondaryButton, true),
		button("Next ▶", fmt.Sprintf("%s:%d", prefix, page+1), "", discordgo.SecondaryButton, page >= total-1),
	}}}
}

// ----- digest and hourly: one message each, however many pages -----

func newToken() string {
	raw := make([]byte, 8)
	rand.Read(raw) // never fails
	return hex.EncodeToString(raw)
}

// pagedMessage stores pages for the buttons and returns the first page.
func (b *Bot) pagedMessage(pages []*discordgo.MessageEmbed) (*discordgo.MessageSend, error) {
	msg := &discordgo.MessageSend{Embeds: pages[:1]}
	if len(pages) > 1 {
		token := newToken()
		if err := b.store.SavePages(token, pages); err != nil {
			return nil, err
		}
		msg.Components = pager("pages:"+token, 0, len(pages))
	}
	return msg, nil
}

// postOnce sends pages as one message per channel. With a slot, each channel
// gets that slot's post at most once, across restarts and processes.
func (b *Bot) postOnce(slot string, channels []string, pages []*discordgo.MessageEmbed) (int, error) {
	msg, err := b.pagedMessage(pages)
	if err != nil {
		return 0, err
	}
	sent := 0
	var errs []error
	for _, ch := range channels {
		claim := slot + ":" + ch
		if slot != "" {
			won, err := b.store.Claim(claim)
			if err != nil {
				errs = append(errs, err)
				continue
			}
			if !won {
				slog.Info("already posted; skipping", "slot", slot, "channel", ch)
				continue
			}
		}
		if _, err := b.s.ChannelMessageSendComplex(ch, msg); err != nil {
			errs = append(errs, fmt.Errorf("post to %s: %w", ch, err))
			if slot != "" && rejected(err) {
				errs = append(errs, b.store.Unclaim(claim))
			}
			continue
		}
		sent++
	}
	return sent, errors.Join(errs...)
}

// DigestPages renders today's market-close digest.
func (b *Bot) DigestPages() ([]*discordgo.MessageEmbed, error) { return DigestPages(b.market) }

func DigestPages(m *market.Market) ([]*discordgo.MessageEmbed, error) {
	entities, err := m.Entities()
	if err != nil {
		return nil, err
	}
	p, err := m.Portfolio(m.Today())
	if err != nil {
		return nil, err
	}
	return render.Digest(entities, p, m.LocalNow()), nil
}

// PostDigest posts the digest. A scheduled digest goes out once per day; a
// manual one always posts.
func (b *Bot) PostDigest(scheduled bool) (int, error) {
	pages, err := b.DigestPages()
	if err != nil {
		return 0, err
	}
	channels, err := b.digestChannels()
	if err != nil {
		return 0, err
	}
	if len(channels) == 0 {
		return 0, errors.New("no digest channel found; is the bot in a server?")
	}
	slot := ""
	if scheduled {
		slot = "digest:" + b.market.Today()
	}
	return b.postOnce(slot, channels, pages)
}

// PostHourly posts the opt-in hourly snapshot, once per clock hour.
func (b *Bot) PostHourly() (int, error) {
	channels, err := b.hourlyChannels()
	if err != nil || len(channels) == 0 {
		return 0, err
	}
	entities, err := b.market.Entities()
	if err != nil || len(entities) == 0 {
		return 0, err
	}
	now := b.market.LocalNow()
	return b.postOnce("hourly:"+store.Stamp(now.Truncate(time.Hour)), channels,
		render.Live("🕒 Hourly Market Snapshot", entities, "", now))
}

// splitID separates "prefix:rest".
func splitID(id string) (string, string) {
	a, rest, _ := strings.Cut(id, ":")
	return a, rest
}
