package session

import (
	"fmt"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
)

func contextCard(c *ui.Context, d *client.SessionDetail) {
	if d.Agent.TokensIn == 0 && len(d.Items) == 0 {
		return
	}
	k := nui.Tok(c)
	card := nui.Card(c)
	open := ui.Local(card, "expanded", func() bool { return false })
	usage, cache := "—", "—"
	var usedPct float64
	if d.Agent.ContextSize > 0 {
		usedPct = float64(d.Agent.ContextUsed) / float64(d.Agent.ContextSize) * 100
		usage = contextPercent(usedPct)
	}
	split := client.SplitTokens(d.Agent.TokensIn, d.Agent.TokensCached, d.Agent.TokensCacheWrite, d.Agent.TokensOut)
	if split.In > 0 {
		cache = contextPercent(split.Hit)
	}
	title := nui.T("Context & cache")
	summary := nui.T("Context {0} · Cache hit {1}", usage, cache)
	card.Children(func() {
		toggle := ui.ButtonBase(c).MinHeight(34).Padding(6, 10).Gap(6).Expanded(*open).Label(title).Tooltip(title)
		if toggle.Hovered() {
			toggle.Background(k.Hover)
		}
		if toggle.Clicked() {
			*open = !*open
		}
		toggle.Children(func() {
			label, icon := summary, "chevron.right"
			if *open {
				label, icon = title, "chevron.down"
			}
			ui.Text(c, label).FontSize(nui.FSSm).FontWeight(600).TextColor(k.Text).SingleLine().Grow(1).Shrink(1)
			nui.Icon(c, icon, 12).TextColor(k.Text3).Shrink(0)
		})
		if !*open {
			return
		}
		stats := client.AnalyzeContext(d)
		ui.Column(c).Padding(0, 10, 10, 10).Gap(5).Children(func() {
			if stats.ContextSize > 0 {
				contextRow(c, nui.T("Context window"), nui.TokensText(stats.ContextUsed)+" / "+nui.TokensText(stats.ContextSize), false)
				nui.LoadBar(c, float32(usedPct))
			}
			// all input = read + written + fresh: the three rows add up to
			// the input the usage line and the routing log count
			contextRow(c, nui.T("Cache hit"), cache, false)
			contextRow(c, nui.T("Input"), nui.TokensText(split.In), false)
			contextRow(c, nui.T("Read from cache"), nui.TokensText(split.Read), false)
			contextRow(c, nui.T("Written to cache"), nui.TokensText(split.Write), split.In > 0 && split.Write*4 > split.In)
			contextRow(c, nui.T("Fresh input"), nui.TokensText(split.Fresh), false)
			contextRow(c, nui.T("Output"), nui.TokensText(split.Out), false)
			if split.In > 0 && split.Write*4 > split.In {
				nui.Faint(c, nui.T("Much of the input was written to the cache anew, which costs more than reading it: the conversation's cache was lost (a new run, another account, a long pause)."))
			}
			if stats.TopDriver != "" {
				toolsDominate := stats.ToolPct > 50
				contextRow(c, nui.T("Tools"), contextShare(stats.ToolTokens, stats.ToolPct), toolsDominate)
				contextRow(c, nui.T("Replies"), contextShare(stats.AssistantTokens, stats.AssistantPct), false)
				contextRow(c, nui.T("Prompts"), contextShare(stats.UserTokens, stats.UserPct), false)
				contextRow(c, nui.T("Thinking"), contextShare(stats.ThinkingTokens, stats.ThinkingPct), false)
				if toolsDominate {
					nui.Faint(c, nui.T("Tools take most of the context. Compacting can free room."))
				}
			}
			if stats.ImageCount+stats.FileCount > 0 {
				contextRow(c, nui.T("Images / files"), fmt.Sprintf("%d / %d", stats.ImageCount, stats.FileCount), false)
			}
		})
	})
}

func contextRow(c *ui.Context, label, value string, highlight bool) {
	k := nui.Tok(c)
	color := k.Text2
	if highlight {
		color = k.Accent
	}
	ui.Row(c).Gap(6).Children(func() {
		ui.Text(c, label).FontSize(nui.FSXs).TextColor(color).Grow(1).Shrink(1)
		ui.Text(c, value).FontSize(nui.FSXs).TextColor(color).Shrink(0)
	})
}

func contextPercent(pct float64) string {
	return fmt.Sprintf("%.0f%%", pct)
}

func contextShare(tokens int64, pct float64) string {
	return nui.TokensText(tokens) + " · " + contextPercent(pct)
}
