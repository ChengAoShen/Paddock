package routing

import (
	"fmt"
	"slices"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
	"paddock/app/nui/kit"
)

// logRows bounds the routing log shown (the gateway keeps its last ones).
const logRows = 200

// logPage is how many rows the desktop log shows, and each 显示更多 adds.
const logPage = 50

// logCols are the log's columns: a fixed width, or a share of the rest.
var logCols = []struct {
	name  string
	w     float32
	grow  float32
	right bool
}{{"Time", 48, 0, false}, {"Asked by", 0, 1, false}, {"Group", 0, 1, false}, {"Model", 0, 1.2, false}, {"Account", 0, 1.4, false}, {"Tokens", 88, 0, true}}

// logCell is a cell of column i.
func logCell(i int) ui.Element {
	col := logCols[i]
	e := ui.Row().Style(s.Gap(5), s.Align(s.Center))
	if col.w > 0 {
		e.Style(s.Width(col.w), s.NoShrink(true))
	} else {
		e.Style(s.Grow(col.grow), s.Basis(0), s.MinWidth(0))
	}
	if col.right {
		e.Style(s.Gap(4), s.Justify(s.End))
	}
	return e
}

// request is a request of the log as its row says it.
type request struct {
	key, time, by, group, model string
	icon, account, mask         string
	failed                      bool
	tokens, hit, tip            string
	missed                      bool // the prompt cache was lost
}

func requestOf(w *client.Workspace, r client.RouteEntry) request {
	out := request{time: nui.Clock(r.Time), by: askedBy(w, r.Session), group: "—", model: servedModel(r), icon: r.Icon, account: accountName(w, r), mask: r.Mask, failed: r.Status >= 300}
	if r.Group != "" {
		out.group = r.Group
	}
	if r.Tokens > 0 {
		out.tokens = nui.TokensText(r.Tokens)
	}
	if x := r.Split; x.In > 0 || x.Out > 0 {
		out.tip = nui.TokensTip(x)
		if x.In > 0 {
			out.hit, out.missed = fmt.Sprintf("%.0f%%", x.Hit), cacheMissed(x)
		}
	}
	return out
}

// accountName is the account r went to, by its own name: its logo says
// whose it is, so the provider's code before it is left out.
func accountName(w *client.Workspace, r client.RouteEntry) string {
	if i := slices.IndexFunc(w.Accounts, func(a client.Account) bool { return a.ID == r.Provider+"/"+r.AccountID }); i >= 0 {
		return w.Accounts[i].Label
	}
	if code, name, ok := strings.Cut(r.Account, " · "); ok && strings.HasPrefix(r.Provider, code) {
		return name
	}
	return r.Account
}

// requests are the log's rows, each with a key it keeps as new ones come.
func requests(w *client.Workspace) []request {
	seen := map[string]int{}
	log := w.RouteLog[:min(len(w.RouteLog), logRows)]
	out := make([]request, 0, len(log))
	for _, r := range log {
		x, key := requestOf(w, r), logKey(r)
		seen[key]++
		x.key = fmt.Sprint(key, "#", seen[key])
		out = append(out, x)
	}
	return out
}

// logKey names a request of the log.
func logKey(r client.RouteEntry) string {
	return fmt.Sprint(r.Time.UnixNano(), "|", r.AccountID, "|", r.Session)
}

// recent is the log (SPEC §7) in its card: time, from, group, model,
// account, tokens. A row's 为什么走这里 floats by it.
func (p *page) recent() {
	k := nui.Tok()
	rows := ui.NewMemoFunc(func() []request {
		if w := p.Workspace(); w != nil {
			return requests(w)
		}
		return nil
	}, slices.Equal)
	any := func() bool { return len(rows.Get()) > 0 }
	card := kit.Card().Style(s.Gap(4))
	if !p.Phone {
		// A bounded card that scrolls inside, so the page is no longer than
		// the flow and the groups with 200 rows under them. Empty, it is
		// as tall as its note.
		win := ui.Current().Size()
		card.Style(s.Dynamic(func() s.Attr {
			if any() {
				return s.Height(min(720, max(420, win.Get().Height*.7)))
			}
			return s.Attr{}
		}))
	}
	card.Children(func() {
		kit.Row().Children(func() {
			ui.Text(nui.T("Recent requests")).Style(s.FontWeight(600), s.TextColor(k.Text))
			ui.Show(any, func() {
				nui.Faint(nui.T("Click a row to see why it went there")).Style(s.SingleLine(true), s.Shrink(1), s.MinWidth(0))
			})
		})
		ui.Show(any, func() {
			if p.Phone {
				// A phone: each request in two lines (who → model; group ·
				// account · tokens) rather than a table scrolled sideways.
				ui.Column().Style(s.MinWidth(0)).Children(func() {
					ui.For(rows, func(r request) string { return r.key }, func(r request) { p.logRow(r, phoneLogRow) })
				})
				return
			}
			most := ui.NewSignal(logPage)
			nui.Scroll().Style(s.Grow(1), s.MinHeight(0)).Children(func() {
				p.table(func() []request { return rows.Get()[:min(most.Get(), len(rows.Get()))] })
				ui.Show(func() bool { return most.Get() < len(rows.Get()) }, func() {
					ui.Row().Style(s.Justify(s.Center), s.Padding(8, 0)).Children(func() {
						nui.Btn(nui.T("Show more"), "", nui.BtnDefault, nui.BtnSm).OnClick(func() { most.Set(most.Peek() + logPage) })
					})
				})
			})
		}, func() { nui.Faint(nui.T("Requests show here as agents work")) })
	})
}

