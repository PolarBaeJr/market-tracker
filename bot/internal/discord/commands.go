package discord

import "github.com/bwmarrin/discordgo"

type option = discordgo.ApplicationCommandOption

func opt(kind discordgo.ApplicationCommandOptionType, name, desc string, required bool, choices ...string) *option {
	o := &option{Type: kind, Name: name, Description: desc, Required: required}
	for _, c := range choices {
		o.Choices = append(o.Choices, &discordgo.ApplicationCommandOptionChoice{Name: c, Value: c})
	}
	if kind == discordgo.ApplicationCommandOptionChannel {
		o.ChannelTypes = []discordgo.ChannelType{discordgo.ChannelTypeGuildText, discordgo.ChannelTypeGuildNews}
	}
	return o
}

func sub(name, desc string, options ...*option) *option {
	return &option{Type: discordgo.ApplicationCommandOptionSubCommand, Name: name, Description: desc, Options: options}
}

const (
	str     = discordgo.ApplicationCommandOptionString
	num     = discordgo.ApplicationCommandOptionNumber
	boolean = discordgo.ApplicationCommandOptionBoolean
	channel = discordgo.ApplicationCommandOptionChannel
)

var commands = []*discordgo.ApplicationCommand{
	{Name: "ping", Description: "Health check."},
	{Name: "help", Description: "Show available commands."},
	{Name: "alerts", Description: "Where the live alerts message gets posted in this server.", Options: []*option{
		sub("set", "Pick the channel for live alerts.", opt(channel, "channel", "Channel that receives the live alerts message.", true)),
		sub("clear", "Revert to the default (system) channel."),
		sub("show", "Show which channel is currently selected."),
	}},
	{Name: "digest", Description: "Market-close digest: post now, pick its channel, or toggle hourly snapshot.", Options: []*option{
		sub("now", "Post the digest right now.", opt(boolean, "preview", "Show only to you (don't post publicly)", false)),
		sub("channel", "Pick which channel the digest posts to.", opt(channel, "channel", "Channel the digest posts to.", true)),
		sub("channel_clear", "Revert digest channel to the same one used by alerts."),
		sub("channel_show", "Show which channel the digest posts to."),
		sub("hourly", "Turn the lightweight hourly snapshot on/off for this server.",
			opt(str, "state", "on or off", true, "on", "off", "show"),
			opt(channel, "channel", "Optional: use this channel instead of the alerts one.", false)),
	}},
	{Name: "track", Description: "Add an instrument by symbol, the bot picks the source.", Options: []*option{
		opt(str, "symbol", "AAPL, bitcoin, 5.HK, ^SPX, etc.", true),
		opt(str, "name", "Display name (defaults to symbol)", false),
		opt(num, "shares", "If you own some, the count", false),
		opt(num, "cost", "Avg cost per share if shares is set", false),
	}},
	{Name: "holding", Description: "Manage portfolio holdings.", Options: []*option{
		sub("set", "Add or update a holding.",
			opt(str, "instrument", "Instrument id (e.g. stooq:aapl.us)", true),
			opt(num, "shares", "Number of shares/units", true),
			opt(num, "cost", "Average cost per share/unit", true),
			opt(str, "notes", "Optional note", false)),
		sub("remove", "Remove a holding.", opt(str, "instrument", "Instrument id", true)),
		sub("list", "Show every holding."),
	}},
	{Name: "instrument", Description: "Manage tracked instruments.", Options: []*option{
		sub("add", "Add or update an instrument.",
			opt(str, "id", "Globally unique id (e.g. stooq:nvda.us)", true),
			opt(str, "kind", "What it is", true, "stock", "etf", "bond", "crypto", "index", "fx_pair", "commodity"),
			opt(str, "source", "Quote source", true, "yfinance", "stooq", "coingecko", "twelvedata"),
			opt(str, "symbol", "Source-specific symbol (e.g. nvda.us, bitcoin)", true),
			opt(str, "name", "Display name", true),
			opt(str, "currency", "Native currency (USD, CAD, HKD, …)", false),
			opt(boolean, "digest", "Include in daily digest (default true)", false)),
		sub("remove", "Remove an instrument and its price history.", opt(str, "id", "Instrument id", true)),
		sub("disable", "Pause an instrument.", opt(str, "id", "Instrument id", true)),
		sub("enable", "Resume a paused instrument.", opt(str, "id", "Instrument id", true)),
		sub("list", "Show every instrument."),
	}},
}

const helpText = "**Slash commands**\n" +
	"`/digest now [preview:]`: run the market-close digest now\n" +
	"`/digest channel channel:<#…>`: pick where the digest posts\n" +
	"`/digest channel_clear` · `/digest channel_show`\n" +
	"`/digest hourly state:on|off|show [channel:<#…>]`: toggle the hourly snapshot\n" +
	"`/alerts set channel:<#…>` · `/alerts clear` · `/alerts show`: where live alerts go\n" +
	"`/track symbol:<AAPL|bitcoin|5.HK|…> [name:] [shares:] [cost:]`: easiest way to add something\n" +
	"`/holding set instrument:<id> shares:<n> cost:<n>`: add or update a position\n" +
	"`/holding remove instrument:<id>` · `/holding list`\n" +
	"`/instrument add id:<id> kind:<…> source:<…> symbol:<…> name:<…> [currency:<…>]`\n" +
	"`/instrument remove id:<id>`: remove and wipe history\n" +
	"`/instrument disable id:<id>` · `/instrument enable id:<id>` · `/instrument list`\n" +
	"`/ping` · `/help`\n" +
	"Previous days: press **History** on the live message (only you see it)."
