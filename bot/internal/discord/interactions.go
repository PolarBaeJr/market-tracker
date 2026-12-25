package discord

import (
	"cmp"
	"fmt"
	"log/slog"
	"strconv"
	"strings"

	"github.com/bwmarrin/discordgo"

	"github.com/PolarBaeJr/market-tracker/bot/internal/render"
	"github.com/PolarBaeJr/market-tracker/bot/internal/sources"
	"github.com/PolarBaeJr/market-tracker/bot/internal/store"
)

// Responder sends the first reply to an interaction. The gateway and the HTTP
// endpoint each supply their own.
type Responder func(*discordgo.InteractionResponse) error

type (
	reply    = discordgo.InteractionResponseData
	response = discordgo.InteractionResponse
)

// request is one interaction being handled.
type request struct {
	*discordgo.Interaction
	bot      *Bot
	respond  Responder
	deferred bool
}

func userID(i *discordgo.Interaction) string {
	if i.Member != nil && i.Member.User != nil {
		return i.Member.User.ID
	}
	if i.User != nil {
		return i.User.ID
	}
	return ""
}

// Handle answers one interaction. It blocks until any follow-up work is done.
func (b *Bot) Handle(i *discordgo.Interaction, respond Responder) {
	r := &request{Interaction: i, bot: b, respond: respond}
	defer func() {
		if p := recover(); p != nil {
			slog.Error("interaction panicked", "panic", p)
			r.finish(private("⚠️ internal error; check the logs."), nil)
		}
	}()
	var err error
	switch i.Type {
	case discordgo.InteractionPing:
		err = respond(&response{Type: discordgo.InteractionResponsePong})
	case discordgo.InteractionApplicationCommand:
		err = r.command()
	case discordgo.InteractionMessageComponent:
		err = r.component()
	case discordgo.InteractionModalSubmit:
		err = r.modal()
	}
	if err != nil {
		slog.Error("interaction failed", "err", err)
	}
}

func private(text string) *reply {
	return &reply{Content: text, Flags: discordgo.MessageFlagsEphemeral}
}

func (r *request) send(kind discordgo.InteractionResponseType, d *reply) error {
	if d != nil {
		// discordgo writes nil slices as null.
		if d.Embeds == nil {
			d.Embeds = []*discordgo.MessageEmbed{}
		}
		if d.Components == nil {
			d.Components = []discordgo.MessageComponent{}
		}
	}
	return r.respond(&response{Type: kind, Data: d})
}

func (r *request) message(d *reply) error {
	return r.send(discordgo.InteractionResponseChannelMessageWithSource, d)
}
func (r *request) update(d *reply) error {
	return r.send(discordgo.InteractionResponseUpdateMessage, d)
}

// later acknowledges now, because Discord drops replies after three seconds.
// The real answer goes out through finish.
func (r *request) later(kind discordgo.InteractionResponseType) error {
	r.deferred = true
	return r.respond(&response{Type: kind, Data: &reply{
		Flags: discordgo.MessageFlagsEphemeral, Embeds: []*discordgo.MessageEmbed{}, Components: []discordgo.MessageComponent{},
	}})
}

// finish delivers d, or err as a private message, before or after deferral.
func (r *request) finish(d *reply, err error) error {
	if err != nil {
		slog.Error("command failed", "err", err)
		d = private("⚠️ " + err.Error())
	}
	if !r.deferred {
		return r.message(d)
	}
	embeds, components := d.Embeds, d.Components
	if embeds == nil {
		embeds = []*discordgo.MessageEmbed{}
	}
	if components == nil {
		components = []discordgo.MessageComponent{}
	}
	_, err = r.bot.s.InteractionResponseEdit(r.Interaction, &discordgo.WebhookEdit{Content: &d.Content, Embeds: &embeds, Components: &components})
	return err
}

// ----- slash commands -----

type args map[string]*discordgo.ApplicationCommandInteractionDataOption

