package discord

import (
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/bwmarrin/discordgo"
)

var oneChannel = Config{ChannelID: "c1"}

func TestLiveMessageIsEditedNotReposted(t *testing.T) {
	b, f := setup(t, oneChannel, 2)
	for range 4 {
		if err := b.CheckAlerts(); err != nil {
			t.Fatal(err)
		}
	}
	if f.count("c1") != 1 || f.edits != 3 {
		t.Fatalf("messages=%d edits=%d, want 1 and 3", f.count("c1"), f.edits)
	}
}

// The original bug: any failed edit was treated as "message gone".
func TestFailedEditDoesNotRepost(t *testing.T) {
	for _, status := range []int{400, 403, 500, 502, 503} {
		b, f := setup(t, oneChannel, 1)
		if err := b.CheckAlerts(); err != nil {
			t.Fatal(err)
		}
		f.failEdit = status
		if err := b.CheckAlerts(); err == nil {
			t.Errorf("status %d: expected an error", status)
		}
		f.failEdit = 0
		if err := b.CheckAlerts(); err != nil {
			t.Fatal(err)
		}
		if n := f.count("c1"); n != 1 {
			t.Errorf("status %d: %d messages, want 1", status, n)
		}
	}
}

func TestLostReplyIsAdopted(t *testing.T) {
	b, f := setup(t, oneChannel, 1)
	f.loseReply = true
	if err := b.CheckAlerts(); err == nil {
		t.Fatal("expected an error")
	}
	f.loseReply = false
	// While the channel cannot be searched, nothing may be posted.
	f.failSearch = true
	if err := b.CheckAlerts(); err == nil {
		t.Fatal("expected an error")
	}
	f.failSearch = false
	if err := b.CheckAlerts(); err != nil {
		t.Fatal(err)
	}
	if f.count("c1") != 1 || f.edits != 1 {
		t.Fatalf("messages=%d edits=%d, want 1 and 1", f.count("c1"), f.edits)
	}
}

func TestDeletedMessageIsReplacedOnce(t *testing.T) {
	b, f := setup(t, oneChannel, 1)
	b.CheckAlerts()
	f.channels["c1"] = nil
	b.CheckAlerts()
	b.CheckAlerts()
	if n := f.count("c1"); n != 1 {
		t.Fatalf("%d messages, want 1", n)
	}
}

func TestConcurrentRefreshesPostOnce(t *testing.T) {
	b, f := setup(t, oneChannel, 3)
	var wg sync.WaitGroup
	for range 12 {
		wg.Go(func() { b.CheckAlerts() })
	}
	wg.Wait()
	if n := f.count("c1"); n != 1 {
		t.Fatalf("%d messages, want 1", n)
	}
}

func TestGuildsSharingAChannelPostOnce(t *testing.T) {
	b, f := setup(t, Config{}, 1)
	f.guilds = []string{"g1", "g2"}
	b.store.SetSetting(alertChannel+"g1", "same")
	b.store.SetSetting(alertChannel+"g2", "same")
	if err := b.CheckAlerts(); err != nil {
		t.Fatal(err)
	}
	if n := f.count("same"); n != 1 {
		t.Fatalf("%d messages, want 1", n)
	}
}

func TestDigestIsOneMessageForever(t *testing.T) {
	b, f := setup(t, oneChannel, 30)
	pages, err := b.DigestPages()
	if err != nil || len(pages) < 2 {
		t.Fatalf("want a multi-page digest, got %d pages (%v)", len(pages), err)
	}
	for day := range 3 {
		b.market.Now = func() time.Time { return noon.AddDate(0, 0, day) }
		if _, err := b.PostDigest(); err != nil {
			t.Fatal(err)
		}
	}
	command(b, "digest", subcommand("now"))
	if f.count("c1") != 1 || f.edits != 3 || len(f.channels["c1"][0].Embeds) != 1 {
		t.Fatalf("messages=%d edits=%d, want 1 and 3", f.count("c1"), f.edits)
	}
	// The remaining pages are reachable through the buttons.
	raw := string(f.channels["c1"][0].Components)
	_, rest, ok := strings.Cut(raw, `"custom_id":"pages:`)
	token, _, _ := strings.Cut(rest, ":")
	if !ok {
		t.Fatalf("no pager in %s", raw)
	}
	r := press(b, "pages:"+token+":1")
	if r.Type != discordgo.InteractionResponseUpdateMessage || r.Data.Embeds[0].Footer.Text != pages[1].Footer.Text {
		t.Fatalf("unexpected page turn: %+v", r.Data)
	}
}