// logRoom is the width the log's card has for its table by the page's:
// beside the groups where both fit (routing.go), else all of it.
func (p *page) logRoom() float32 {
	w := p.Width()
	if free := w - groupsW - logW - 16; free >= 0 {
		w = logW + free*1.4/2.4
	}
	return w - 34
}

// table is the recent requests' table; narrow, it scrolls sideways.
func (p *page) table(rows func() []request) {
	k := nui.Tok()
	box := nui.ScrollX(nil).Style(s.MinWidth(0))
	size := box.Size()
	room := func() float32 {
		if w := size.Get().Width; w > 0 {
			return w
		}
		return p.logRoom() // the first frame
	}
	narrow := func() bool { w := room(); return w > 0 && w < 520 }
	box.Style(s.When(narrow, s.Padding(0, 0, nui.ScrollGutter, 0))).Children(func() {
		ui.Column().Style(s.MinWidth(s.Percent(100)), s.When(narrow, s.Width(520))).Children(func() {
			ui.Row().Style(s.Padding(6, 8), s.Gap(10), s.BorderColor(k.Hairline), s.BorderWidth(0, 0, 1, 0)).Children(func() {
				for i, col := range logCols {
					logCell(i).Children(func() {
						ui.Text(nui.T(col.name)).Style(s.FontSize(nui.FSXs), s.FontWeight(600), s.TextColor(k.Text3), s.SingleLine(true))
					})
				}
			})
			ui.For(rows, func(r request) string { return r.key }, func(r request) { p.logRow(r, tableLogRow) })
		})
	})
}

// logRow is one request; clicked, its 为什么走这里 floats by it.
func (p *page) logRow(r request, draw func(request)) {
	k := nui.Tok()
	open := ui.NewSignal(false)
	row := ui.ButtonBase().Style(s.Padding(6, 8), s.Gap(10), s.Radius(6), s.Justify(s.Start), s.Align(s.Center), s.Hover(s.Background(k.Hover)),
		s.When(open, s.Background(k.AccentSoft), s.Hover(s.Background(k.AccentSoft)))).
		Label(nui.T("Why {0} went to {1}", r.time, r.account)).Children(func() { draw(r) }).OnClick(func() { open.Set(!open.Peek()) })
	if p.Phone {
		row.Style(s.MinHeight(48))
	}
	kit.Popover(row, open, kit.PopoverOpts{Width: 360, Title: nui.T("Why it went here")}, func(done func()) {
		w := p.now()
		if i := slices.IndexFunc(requests(w), func(x request) bool { return x.key == r.key }); i >= 0 {
			p.why(w, w.RouteLog[i], done)
		}
	})
}

// phoneLogRow is a request in a phone's two lines: the time, who asked
// and the model; under them the group, the account and the tokens.
func phoneLogRow(r request) {
	k := nui.Tok()
	small := s.Of(s.SingleLine(true), s.Shrink(1), s.MinWidth(0))
	ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2)).Children(func() {
		ui.Row().Style(s.Gap(8), s.Align(s.Center), s.MinWidth(0)).Children(func() {
			ui.Text(r.time).Style(s.FontSize(nui.FSSm), s.TextColor(k.Text3), s.NoShrink(true))
			ui.Text(r.by).Style(s.FontSize(nui.FSSm), s.FontWeight(550), s.TextColor(k.Text), s.SingleLine(true), s.NoShrink(true), s.MaxWidth(140))
			ui.Text(r.model).Style(s.FontSize(nui.FSSm), s.Font(nui.Mono), s.TextColor(k.Text2), small)
		})
		ui.Row().Style(s.Gap(6), s.Align(s.Center), s.MinWidth(0)).Children(func() {
			ui.Text(r.group).Style(s.FontSize(nui.FSXs), s.Font(nui.Mono), s.TextColor(k.Text3), small)
			nui.Logo(r.icon, r.account, 12)
			col := k.Text2
			if r.failed {
				col = k.RedFG
			}
			ui.Text(r.account).Style(s.FontSize(nui.FSXs), s.TextColor(col), small)
			if r.tokens != "" {
				ui.Spacer()
				r.used(ui.Row().Style(s.Gap(4), s.NoShrink(true)))
			}
		})
	})
}