func (a args) str(name string) string {
	if o := a[name]; o != nil {
		// Channel options also arrive as a string id.
		if s, ok := o.Value.(string); ok {
			return strings.TrimSpace(s)
		}
	}
	return ""
}

func (a args) num(name string) *float64 {
	if o := a[name]; o != nil {
		if v, ok := o.Value.(float64); ok {
			return &v
		}
	}
	return nil
}

func (a args) flag(name string, fallback bool) bool {
	if o := a[name]; o != nil {
		if v, ok := o.Value.(bool); ok {
			return v
		}
	}
	return fallback
}

func (r *request) command() error {
	data := r.ApplicationCommandData()
	options, action := data.Options, ""
	if len(options) > 0 && options[0].Type == discordgo.ApplicationCommandOptionSubCommand {
		action, options = options[0].Name, options[0].Options
	}
	a := args{}
	for _, o := range options {
		a[o.Name] = o
	}
	switch data.Name {
	case "ping":
		return r.message(private("pong 🟢"))
	case "help":
		return r.message(private(helpText))
	case "alerts":
		return r.finish(r.alerts(action, a))
	case "digest":
		if action == "now" || action == "" {
			if err := r.later(discordgo.InteractionResponseDeferredChannelMessageWithSource); err != nil {
				return err
			}
			return r.finish(r.digestNow(a.flag("preview", false)))
		}
		return r.finish(r.digestSettings(action, a))
	case "track":
		if err := r.later(discordgo.InteractionResponseDeferredChannelMessageWithSource); err != nil {
			return err
		}
		return r.finish(r.track(a.str("symbol"), pick{Name: a.str("name"), Shares: a.num("shares"), Cost: a.num("cost")}))
	case "holding", "instrument":
		text, err := r.manage(data.Name, action, a)
		if err != nil {
			return r.message(private("⚠️ " + err.Error()))
		}
		return r.message(private("✅ ```\n" + render.Truncate(text, 1900) + "\n```"))
	}
	return r.message(private("⚠️ unknown command."))
}

func (r *request) manage(entity, action string, a args) (string, error) {
	m := r.bot.market
	if entity == "holding" {
		id := a.str("instrument")
		switch action {
		case "set":
			shares, cost := a.num("shares"), a.num("cost")
			if shares == nil || cost == nil {
				return "", fmt.Errorf("shares and cost are required")
			}
			return m.SetHolding(id, *shares, *cost, a.str("notes"))
		case "remove":
			return m.RemoveHolding(id)
		case "list":
			return m.ListHoldings()
		}
		return "", fmt.Errorf("unknown subcommand %q", action)
	}
	switch action {
	case "add":
		return m.AddInstrument(store.Instrument{
			ID: a.str("id"), Kind: a.str("kind"), Source: a.str("source"), Symbol: a.str("symbol"),
			Name: a.str("name"), Currency: a.str("currency"), IncludeInDigest: a.flag("digest", true),
		})
	case "list":
		return m.ListInstruments()
	}
	return m.ChangeInstrument(action, a.str("id"))
}

var needServer = "⚠️ run this inside a server."

func (r *request) alerts(action string, a args) (*reply, error) {
	if r.GuildID == "" {
		return private(needServer), nil
	}
	st, key := r.bot.store, alertChannel+r.GuildID
	switch action {
	case "set":
		ch := a.str("channel")
		if err := st.SetSetting(key, ch); err != nil {
			return nil, err
		}
		return private("✅ Alerts will post to <#" + ch + ">." + r.forcedNote()), nil
	case "clear":
		// The cached default can hold an old override, so pick it again too.
		cached, err := r.bot.defaults()
		if err != nil {
			return nil, err
		}
		delete(cached, r.GuildID)
		if err := r.bot.saveDefaults(cached); err != nil {
			return nil, err
		}
		if err := st.DeleteSettings(key); err != nil {
			return nil, err
		}
		return private("✅ Override cleared, back to the system channel." + r.forcedNote()), nil
	case "show":
		ch, err := st.Setting(key)
		if err != nil {
			return nil, err
		}
		if ch != "" {
			return private("Alerts currently post to <#" + ch + "> (override)." + r.forcedNote()), nil
		}
		return private("No override set; using this server's system channel." + r.forcedNote()), nil
	}
	return private("⚠️ unknown subcommand."), nil
}

