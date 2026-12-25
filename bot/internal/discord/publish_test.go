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

func TestDigestIsOneMessagePerDay(t *testing.T) {
	b, f := setup(t, oneChannel, 30)
	pages, err := b.DigestPages()
	if err != nil || len(pages) < 2 {
		t.Fatalf("want a multi-page digest, got %d pages (%v)", len(pages), err)
	}
	for range 3 {
		if _, err := b.PostDigest(true); err != nil {
			t.Fatal(err)
		}
	}
	if n := f.count("c1"); n != 1 {
		t.Fatalf("%d messages, want 1", n)
	}
	if n := len(f.channels["c1"][0].Embeds); n != 1 {
		t.Fatalf("%d embeds, want 1", n)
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

func TestDigestRetriesOnlyWhenDefinitelyRejected(t *testing.T) {
	b, f := setup(t, oneChannel, 1)
	f.failSend = 403
	if _, err := b.PostDigest(true); err == nil {
		t.Fatal("expected an error")
	}
	f.failSend = 0
	f.loseReply = true
	b.PostDigest(true) // created, but the reply never arrives
	f.loseReply = false
	b.PostDigest(true)
	if n := f.count("c1"); n != 1 {
		t.Fatalf("%d messages, want 1", n)
	}
}

func TestHourlyNeedsOptIn(t *testing.T) {
	// DISCORD_CHANNEL_ID used to switch hourly posts on with no way off.
	b, f := setup(t, oneChannel, 30)
	if n, err := b.PostHourly(); n != 0 || err != nil {
		t.Fatalf("posted %d (%v) without opt-in", n, err)
	}
	command(b, "digest", subcommand("hourly", "state", "on"))
	b.PostHourly()
	b.PostHourly()
	if n := f.count("c1"); n != 1 {
		t.Fatalf("%d messages in one hour, want 1", n)
	}
	b.market.Now = func() time.Time { return noon.Add(time.Hour) }
	b.PostHourly()
	if n := f.count("c1"); n != 2 {
		t.Fatalf("%d messages after two hours, want 2", n)
	}
	command(b, "digest", subcommand("hourly", "state", "off"))
	b.market.Now = func() time.Time { return noon.Add(2 * time.Hour) }
	b.PostHourly()
	if n := f.count("c1"); n != 2 {
		t.Fatalf("posted after opting out")
	}
}

func TestClickOnOldMessageLeavesItAlone(t *testing.T) {
	b, f := setup(t, oneChannel, 1)
	b.CheckAlerts()
	id := f.channels["c1"][0].ID
	for _, action := range []string{"alerts_refresh:2026-03-03", "alerts_page:2026-03-03:1", "alerts_filter:2026-03-03"} {
		r := press(b, action)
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
	if r := press(b, "alerts_refresh:2026-03-04"); r.Type != discordgo.InteractionResponseDeferredMessageUpdate {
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
