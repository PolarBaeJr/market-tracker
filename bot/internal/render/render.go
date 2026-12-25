// Package render turns market state into Discord embeds.
package render

import (
	"fmt"
	"math"
	"slices"
	"strings"
	"time"
	"unicode/utf16"

	"github.com/bwmarrin/discordgo"

	"github.com/PolarBaeJr/market-tracker/bot/internal/market"
)

const (
	red     = 0xED4245
	yellow  = 0xFEE75C
	green   = 0x57F287
	blurple = 0x5865F2

	// Discord allows 1024 characters per field and 6000 per message.
	maxField = 1024
	maxPage  = 5500

	ansiReset  = "\x1b[0m"
	ansiGreen  = "\x1b[1;32m"
	ansiRed    = "\x1b[1;31m"
	ansiYellow = "\x1b[1;33m"
	ansiCyan   = "\x1b[1;36m"
	ansiWhite  = "\x1b[1;37m"
)

var emoji = map[string]string{
	"HKD/CAD": "💱", "Wise": "💎", "Stocks": "📊", "Bonds": "🏦", "ETF": "📈",
	"Crypto": "🪙", "Indices": "📊", "Commodities": "🛢️", "FX": "💱", "Other": "📌",
}

// size counts UTF-16 units, the strictest way Discord might measure text.
func size(s string) int { return len(utf16.Encode([]rune(s))) }

// Truncate shortens s to at most n runes.
func Truncate(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n-1]) + "…"
}

// commas formats v with thousands separators.
func commas(v float64, places int) string {
	s := fmt.Sprintf("%.*f", places, math.Abs(v))
	whole, frac, _ := strings.Cut(s, ".")
	for i := len(whole) - 3; i > 0; i -= 3 {
		whole = whole[:i] + "," + whole[i:]
	}
	if frac != "" {
		whole += "." + frac
	}
	if v < 0 {
		return "-" + whole
	}
	return whole
}

func price(v float64) string {
	if math.Abs(v) < 1 {
		return fmt.Sprintf("%.5f", v)
	}
	return commas(v, 2)
}

// ago words an age for people.
func ago(d time.Duration) string {
	switch {
	case d < time.Hour:
		return fmt.Sprintf("%dm ago", int(d.Minutes()))
	case d < 48*time.Hour:
		return fmt.Sprintf("%dh ago", int(d.Hours()))
	}
	return fmt.Sprintf("%dd ago", int(d.Hours()/24))
}

type field struct {
	category string
	split    bool
	*discordgo.MessageEmbedField
}

// chunk joins blocks into code-fenced field values that respect maxField.
func chunk(blocks []string, fence, sep string) []string {
	open, end := "```"+fence+"\n", "\n```"
	budget := maxField - len(open) - len(end)
	var out []string
	cur := ""
	for _, b := range blocks {
		if cur != "" && size(cur)+len(sep)+size(b) > budget {
			out = append(out, open+cur+end)
			cur = ""
		}
		if cur != "" {
			cur += sep
		}
		cur += Truncate(b, budget)
	}
	if cur != "" {
		out = append(out, open+cur+end)
	}
	return out
}

// paginate packs fields into pages. Chunks of one split category never share
// a page, so nobody sees two near-identical blocks at once.
func paginate(fields []field, perPage int) [][]*discordgo.MessageEmbedField {
	pages := [][]*discordgo.MessageEmbedField{nil}
	used, cats := 0, map[string]bool{}
	for _, f := range fields {
		n := size(f.Name) + size(f.Value)
		last := len(pages) - 1
		if len(pages[last]) > 0 && (len(pages[last]) >= perPage || used+n > maxPage || (f.split && cats[f.category])) {
			pages = append(pages, nil)
			last++
			used, cats = 0, map[string]bool{}
		}
		pages[last] = append(pages[last], f.MessageEmbedField)
		used += n
		cats[f.category] = true
	}
	return pages
}

// ----- live snapshot -----