// forcedNote explains why per-server choices have no effect.
func (r *request) forcedNote() string {
	if ch := r.bot.cfg.ChannelID; ch != "" {
		return "\nNote: `DISCORD_CHANNEL_ID` is set on the server, so posts go to <#" + ch + "> regardless."
	}
	return ""
}

func (r *request) digestNow(preview bool) (*reply, error) {
	if preview {
		pages, err := r.bot.DigestPages()
		if err != nil {
			return nil, err
		}
		embed, components, err := r.bot.paged(newToken(), pages)
		if err != nil {
			return nil, err
		}
		return &reply{Embeds: []*discordgo.MessageEmbed{embed}, Components: components}, nil
	}
	channels, err := r.bot.PostDigest()
	if err != nil {
		return nil, err
	}
	return private("✅ Digest updated in <#" + strings.Join(channels, ">, <#") + ">."), nil
}

func (r *request) digestSettings(action string, a args) (*reply, error) {
	if r.GuildID == "" {
		return private(needServer), nil
	}
	st, key := r.bot.store, digestChannel+r.GuildID
	switch action {
	case "channel":
		ch := a.str("channel")
		if err := st.SetSetting(key, ch); err != nil {
			return nil, err
		}
		return private("✅ Digest will post to <#" + ch + ">." + r.forcedNote()), nil
	case "channel_clear":
		if err := st.DeleteSettings(key); err != nil {
			return nil, err
		}
		return private("✅ Override cleared, digest will share the alerts channel."), nil
	case "channel_show":
		ch, err := st.Setting(key)
		if err != nil {
			return nil, err
		}
		if ch != "" {
			return private("Digest currently posts to <#" + ch + ">." + r.forcedNote()), nil
		}
		return private("No override set, digest goes to the alerts channel."), nil
	case "hourly":
		return r.hourly(a)
	}
	return private("⚠️ unknown subcommand."), nil
}

func (r *request) hourly(a args) (*reply, error) {
	st, key := r.bot.store, hourlyChannel+r.GuildID
	switch a.str("state") {
	case "on":
		override, err := st.Setting(alertChannel + r.GuildID)
		if err != nil {
			return nil, err
		}
		ch := cmp.Or(a.str("channel"), override, r.bot.cfg.ChannelID)
		if ch == "" {
			return private("⚠️ no channel to post to. Either pass `channel:` or run `/alerts set` first so I know where to send."), nil
		}
		if err := st.SetSetting(key, ch); err != nil {
			return nil, err
		}
		return private("✅ Hourly snapshot ON · posting to <#" + ch + ">."), nil
	case "off":
		if err := st.DeleteSettings(key); err != nil {
			return nil, err
		}
		return private("✅ Hourly snapshot OFF for this server."), nil
	}
	ch, err := st.Setting(key)
	if err != nil {
		return nil, err
	}
	if ch != "" {
		return private("Hourly snapshot is ON · posting to <#" + ch + ">."), nil
	}
	return private("Hourly snapshot is OFF for this server."), nil
}

// ----- /track -----

// pick is a stored /track request waiting for the user to choose a match.
type pick struct {
	User       string
	Name       string
	Shares     *float64
	Cost       *float64
	Candidates []sources.Candidate
}

