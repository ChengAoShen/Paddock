package session

import (
	"fmt"
	"reflect"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
)

func contextRow(label, value string, highlight bool) {
	k := nui.Tok()
	color := k.Text2
	if highlight {
		color = k.Accent
	}
	ui.Row().Style(s.Gap(6)).Children(func() {
		ui.Text(label).Style(s.FontSize(nui.FSXs), s.TextColor(color), s.Grow(1), s.Shrink(1))
		ui.Text(value).Style(s.FontSize(nui.FSXs), s.TextColor(color), s.NoShrink(true))
	})
}

func contextPercent(pct float64) string {
	return fmt.Sprintf("%.0f%%", pct)
}

func contextShare(tokens int64, pct float64) string {
	return nui.TokensText(tokens) + " · " + contextPercent(pct)
}

// contextCard is what fills the context and how the cache served it, folded
// to one line.
func (cv *convo) contextCard() {
	k := nui.Tok()
	open := ui.NewSignal(false)
	type facts struct {
		size, used int64
		split      client.TokenSplit
	}
	now := reads(cv, func(d *client.SessionDetail) facts {
		a := d.Agent
		return facts{a.ContextSize, a.ContextUsed, client.SplitTokens(a.TokensIn, a.TokensCached, a.TokensCacheWrite, a.TokensOut)}
	})
	pct := func(f facts) float64 {
		if f.size == 0 {
			return 0
		}
		return float64(f.used) / float64(f.size) * 100
	}
	cache := func(f facts) string {
		if f.split.In == 0 {
			return "—"
		}
		return contextPercent(f.split.Hit)
	}
	title := nui.T("Context & cache")
	ui.Show(func() bool { d := cv.d(); return d.Agent.TokensIn > 0 || len(d.Items) > 0 }, func() {
		nui.Card().Children(func() {
			ui.ButtonBase().Style(s.MinHeight(34), s.Padding(6, 10), s.Gap(6), s.Hover(s.Background(k.Hover))).Expanded(open).Label(title).Tooltip(title).OnClick(func() { open.Set(!open.Peek()) }).Children(func() {
				ui.Text(func() string {
					if open.Get() {
						return title
					}
					f, usage := now.Get(), "—"
					if f.size > 0 {
						usage = contextPercent(pct(f))
					}
					return nui.T("Context {0} · Cache hit {1}", usage, cache(f))
				}).Style(s.FontSize(nui.FSSm), s.FontWeight(600), s.TextColor(k.Text), s.SingleLine(true), s.Grow(1), s.Shrink(1))
				chevron("chevron.right", 12, 90, open.Get)
			})
			ui.Show(open, func() {
				stats := readsList(cv, client.AnalyzeContext)
				ui.Column().Style(s.Padding(0, 10, 10, 10), s.Gap(5)).Children(func() {
					ui.DynamicOn(now.Get, func(f facts) {
						if f.size > 0 {
							contextRow(nui.T("Context window"), nui.TokensText(f.used)+" / "+nui.TokensText(f.size), false)
							nui.LoadBar(func() float64 { return pct(f) })
						}
						// all input = read + written + fresh: the three rows
						// add up to the input the usage line and the routing
						// log count
						sp := f.split
						anew := sp.In > 0 && sp.Write*4 > sp.In
						contextRow(nui.T("Cache hit"), cache(f), false)
						contextRow(nui.T("Input"), nui.TokensText(sp.In), false)
						contextRow(nui.T("Read from cache"), nui.TokensText(sp.Read), false)
						contextRow(nui.T("Written to cache"), nui.TokensText(sp.Write), anew)
						contextRow(nui.T("Fresh input"), nui.TokensText(sp.Fresh), false)
						contextRow(nui.T("Output"), nui.TokensText(sp.Out), false)
						if anew {
							nui.Faint(nui.T("Much of the input was written to the cache anew, which costs more than reading it: the conversation's cache was lost (a new run, another account, a long pause)."))
						}
					})
					ui.DynamicOnFunc(stats.Get, func(st client.ContextBreakdown) {
						if st.TopDriver != "" {
							tools := st.ToolPct > 50
							contextRow(nui.T("Tools"), contextShare(st.ToolTokens, st.ToolPct), tools)
							contextRow(nui.T("Replies"), contextShare(st.AssistantTokens, st.AssistantPct), false)
							contextRow(nui.T("Prompts"), contextShare(st.UserTokens, st.UserPct), false)
							contextRow(nui.T("Thinking"), contextShare(st.ThinkingTokens, st.ThinkingPct), false)
							if tools {
								nui.Faint(nui.T("Tools take most of the context. Compacting can free room."))
							}
						}
						if st.ImageCount+st.FileCount > 0 {
							contextRow(nui.T("Images / files"), fmt.Sprintf("%d / %d", st.ImageCount, st.FileCount), false)
						}
					}, func(a, b client.ContextBreakdown) bool { return reflect.DeepEqual(a, b) })
				})
			})
		})
	})
}