func TestLiveMessageCarriesOverDays(t *testing.T) {
	b, f := setup(t, oneChannel, 1)
	for day := range 4 {
		b.market.Now = func() time.Time { return noon.AddDate(0, 0, day) }
		if err := b.CheckAlerts(); err != nil {
			t.Fatal(err)
		}
	}
	if f.count("c1") != 1 || f.edits != 3 {
		t.Fatalf("messages=%d edits=%d, want 1 and 3", f.count("c1"), f.edits)
	}
	// FX stays visible before the new day's first snapshot.
	e := f.channels["c1"][0].Embeds[0]
	if !strings.Contains(e["description"].(string), "Mar 07") || !strings.Contains(e["fields"].([]any)[0].(map[string]any)["name"].(string), "HKD/CAD") {
		t.Fatalf("got %v", e)
	}
}

func TestExistingMessagesAreAdopted(t *testing.T) {
	b, f := setup(t, oneChannel, 1)
	for i, title := range []string{"📊 Market close — Tue", "📊 Live Market Snapshot"} {
		f.channels["c1"] = append(f.channels["c1"], &fakeMessage{ID: string(rune('a' + i)), Author: map[string]any{"id": "bot"},
			Embeds: []map[string]any{{"title": title}}})
	}
	if err := b.CheckAlerts(); err != nil {
		t.Fatal(err)
	}
	if _, err := b.PostDigest(); err != nil {
		t.Fatal(err)
	}
	if f.count("c1") != 2 || f.edits != 2 {
		t.Fatalf("messages=%d edits=%d, want 2 and 2", f.count("c1"), f.edits)
	}
}

func TestHourlyNeedsOptIn(t *testing.T) {
	// DISCORD_CHANNEL_ID used to switch hourly posts on with no way off.
	b, f := setup(t, oneChannel, 30)
	if n, err := b.PostHourly(); len(n) != 0 || err != nil {
		t.Fatalf("posted %d (%v) without opt-in", len(n), err)
	}
	command(b, "digest", subcommand("hourly", "state", "on"))
	b.PostHourly()
	b.market.Now = func() time.Time { return noon.Add(time.Hour) }
	b.PostHourly()
	if n := f.count("c1"); n != 1 || f.edits != 1 {
		t.Fatalf("messages=%d edits=%d, want 1 and 1", n, f.edits)
	}
	command(b, "digest", subcommand("hourly", "state", "off"))
	b.market.Now = func() time.Time { return noon.Add(2 * time.Hour) }
	b.PostHourly()
	if f.edits != 1 {
		t.Fatalf("updated after opting out")
	}
}

func TestClickOnOldCopyPointsToLiveMessage(t *testing.T) {
	b, f := setup(t, oneChannel, 1)
	b.CheckAlerts()
	id := f.channels["c1"][0].ID
	for _, action := range []string{"alerts_refresh:2026-03-03", "alerts_page:2026-03-03:1", "alerts_filter:2026-03-03"} {
		r := pressOn(b, "old", action)
		if r.Type != discordgo.InteractionResponseChannelMessageWithSource || r.Data.Flags != discordgo.MessageFlagsEphemeral || !strings.Contains(r.Data.Content, id) {
			t.Errorf("%s: got %+v", action, r)
		}
	}
	if f.count("c1") != 1 || f.edits != 0 || len(f.webhook) != 0 {
		t.Fatal("an old message changed something")
	}
}

func TestRefreshButton(t *testing.T) {
	b, f := setup(t, oneChannel, 1)
	b.CheckAlerts()
	if r := pressOn(b, f.channels["c1"][0].ID, "alerts_refresh"); r.Type != discordgo.InteractionResponseDeferredMessageUpdate {
		t.Fatalf("got %+v", r)
	}
	if f.count("c1") != 1 || len(f.webhook) != 1 || len(f.webhook[0]["embeds"].([]any)) != 1 {
		t.Fatalf("messages=%d followups=%v", f.count("c1"), f.webhook)
	}
}