func (r *request) track(query string, p pick) (*reply, error) {
	found := r.bot.market.Sources.Detect(query, 20)
	switch len(found) {
	case 0:
		return private(fmt.Sprintf("⚠️ couldn't find `%s` on any source. Try a more specific symbol "+
			"(e.g. include the exchange like `3750.HK`) or `/instrument add` with an explicit source.", query)), nil
	case 1:
		return r.finishTrack(found[0], p)
	}
	token := newToken()
	p.User, p.Candidates = userID(r.Interaction), found
	if err := r.bot.store.SaveChoice(token, p.User, p); err != nil {
		return nil, err
	}
	var options []discordgo.SelectMenuOption
	for i, c := range found {
		desc := cmp.Or(c.Exchange, c.Kind)
		if c.Currency != "" {
			desc += " · " + c.Currency
		}
		options = append(options, discordgo.SelectMenuOption{
			Label: render.Truncate(c.Name, 90), Value: strconv.Itoa(i), Description: render.Truncate(c.Symbol+" · "+desc, 90),
		})
	}
	options = append(options, discordgo.SelectMenuOption{Label: "Cancel", Value: "cancel", Description: "Don't track anything",
		Emoji: &discordgo.ComponentEmoji{Name: "✖️"}})
	d := private(fmt.Sprintf("Multiple matches for `%s`. Pick which one to track:", query))
	d.Components = []discordgo.MessageComponent{discordgo.ActionsRow{Components: []discordgo.MessageComponent{
		discordgo.SelectMenu{MenuType: discordgo.StringSelectMenu, CustomID: "track_pick:" + token, Placeholder: "Choose an instrument…", Options: options},
	}}}
	return d, nil
}

func (r *request) finishTrack(c sources.Candidate, p pick) (*reply, error) {
	m, name := r.bot.market, cmp.Or(p.Name, c.Name)
	if _, err := m.AddInstrument(store.Instrument{
		ID: c.ID(), Kind: c.Kind, Source: c.Source, Symbol: c.Symbol, Name: name, Currency: c.Currency, IncludeInDigest: true,
	}); err != nil {
		return nil, err
	}
	lines := []string{
		fmt.Sprintf("✅ Tracking **%s** (`%s`)", name, c.ID()),
		fmt.Sprintf("source: `%s` · symbol: `%s` · currency: `%s` · kind: `%s`", c.Source, c.Symbol, cmp.Or(c.Currency, "?"), c.Kind),
	}
	if p.Shares != nil && p.Cost != nil {
		if _, err := m.SetHolding(c.ID(), *p.Shares, *p.Cost, ""); err != nil {
			return nil, err
		}
		lines = append(lines, fmt.Sprintf("Holding set: %g @ %g %s", *p.Shares, *p.Cost, c.Currency))
	} else if p.Shares != nil || p.Cost != nil {
		lines = append(lines, "(provide both `shares` and `cost` to record a holding)")
	}
	// Show it on the live message now rather than at the next tick.
	if err := m.TickInstruments(); err != nil {
		slog.Error("tick after track failed", "err", err)
	}
	if err := r.bot.PublishLive(); err != nil {
		slog.Error("live refresh after track failed", "err", err)
	}
	return private(strings.Join(lines, "\n")), nil
}

// ----- buttons, menus and modals -----

func modal(id, title string, input discordgo.TextInput) *response {
	return &response{Type: discordgo.InteractionResponseModal, Data: &reply{
		CustomID: id, Title: title, Embeds: []*discordgo.MessageEmbed{},
		Components: []discordgo.MessageComponent{discordgo.ActionsRow{Components: []discordgo.MessageComponent{input}}},
	}}
}

func (r *request) component() error {
	data := r.MessageComponentData()
	action, rest := splitID(data.CustomID)
	switch action {
	case "alerts_track":
		return r.respond(modal("alerts_track_submit", "Track New Instrument", discordgo.TextInput{
			CustomID: "symbol", Style: discordgo.TextInputShort, Label: "Symbol or name",
			Placeholder: "e.g. AAPL · bitcoin · 0700.HK · CATL", Required: true, MaxLength: 64,
		}))
	case "alerts_refresh", "alerts_page", "alerts_filter", "alerts_clear_filter":
		return r.liveButton(action, rest)
	case "history":
		return r.history("", 0, r.message)
	case "history_page", "history_older", "history_newer":
		day, page := splitID(rest)
		n, _ := strconv.Atoi(page)
		return r.history(day, n, r.update)
	case "history_pick":
		if len(data.Values) != 1 {
			return r.message(private("⚠️ Invalid choice."))
		}
		return r.history(data.Values[0], 0, r.update)
	case "pages":
		return r.turnPage(rest)
	case "track_pick":
		return r.picked(rest, data.Values)
	case "digest_page":
		return r.message(private("⚠️ This digest expired. Run `/digest now` again."))
	}
	return r.respond(&response{Type: discordgo.InteractionResponseDeferredMessageUpdate})
}