func entityBlock(e market.Entity, past bool) string {
	current, peak, versus := "Current", "Today's peak", "vs Yesterday"
	if past {
		current, peak, versus = "Close", "Day's peak", "vs Prior day"
	}
	peakPct := market.Pct(e.Current, &e.Peak)
	status := "🟡"
	switch {
	case e.Age > 0:
		status = "⚪"
	case peakPct == nil || math.Abs(*peakPct) < 0.005:
		status = "🟢"
	case *peakPct < -0.5:
		status = "🔴"
	}
	lines := []string{fmt.Sprintf("%s  %s%s%s", status, ansiWhite, Truncate(e.Name, 30), ansiReset)}
	row := func(label, value string, pct *float64) {
		line := fmt.Sprintf("    %-14s%12s", label, value)
		if pct != nil {
			color := ansiYellow
			if *pct > 0.005 {
				color = ansiGreen
			} else if *pct < -0.005 {
				color = ansiRed
			}
			line += fmt.Sprintf("   %s%+.2f%%%s", color, *pct, ansiReset)
		}
		lines = append(lines, line)
	}
	row(current, strings.TrimSpace(price(e.Current)+" "+e.Currency), nil)
	if e.Age > 0 {
		lines = append(lines, fmt.Sprintf("    %-14s%s%12s%s", "Last updated", ansiYellow, ago(e.Age), ansiReset))
	}
	if peakPct != nil && math.Abs(*peakPct) > 1e-6 {
		row(peak, price(e.Peak), peakPct)
	}
	if pct := market.Pct(e.Current, e.PrevClose); pct != nil {
		row(versus, price(*e.PrevClose), pct)
	}
	for i, m := range e.Markers {
		label := ""
		if i == 0 {
			label = "Triggered"
		}
		lines = append(lines, fmt.Sprintf("    %-14s%s%s%s", label, ansiCyan, m, ansiReset))
	}
	return strings.Join(lines, "\n")
}

// Live renders the market snapshot, one embed per page. There is always at
// least one page.
func Live(title string, entities []market.Entity, filter string, now time.Time) []*discordgo.MessageEmbed {
	return snapshot(title, entities, filter, now, false)
}

// History renders a past day in the same layout.
func History(entities []market.Entity, day time.Time) []*discordgo.MessageEmbed {
	return snapshot("🗓️ Market History", entities, "", day, true)
}

func snapshot(title string, entities []market.Entity, filter string, now time.Time, past bool) []*discordgo.MessageEmbed {
	if needle := strings.ToLower(filter); needle != "" {
		var kept []market.Entity
		for _, e := range entities {
			if strings.Contains(strings.ToLower(e.Name), needle) || strings.Contains(strings.ToLower(e.Category), needle) {
				kept = append(kept, e)
			}
		}
		entities = kept
	}
	var fields []field
	color := green
	for _, e := range entities {
		if e.PrevClose != nil && e.Current < *e.PrevClose {
			color = red
			break
		}
		if e.Current < e.Peak-1e-9 {
			color = yellow
		}
	}
	for _, cat := range market.Categories {
		var items []market.Entity
		for _, e := range entities {
			if e.Category == cat {
				items = append(items, e)
			}
		}
		slices.SortStableFunc(items, func(a, b market.Entity) int { return strings.Compare(a.Name, b.Name) })
		var blocks []string
		for _, e := range items {
			blocks = append(blocks, entityBlock(e, past))
		}
		chunks := chunk(blocks, "ansi", "\n\n")
		for i, value := range chunks {
			name := emoji[cat] + " " + cat
			if len(chunks) > 1 {
				name += fmt.Sprintf(" · Page %d/%d", i+1, len(chunks))
			}
			fields = append(fields, field{cat, len(chunks) > 1, &discordgo.MessageEmbedField{Name: name, Value: value}})
		}
	}
	pages := paginate(fields, 6)
	var out []*discordgo.MessageEmbed
	for i, p := range pages {
		footer, stamp := "Live state", now.UTC().Format(time.RFC3339)
		if past {
			footer, stamp = "End of day", ""
		}
		if len(pages) > 1 {
			footer += fmt.Sprintf(" · Page %d of %d", i+1, len(pages))
		}
		if filter != "" {
			footer += fmt.Sprintf(" · filter “%s”", filter)
		}
		desc := now.Format("Monday · Jan 02, 2006")
		if len(p) == 0 {
			desc += "\n\nNothing matches this filter."
			if filter == "" {
				desc = now.Format("Monday · Jan 02, 2006") + "\n\nNo prices yet."
			}
		}
		out = append(out, &discordgo.MessageEmbed{
			Title: title, Description: desc, Color: color, Fields: p,
			Footer:    &discordgo.MessageEmbedFooter{Text: footer},
			Timestamp: stamp,
		})
	}
	return out
}

// ----- market-close digest -----

// DigestTitle starts every digest title.
const DigestTitle = "📊 Market close"

func rate(v *float64, places int) string {
	if v == nil {
		return "—"
	}
	return fmt.Sprintf("%.*f", places, *v)
}

func money(v *float64) string {
	if v == nil {
		return "—"
	}
	return commas(*v, 2)
}

