package discord

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"strconv"
	"strings"

	"github.com/bwmarrin/discordgo"

	"github.com/PolarBaeJr/market-tracker/bot/internal/market"
	"github.com/PolarBaeJr/market-tracker/bot/internal/render"
)

// Titles identify the bot's own messages when searching a channel.
const (
	liveTitle   = "📊 Live Market Snapshot"
	hourlyTitle = "🕒 Hourly Market Snapshot"
)

func filterKey(channel string) string { return "live_filter:" + channel }
func pageKey(channel string) string   { return "live_page:" + channel }

// messageKey stores the id of the one message of a kind in a channel.
func messageKey(kind, channel string) string { return kind + "_message:" + channel }

// CheckAlerts runs detection and refreshes the live message.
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
	return b.PublishLive()
}

// PublishLive refreshes the live message in every alert channel.
func (b *Bot) PublishLive() error {
	channels, err := b.alertChannels()
	if err != nil {
		return err
	}
	entities, err := b.market.Entities()
	if err != nil || len(entities) == 0 {
		return err
	}
	return b.publish("live", liveTitle, channels, func(ch string) (*discordgo.MessageEmbed, []discordgo.MessageComponent, error) {
		return b.liveView(ch, entities)
	})
}

type viewFunc func(channel string) (*discordgo.MessageEmbed, []discordgo.MessageComponent, error)

// publish keeps exactly one message of kind in each channel, editing it forever.
func (b *Bot) publish(kind, title string, channels []string, view viewFunc) error {
	unlock, err := b.lock()
	if err != nil {
		return err
	}
	defer unlock()
	var errs []error
	for _, ch := range channels {
		if err := b.upsert(kind, title, ch, view); err != nil {
			errs = append(errs, fmt.Errorf("%s message in %s: %w", kind, ch, err))
		}
	}
	return errors.Join(errs...)
}

// upsert edits the channel's message. It creates one only when it is certain
// that none exists; every uncertain outcome is left for the next run.
// The caller must hold the lock.
func (b *Bot) upsert(kind, title, channel string, view viewFunc) error {
	embed, components, err := view(channel)
	if err != nil {
		return err
	}
	key := messageKey(kind, channel)
	id, err := b.store.Setting(key)
	if err != nil {
		return err
	}
	if id == "" {
		// Adopt a message from an earlier version, or from a send that timed
		// out after Discord created it.
		if id, err = b.findMessage(channel, title); err != nil {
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
		// Forget a deleted id so that the next run searches the channel.
		return errors.Join(err, b.store.DeleteSettings(key))
	}
	return b.store.SetSetting(key, msg.ID)
}

// findMessage returns this bot's newest recent message with the given title.
func (b *Bot) findMessage(channel, title string) (string, error) {
	me, err := b.self()
	if err != nil {
		return "", err
	}
	msgs, err := b.s.ChannelMessages(channel, 100, "", "", "")
	if err != nil {
		return "", err
	}
	for _, m := range msgs {
		if m.Author != nil && m.Author.ID == me && len(m.Embeds) > 0 && strings.HasPrefix(m.Embeds[0].Title, title) {
			return m.ID, nil
		}
	}
	return "", nil
}

// liveView renders the channel's current filter and page selection.
func (b *Bot) liveView(channel string, entities []market.Entity) (*discordgo.MessageEmbed, []discordgo.MessageComponent, error) {
	filter, err := b.store.Setting(filterKey(channel))
	if err != nil {
		return nil, nil, err
	}
	raw, err := b.store.Setting(pageKey(channel))
	if err != nil {
		return nil, nil, err
	}
	pages := render.Live(liveTitle, entities, filter, b.market.LocalNow())
	page, _ := strconv.Atoi(raw)
	page = max(0, min(page, len(pages)-1))
	return pages[page], liveComponents(page, len(pages), filter != ""), nil
}

func button(label, id, emoji string, style discordgo.ButtonStyle, disabled bool) discordgo.Button {
	b := discordgo.Button{Label: label, CustomID: id, Style: style, Disabled: disabled}
	if emoji != "" {
		b.Emoji = &discordgo.ComponentEmoji{Name: emoji}
	}
	return b
}

func liveComponents(page, total int, filtered bool) []discordgo.MessageComponent {
	filterStyle := discordgo.SecondaryButton
	if filtered {
		filterStyle = discordgo.PrimaryButton
	}
	row := []discordgo.MessageComponent{
		button("Refresh", "alerts_refresh", "🔄", discordgo.SecondaryButton, false),
		button("Track", "alerts_track", "➕", discordgo.SuccessButton, false),
		button("Filter", "alerts_filter", "🔍", filterStyle, false),
		button("History", "history", "🗓️", discordgo.SecondaryButton, false),
	}
	if filtered {
		row = append(row, button("Clear filter", "alerts_clear_filter", "", discordgo.DangerButton, false))
	}
	return append([]discordgo.MessageComponent{discordgo.ActionsRow{Components: row}}, pager("alerts_page", page, total)...)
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

// ----- digest and hourly -----

func newToken() string {
	raw := make([]byte, 8)
	rand.Read(raw) // never fails
	return hex.EncodeToString(raw)
}

// paged stores pages for the buttons under token and returns the first one.
func (b *Bot) paged(token string, pages []*discordgo.MessageEmbed) (*discordgo.MessageEmbed, []discordgo.MessageComponent, error) {
	if len(pages) > 1 {
		if err := b.store.SavePages(token, pages); err != nil {
			return nil, nil, err
		}
	}
	return pages[0], pager("pages:"+token, 0, len(pages)), nil
}

func (b *Bot) publishPages(kind, title string, channels []string, pages []*discordgo.MessageEmbed) error {
	return b.publish(kind, title, channels, func(ch string) (*discordgo.MessageEmbed, []discordgo.MessageComponent, error) {
		return b.paged(kind+"-"+ch, pages)
	})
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

// PostDigest updates the digest message in every digest channel.
func (b *Bot) PostDigest() ([]string, error) {
	pages, err := b.DigestPages()
	if err != nil {
		return nil, err
	}
	channels, err := b.digestChannels()
	if err != nil {
		return nil, err
	}
	if len(channels) == 0 {
		return nil, errors.New("no digest channel found; is the bot in a server?")
	}
	return channels, b.publishPages("digest", render.DigestTitle, channels, pages)
}

// PostHourly updates the opt-in hourly message.
func (b *Bot) PostHourly() ([]string, error) {
	channels, err := b.hourlyChannels()
	if err != nil || len(channels) == 0 {
		return nil, err
	}
	entities, err := b.market.Entities()
	if err != nil || len(entities) == 0 {
		return nil, err
	}
	return channels, b.publishPages("hourly", hourlyTitle, channels, render.Live(hourlyTitle, entities, "", b.market.LocalNow()))
}

// splitID separates "prefix:rest".
func splitID(id string) (string, string) {
	a, rest, _ := strings.Cut(id, ":")
	return a, rest
}