// stale answers clicks on a leftover copy of the live message, pointing to the
// one the bot keeps editing. It reports whether it replied.
func (r *request) stale() (bool, error) {
	id, err := r.bot.store.Setting(messageKey("live", r.ChannelID))
	if err != nil {
		return true, r.finish(nil, err)
	}
	if id == "" || r.Message == nil || r.Message.ID == id {
		return false, nil
	}
	return true, r.message(private(fmt.Sprintf("This is an old copy. The live message is here: https://discord.com/channels/%s/%s/%s",
		cmp.Or(r.GuildID, "@me"), r.ChannelID, id)))
}

func (r *request) liveButton(action, arg string) error {
	st := r.bot.store
	if done, err := r.stale(); done || err != nil {
		return err
	}
	switch action {
	case "alerts_filter":
		return r.respond(modal("alerts_filter_submit", "Filter Live Alerts", discordgo.TextInput{
			CustomID: "query", Style: discordgo.TextInputShort, Label: "Name or category contains",
			Placeholder: "e.g. bitcoin · hkd · stocks", MaxLength: 64,
		}))
	case "alerts_refresh":
		if err := r.later(discordgo.InteractionResponseDeferredMessageUpdate); err != nil {
			return err
		}
		if err := r.bot.CheckAlerts(); err != nil {
			slog.Error("refresh failed", "err", err)
		}
		d, err := r.liveReply()
		if err != nil {
			return err // keep the message as it is
		}
		return r.finish(d, nil)
	case "alerts_page":
		if err := st.SetSetting(pageKey(r.ChannelID), arg); err != nil {
			return r.finish(nil, err)
		}
	case "alerts_clear_filter":
		if err := st.DeleteSettings(filterKey(r.ChannelID), pageKey(r.ChannelID)); err != nil {
			return r.finish(nil, err)
		}
	}
	return r.updateLive()
}

func (r *request) liveReply() (*reply, error) {
	entities, err := r.bot.market.Entities()
	if err != nil {
		return nil, err
	}
	embed, components, err := r.bot.liveView(r.ChannelID, entities)
	if err != nil {
		return nil, err
	}
	return &reply{Embeds: []*discordgo.MessageEmbed{embed}, Components: components}, nil
}

func (r *request) updateLive() error {
	d, err := r.liveReply()
	if err != nil {
		return r.finish(nil, err)
	}
	return r.update(d)
}

// history shows a past day in a message only the user can see. An empty day
// means the most recent one.
func (r *request) history(day string, page int, deliver func(*reply) error) error {
	d, err := r.historyReply(day, page)
	if err != nil {
		return r.finish(nil, err)
	}
	return deliver(d)
}