func TestAlertsClearRestoresDefault(t *testing.T) {
	b, _ := setup(t, Config{}, 0)
	command(b, "alerts", subcommand("set", "channel", "custom"))
	if ch, _ := b.alertChannels(); len(ch) != 1 || ch[0] != "custom" {
		t.Fatalf("override: %v", ch)
	}
	b.store.SetSetting(defaultChannelsKey, `{"g1":"custom"}`) // left behind by the Python version
	command(b, "alerts", subcommand("clear"))
	if ch, _ := b.alertChannels(); len(ch) != 1 || ch[0] != "sys-g1" {
		t.Fatalf("after clear: %v", ch)
	}
}

func TestManageCommands(t *testing.T) {
	b, _ := setup(t, oneChannel, 1)
	r := command(b, "holding", subcommand("set", "instrument", "stooq:s00.us", "shares", 2.0, "cost", 50.0))
	if !strings.Contains(r.Data.Content, "✅") {
		t.Fatal(r.Data.Content)
	}
	if r = command(b, "holding", subcommand("list")); !strings.Contains(r.Data.Content, "stooq:s00.us") {
		t.Fatal(r.Data.Content)
	}
	if r = command(b, "instrument", subcommand("remove", "id", "nope")); !strings.Contains(r.Data.Content, "unknown instrument") {
		t.Fatal(r.Data.Content)
	}
}

func TestCommandDefinitionsFitDiscordLimits(t *testing.T) {
	var check func([]*option)
	check = func(opts []*option) {
		for _, o := range opts {
			if n := len([]rune(o.Description)); n == 0 || n > 100 {
				t.Errorf("%s: description is %d characters", o.Name, n)
			}
			check(o.Options)
		}
	}
	for _, c := range commands {
		if n := len([]rune(c.Description)); n == 0 || n > 100 {
			t.Errorf("%s: description is %d characters", c.Name, n)
		}
		check(c.Options)
	}
	if n := len([]rune(helpText)); n > 2000 {
		t.Errorf("help is %d characters", n)
	}
}

func TestHistoryIsPrivate(t *testing.T) {
	b, f := setup(t, oneChannel, 30)
	b.CheckAlerts()
	b.market.Now = func() time.Time { return noon.AddDate(0, 0, 1) }
	b.CheckAlerts()
	edits := f.edits

	r := press(b, "history")
	if r.Type != discordgo.InteractionResponseChannelMessageWithSource || r.Data.Flags != discordgo.MessageFlagsEphemeral {
		t.Fatalf("not private: %+v", r)
	}
	has := func(r *discordgo.InteractionResponse, date, value string) {
		t.Helper()
		e := r.Data.Embeds[0]
		if !strings.Contains(e.Description, date) || !strings.Contains(e.Fields[0].Value, value) {
			t.Fatalf("want %s with %s, got %s %s", date, value, e.Description, e.Fields[0].Value)
		}
		// Discord rejects repeated ids and more than five rows.
		seen := map[string]bool{}
		for _, row := range r.Data.Components {
			for _, c := range row.(discordgo.ActionsRow).Components {
				if btn, ok := c.(discordgo.Button); ok {
					if seen[btn.CustomID] {
						t.Errorf("repeated id %s", btn.CustomID)
					}
					seen[btn.CustomID] = true
				}
			}
		}
	}
	has(r, "Mar 04", "0.17500")
	r = press(b, "history_older:2026-03-03:0")
	if r.Type != discordgo.InteractionResponseUpdateMessage {
		t.Fatalf("got %+v", r)
	}
	has(r, "Mar 03", "0.17000")
	if r = press(b, "history_page:2026-03-04:1"); !strings.Contains(r.Data.Embeds[0].Footer.Text, "Page 2") {
		t.Fatalf("got %s", r.Data.Embeds[0].Footer.Text)
	}
	if f.count("c1") != 1 || f.edits != edits {
		t.Fatal("history touched the channel")
	}
}