// tableLogRow is a request as the table's row.
func tableLogRow(r request) {
	k := nui.Tok()
	text := func(i int, words string, look ...s.Attr) {
		logCell(i).Children(func() {
			ui.Text(words).Style(s.FontSize(nui.FSSm), s.TextColor(k.Text), s.SingleLine(true), s.Shrink(1), s.MinWidth(0), s.Of(look...))
		})
	}
	text(0, r.time, s.TextColor(k.Text2))
	text(1, r.by)
	text(2, r.group, s.TextColor(k.Text2), s.Font(nui.Mono))
	text(3, r.model)
	logCell(4).Tooltip(r.mask).Children(func() {
		nui.Logo(r.icon, r.account, 14)
		col := k.Text
		if r.failed {
			col = k.RedFG
		}
		ui.Text(r.account).Style(s.FontSize(nui.FSSm), s.TextColor(col), s.Shrink(1), s.MinWidth(0)) // whole: it wraps
	})
	if r.tokens != "" {
		r.used(logCell(5))
	} else {
		text(5, "—", s.TextColor(k.Text3))
	}
}

// used is a request's tokens and how much of its input the prompt cache
// gave ("1.2M 92%"), the whole split in its tooltip (nui.TokensTip, as the
// session's context card and the account's requests line split it). A
// request whose input was mostly written to the cache anew (its
// conversation's cache lost) has its share in orange.
func (r request) used(e ui.Element) {
	k := nui.Tok()
	if r.tip != "" {
		e.Tooltip(r.tip)
	}
	e.Children(func() {
		ui.Text(r.tokens).Style(s.FontSize(nui.FSXs), s.TextColor(k.Text3), s.SingleLine(true))
		if r.hit != "" {
			col := k.Text3
			if r.missed {
				col = k.OrangeFG
			}
			ui.Text(r.hit).Style(s.FontSize(nui.FSXs), s.TextColor(col), s.SingleLine(true))
		}
	})
}

// cacheMissed: over a quarter of the input was written to the cache anew.
func cacheMissed(x client.TokenSplit) bool { return x.In > 0 && x.Write*4 > x.In }

// servedModel is the model that answered r (the one asked when the
// gateway names no other).
func servedModel(r client.RouteEntry) string {
	if r.Upstream != "" {
		return r.Upstream
	}
	return r.Model
}

// askedBy names who sent a request: the conversation's agent, the
// Secretary, another conversation, or something outside Paddock.
func askedBy(w *client.Workspace, session string) string {
	switch {
	case session == "":
		return nui.T("Outside Paddock")
	case w.Secretary != nil && w.Secretary.Session == session:
		return nui.T("Secretary Bot")
	}
	for _, a := range w.Agents {
		if a.ID == session {
			return a.Name
		}
	}
	return nui.T("Another conversation")
}

// why is 为什么走这里: who asked for what, what was picked, the router's own
// reason as it recorded it, and a way to the group.
func (p *page) why(w *client.Workspace, r client.RouteEntry, done func()) {
	k := nui.Tok()
	small := s.FontSize(nui.FSSm)
	ui.Column().Style(s.Gap(6), s.MinWidth(0), s.LineHeight(1.5)).Children(func() {
		kit.Row().Children(func() {
			ui.Text(nui.T("Why it went here")).Style(s.FontWeight(600), s.TextColor(k.Text), s.Grow(1), s.MinWidth(0))
			line := nui.Clock(r.Time)
			if r.Tokens > 0 {
				line += " · " + nui.T("{0} tokens", nui.TokensText(r.Tokens))
			}
			nui.Faint(line).Style(s.NoShrink(true))
		})
		if r.Split.In > 0 {
			nui.Faint(nui.TokensTip(r.Split))
		}
		asked := r.Model
		if r.Group != "" {
			asked = r.Group
		}
		ui.Text(nui.T("{0} asked for {1}", askedBy(w, r.Session), asked)).Style(small, s.TextColor(k.Text2))
		ui.Text(nui.T("Picked {0} · {1}", servedModel(r), accountName(w, r))).Style(small, s.FontWeight(600), s.TextColor(k.Text))
		if why := whyOf(r); why != "" {
			ui.Text(why).Style(small, s.TextColor(k.Text2))
		}
		if r.Status >= 300 {
			ui.Text(nui.T("It failed: status {0}", r.Status)).Style(small, s.TextColor(k.RedFG))
		}
		i := slices.IndexFunc(w.Groups, func(g client.Group) bool { return g.ID == r.Group })
		if i < 0 || r.Group == "" || !canEdit(w) {
			return
		}
		nui.Btn(nui.T("Open group {0}", r.Group), "", nui.BtnDefault, nui.BtnSm).Style(s.AlignSelf(s.Start)).OnClick(func() {
			done()
			p.openGroup(editorFor(w.Groups[i], groupMode(w.Groups[i])))
		})
	})
}