func signed(v *float64) string {
	if v == nil {
		return "—"
	}
	if *v < 0 {
		return fmt.Sprintf("−%.2f%%", -*v)
	}
	return fmt.Sprintf("+%.2f%%", *v)
}

// rangeLines are the rows shared by the Wise and instrument sections.
func rangeLines(e market.Entity, places int, versus string) []string {
	net := e.Peak - e.Trough
	var out []string
	if e.Age > 0 {
		out = append(out, "Last updated      "+ago(e.Age))
	}
	return append(out,
		fmt.Sprintf("Today's peak      %s", rate(&e.Peak, places)),
		fmt.Sprintf("Today's minimum   %s", rate(&e.Trough, places)),
		fmt.Sprintf("Net diff (range)  %s  (%s)", rate(&net, places), signed(market.Pct(e.Peak, &e.Trough))),
		fmt.Sprintf("%-18s%s", versus, signed(market.Pct(e.Current, e.PrevClose))),
	)
}

func portfolioLines(p market.Portfolio) []string {
	if len(p.Positions) == 0 {
		return nil
	}
	var out []string
	if t := p.Totals; t.MarketValueCAD != nil {
		out = append(out, fmt.Sprintf("Total CAD value   %s  P/L %s  (%s)\n", money(t.MarketValueCAD), money(t.PLCAD), signed(t.PLPct)))
	}
	for _, pos := range p.Positions {
		cur := ""
		if pos.Currency != nil {
			cur = *pos.Currency
		}
		out = append(out, fmt.Sprintf("%-20s %10.4f @ %10s %-3s %8s  P/L %s (%s)", Truncate(pos.Name, 20), pos.Shares,
			money(pos.LastPrice), cur, signed(pos.DayChangePct), money(pos.PLNative), signed(pos.PLPct)))
	}
	return out
}

// Digest renders the market-close summary, one embed per page.
func Digest(entities []market.Entity, p market.Portfolio, now time.Time) []*discordgo.MessageEmbed {
	var fields []field
	add := func(name string, lines []string) {
		chunks := chunk(lines, "", "\n")
		for i, c := range chunks {
			title := Truncate(name, 200)
			if i > 0 {
				title += " (continued)"
			}
			fields = append(fields, field{MessageEmbedField: &discordgo.MessageEmbedField{Name: title, Value: c}})
		}
	}
	boc, wise := (*market.Entity)(nil), (*market.Entity)(nil)
	for i, e := range entities {
		switch {
		case e.ID != "":
		case e.Category == "HKD/CAD":
			boc = &entities[i]
		case e.Category == "Wise":
			wise = &entities[i]
		}
	}
	var fx []string
	if boc != nil {
		fx = append(fx, fmt.Sprintf("BoC daily         %.5f", boc.Current))
	}
	if wise != nil {
		fx = append(fx, fmt.Sprintf("Wise effective    %.5f  (current)", wise.Current))
		fx = append(fx, rangeLines(*wise, 5, "vs yesterday")...)
		fx = append(fx, fmt.Sprintf("1,000 HKD →       %s CAD", commas(1000*wise.Current, 2)))
	}
	if len(fx) == 0 {
		fx = []string{"No snapshot recorded today."}
	}
	add("HKD → CAD", fx)
	for _, e := range entities {
		if e.InDigest {
			current := strings.TrimSpace(fmt.Sprintf("Current           %.4f %s", e.Current, e.Currency))
			add(fmt.Sprintf("%s (%s)", e.Name, e.Kind), append([]string{current}, rangeLines(e, 4, "vs prev close")...))
		}
	}
	add("Portfolio", portfolioLines(p))

	pages := paginate(fields, 8)
	var out []*discordgo.MessageEmbed
	for i, pg := range pages {
		footer := "Market Tracker"
		if len(pages) > 1 {
			footer = fmt.Sprintf("Page %d of %d", i+1, len(pages))
		}
		out = append(out, &discordgo.MessageEmbed{
			Title: DigestTitle + " — " + now.Format("Mon Jan 02, 2006"), Color: blurple, Fields: pg,
			Footer:    &discordgo.MessageEmbedFooter{Text: footer},
			Timestamp: now.UTC().Format(time.RFC3339),
		})
	}
	return out
}

// PlainText flattens embeds for --dry-run output.
func PlainText(embeds []*discordgo.MessageEmbed) string {
	var b strings.Builder
	for _, e := range embeds {
		fmt.Fprintf(&b, "%s\n", e.Title)
		for _, f := range e.Fields {
			fmt.Fprintf(&b, "\n%s\n%s\n", f.Name, f.Value)
		}
	}
	return b.String()
}