func (r *request) historyReply(day string, page int) (*reply, error) {
	m, today := r.bot.market, r.bot.market.Today()
	recent, err := m.Store.DaysBefore(today, 25) // the most a menu can hold
	if err != nil {
		return nil, err
	}
	if len(recent) == 0 {
		return private("No previous days recorded yet."), nil
	}
	day = cmp.Or(day, recent[0])
	date, err := store.ParseDay(day)
	if err != nil {
		return nil, err
	}
	entities, err := m.EntitiesOn(day)
	if err != nil {
		return nil, err
	}
	before, err := m.Store.DaysBefore(day, 1)
	if err != nil {
		return nil, err
	}
	newer, err := m.Store.DayAfter(day, today)
	if err != nil {
		return nil, err
	}
	older := strings.Join(before, "")
	pages := render.History(entities, date)
	page = max(0, min(page, len(pages)-1))

	var options []discordgo.SelectMenuOption
	for _, o := range recent {
		t, err := store.ParseDay(o)
		if err != nil {
			continue
		}
		options = append(options, discordgo.SelectMenuOption{Label: t.Format("Mon Jan 02, 2006"), Value: o, Default: o == day})
	}
	d := private("")
	d.Embeds = pages[page : page+1]
	d.Components = append([]discordgo.MessageComponent{
		discordgo.ActionsRow{Components: []discordgo.MessageComponent{
			discordgo.SelectMenu{MenuType: discordgo.StringSelectMenu, CustomID: "history_pick", Placeholder: "Jump to a recent day…", Options: options},
		}},
		discordgo.ActionsRow{Components: []discordgo.MessageComponent{
			button("◀ Older day", "history_older:"+older+":0", "", discordgo.PrimaryButton, older == ""),
			button("Newer day ▶", "history_newer:"+newer+":0", "", discordgo.PrimaryButton, newer == ""),
		}},
	}, pager("history_page:"+day, page, len(pages))...)
	return d, nil
}

func (r *request) turnPage(rest string) error {
	token, index := splitID(rest)
	var pages []*discordgo.MessageEmbed
	ok, err := r.bot.store.LoadPages(token, &pages)
	if err != nil {
		return r.finish(nil, err)
	}
	n, err := strconv.Atoi(index)
	if !ok || err != nil || n < 0 || n >= len(pages) {
		return r.message(private("⚠️ These pages have expired."))
	}
	return r.update(&reply{Embeds: pages[n : n+1], Components: pager("pages:"+token, n, len(pages))})
}

func (r *request) picked(token string, values []string) error {
	var p pick
	ok, err := r.bot.store.LoadChoice(token, &p)
	if err != nil {
		return r.finish(nil, err)
	}
	if !ok {
		return r.update(&reply{Content: "⚠️ That picker expired. Run `/track` again."})
	}
	if p.User != userID(r.Interaction) {
		return r.message(private("⚠️ Only the user who ran the command can pick."))
	}
	n := -1
	if len(values) == 1 && values[0] != "cancel" {
		if n, err = strconv.Atoi(values[0]); err != nil || n < 0 || n >= len(p.Candidates) {
			return r.message(private("⚠️ Invalid choice."))
		}
	}
	won, err := r.bot.store.TakeChoice(token)
	if err != nil {
		return r.finish(nil, err)
	}
	if !won {
		return r.respond(&response{Type: discordgo.InteractionResponseDeferredMessageUpdate})
	}
	if n < 0 {
		return r.update(&reply{Content: "Cancelled, nothing added."})
	}
	if err := r.later(discordgo.InteractionResponseDeferredMessageUpdate); err != nil {
		return err
	}
	return r.finish(r.finishTrack(p.Candidates[n], p))
}

func (r *request) modal() error {
	data := r.ModalSubmitData()
	action, _ := splitID(data.CustomID)
	value := ""
	for _, row := range data.Components {
		if ar, ok := row.(*discordgo.ActionsRow); ok {
			for _, c := range ar.Components {
				if in, ok := c.(*discordgo.TextInput); ok {
					value = strings.TrimSpace(in.Value)
				}
			}
		}
	}
	switch action {
	case "alerts_track_submit":
		if err := r.later(discordgo.InteractionResponseDeferredChannelMessageWithSource); err != nil {
			return err
		}
		return r.finish(r.track(value, pick{}))
	case "alerts_filter_submit":
		st := r.bot.store
		err := st.DeleteSettings(filterKey(r.ChannelID), pageKey(r.ChannelID))
		if err == nil && value != "" {
			err = st.SetSetting(filterKey(r.ChannelID), value)
		}
		if err != nil {
			return r.finish(nil, err)
		}
		return r.updateLive()
	}
	return r.message(private("⚠️ unknown form."))
}
