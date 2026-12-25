package graph

// The side card (the owner's design of 2026-12-10): a click on a card
// shows what the agent is doing now (its latest step, not its prompt),
// its last report, its deliverables, what became of its branch and what
// waits for the person (answered right there, on the cards every page
// has: kit/approvals); at its bottom "Send it a line" sends the agent a
// message without opening the conversation. Double click, Enter or "Open
// conversation" opens it; ⌘-click opens it beside. A draft's card is its
// editor (drafts.go).

import (
	"context"
	"reflect"
	"slices"
	"strings"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
	"paddock/app/nui/kit"
	"paddock/app/nui/kit/approvals"
)

// lastReport is the agent's last words to the agent it works under (or
// to the person): its report's summary.
func (g *gview) lastReport(a *client.Agent) (client.TeamMessage, bool) {
	var best client.TeamMessage
	ok := false
	for _, m := range g.w().Messages {
		if m.From != a.ID || (m.To != a.ParentID && m.To != "you") {
			continue
		}
		if !ok || m.Time.After(best.Time) {
			best, ok = m, true
		}
	}
	return best, ok
}

// deliverablesOf are what an agent presented (present), not the files recorded on their own.
func (g *gview) deliverablesOf(id string) []client.Deliverable {
	var out []client.Deliverable
	for _, d := range g.w().Deliverables {
		if d.SessionID == id && !d.Hidden && d.Presented {
			out = append(out, d)
		}
	}
	return out
}

// reportWords are a report status's words and tone.
func reportWords(st string) (string, nui.Tone) {
	switch st {
	case "done":
		return nui.T("Done"), nui.ToneOK
	case "failed":
		return nui.T("Failed"), nui.ToneError
	case "blocked":
		return nui.T("Blocked"), nui.ToneError
	case "working":
		return nui.T("Working"), nui.ToneAccent
	}
	return "", nui.ToneGray
}

// sideVM is what an agent's side card says.
type sideVM struct {
	pill             pillVM
	bypass           string
	now              string
	conflict         string // its merge's conflict, in a sentence
	branch           string // where its branch went or goes
	merged, clash    bool
	report           string // its report's status
	reportText, when string
	deliverables     int
	goal             string
}

func (g *gview) sideVM(a client.Agent) sideVM {
	v := sideVM{pill: g.statePill(&a), now: g.nowLine(&a), report: a.ReportStatus, deliverables: len(g.deliverablesOf(a.ID)), goal: a.TaskDesc}
	if n := g.f().approvals[a.ID]; n > 0 {
		v.pill = waitingPill(n)
	}
	if a.Mode == "bypass" {
		v.bypass = bypassTip(&a)
	}
	if mg := a.Merge; mg != nil {
		v.merged, v.clash = mg.State == client.MergeMerged, len(mg.Conflicts) > 0
		switch {
		case v.clash:
			v.conflict = nui.T("{0} does not merge into {1}: {2}", mg.Branch, mg.IntoBranch, strings.Join(mg.Conflicts, ", "))
			v.branch = nui.T("Merge conflict")
		case v.merged:
			v.branch = nui.T("Merged into {0}", mg.IntoBranch)
		default:
			v.branch = nui.T("Waiting to merge into {0}", mg.IntoBranch)
		}
	}
	if m, ok := g.lastReport(&a); ok {
		v.reportText, v.when = m.Text, nui.AgoText(m.Time)
	}
	if t := findTask(g.w(), a.TaskID); v.goal == "" && t != nil {
		v.goal = t.Title
	}
	return v
}

// branchLook is the branch mark's color.
func (g *gview) branchLook(v sideVM) style.Color {
	switch {
	case v.clash:
		return g.k.RedFG
	case v.merged:
		return g.k.GreenFG
	}
	return g.k.OrangeFG
}

// section is a titled part of the side card while on holds.
func section(on func() bool, title string, body func()) {
	ui.Show(on, func() {
		ui.Column().Style(style.Gap(4)).Children(func() {
			nui.Faint(title)
			body()
		})
	})
}

func always() bool { return true }

// waits are what waits for the person of an agent: its items that are no
// approval, when there are several, and its approvals, answered here.
func (g *gview) waits(id string) {
	items := ui.NewMemoFunc(func() []client.AttentionItem {
		all := g.f().attn[id]
		if len(all) < 2 {
			return nil
		}
		return slices.DeleteFunc(slices.Clone(all), func(it client.AttentionItem) bool { return it.Kind == client.AttentionApproval })
	}, func(a, b []client.AttentionItem) bool { return reflect.DeepEqual(a, b) })
	ui.For(items, func(it client.AttentionItem) string { return it.ID }, func(it client.AttentionItem) { nui.AttentionRow(g.p, it) })
	aps := ui.NewMemoFunc(func() []client.Approval {
		return slices.DeleteFunc(slices.Clone(g.w().Approvals), func(ap client.Approval) bool { return ap.SessionID != id })
	}, func(a, b []client.Approval) bool { return reflect.DeepEqual(a, b) })
	section(func() bool { return len(aps.Get()) > 0 }, nui.T("Needs you"), func() {
		ui.Column().Style(style.Gap(8)).Children(func() {
			ui.For(aps, func(ap client.Approval) string { return ap.ID }, func(ap client.Approval) { approvals.Item(g.p, ap) })
		})
	})
}

// statePills are the side card's first line: the agent's state, and bypass.
func (g *gview) statePills(id string, v *ui.Memo[sideVM]) {
	ui.Row().Style(style.Gap(6), style.Wrap(true)).Children(func() {
		ui.DynamicOn(func() pillVM { return v.Get().pill }, func(p pillVM) { panelPill(p.text, p.tone) })
		g.bypassMark(id, func() string { return v.Get().bypass }, panelFS, times(panelFS, 1.8))
	})
}

// cardBody is a running agent's side card in the docked panel.
func (g *gview) cardBody(id string, a func() client.Agent) {
	k, p := g.k, g.p
	v := ui.NewMemo(func() sideVM { return g.sideVM(a()) })
	text := style.Of(style.FontSize(nui.FSSm), style.TextColor(k.Text))
	g.statePills(id, v)
	g.waits(id)
	section(func() bool { return v.Get().conflict != "" }, nui.T("Merge conflict"), func() {
		kit.Fill(ui.Column().Style(style.Padding(8, 10)), k.OrangeBG, nui.RTile).Style(style.BorderWidth(1), style.BorderColor(k.Orange.Alpha(.55))).Children(func() {
			ui.Text(func() string { return v.Get().conflict }).Style(text, style.MaxLines(4))
		})
	})
	section(always, nui.T("Now"), func() { ui.Text(func() string { return v.Get().now }).Style(text, style.MaxLines(3)) })
	section(func() bool { return v.Get().report != "" || v.Get().reportText != "" }, nui.T("Last report"), func() {
		ui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
			g.reportPill(v)
			nui.Faint(func() string { return v.Get().when })
		})
		nui.ShownLine(func() string { return v.Get().reportText }, nil, style.FontSize(nui.FSSm), style.TextColor(k.Text2), style.MaxLines(4))
	})
	section(func() bool { return v.Get().deliverables > 0 }, nui.T("Deliverables"), func() {
		first := ui.NewMemoFunc(func() []client.Deliverable { ds := g.deliverablesOf(id); return ds[:min(4, len(ds))] },
			func(a, b []client.Deliverable) bool { return reflect.DeepEqual(a, b) })
		ui.For(first, func(d client.Deliverable) string { return d.ID }, func(d client.Deliverable) {
			lineButton(d.Title, 26, 6, func() {
				nui.Icon("paperclip", 13).Style(style.TextColor(k.Text3))
				ui.Text(d.Title).Style(text, one)
			}).OnClick(func() { p.Go("/deliverables?session=" + id) })
		})
		nui.ShownLine(func() string {
			if n := v.Get().deliverables - 4; n > 0 {
				return nui.T("{0} more", n)
			}
			return ""
		}, nil, style.FontSize(nui.FSXs), style.TextColor(k.Text3))
	})
	section(func() bool { return v.Get().branch != "" && !v.Get().clash }, nui.T("Branch"), func() {
		ui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
			nui.Icon("branch", 14).Style(style.TextColor(func() style.Color { return g.branchLook(v.Get()) }))
			ui.Text(func() string { return v.Get().branch }).Style(text, one)
		})
	})
	ui.Row().Style(style.Gap(8), style.Wrap(true), style.Margin(2, 0, 0, 0)).Children(func() {
		nui.Btn(nui.T("Open conversation"), "", nui.BtnPrimary, nui.BtnSm).Tooltip(nui.T("Double click · Enter")).OnClick(func() { g.act("open", id) })
		nui.MenuButton(nui.Btn(nui.T("More"), "more", nui.BtnDefault, nui.BtnSm), func(m *nui.Menu) { g.menuItems(m, id) })
	})
	section(func() bool { return v.Get().goal != "" }, nui.T("Goal"), func() {
		ui.Text(func() string { return v.Get().goal }).Style(style.FontSize(nui.FSSm), style.TextColor(k.Text2), style.MaxLines(3))
	})
	g.seatAndHistory(id, a)
}

// reportPill is the status of an agent's last report.
func (g *gview) reportPill(v *ui.Memo[sideVM]) {
	ui.DynamicOn(func() string { return v.Get().report }, func(st string) {
		if words, tone := reportWords(st); words != "" {
			panelPill(words, tone).Tooltip(nui.T("Last report"))
		}
	})
}

// lineButton is a quiet button as wide as the side card: a deliverable, an
// earlier session.
func lineButton(label string, high, gap float32, body func()) ui.Element {
	return ui.ButtonBase().Style(style.MinHeight(high), style.Padding(0, 6), style.Gap(gap), style.Radius(nui.RBtn), style.Justify(style.Start),
		style.Hover(style.Background(nui.Tok().Hover))).Label(label).Children(body)
}

// nowLine is what the agent is doing now, in a line.
func (g *gview) nowLine(a *client.Agent) string {
	switch {
	case nui.Sleeping(*a):
		return nui.AsleepText(*a)
	case a.Activity != "":
		return nui.ShortPaths(a.Activity)
	}
	return stateWord(string(a.Status))
}

// compactBody is the floating card's (a narrow area): the state, what
// waits for the person, what it does now, one row of marks (its last
// report, deliverables, branch) and the actions; what waits scrolls when
// long.
func (g *gview) compactBody(id string, a func() client.Agent) {
	k := g.k
	v := ui.NewMemo(func() sideVM { return g.sideVM(a()) })
	g.statePills(id, v)
	ui.Show(func() bool { return len(g.f().attn[id]) > 0 }, func() {
		nui.Scroll().Style(style.MaxHeight(175)).Children(func() {
			ui.Column().Style(style.Gap(8)).Children(func() { g.waits(id) })
		})
	})
	ui.Text(func() string { return v.Get().now }).Style(style.FontSize(nui.FSSm), style.TextColor(k.Text2), style.MaxLines(2))
	ui.Show(func() bool { x := v.Get(); return x.report != "" || x.deliverables > 0 || x.branch != "" }, func() {
		ui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
			g.reportPill(v)
			ui.Show(func() bool { return v.Get().deliverables > 0 }, func() {
				ui.Row().Style(style.Gap(2), style.Align(style.Center)).Tooltip(nui.T("Deliverables")).Children(func() {
					nui.Icon("paperclip", 13).Style(style.TextColor(k.Text3))
					ui.Text(func() string { return itoa(v.Get().deliverables) }).Style(style.FontSize(nui.FSXs), style.TextColor(k.Text2))
				})
			})
			ui.Show(func() bool { return v.Get().branch != "" }, func() {
				nui.Icon("branch", 13).Style(style.TextColor(func() style.Color { return g.branchLook(v.Get()) })).Tooltip(func() string { return v.Get().branch })
			})
		})
	})
	ui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
		nui.Btn(nui.T("Open conversation"), "", nui.BtnPrimary, nui.BtnSm).OnClick(func() { g.act("open", id) })
		ui.Box().Style(style.Grow(1))
		nui.MenuButton(nui.IconBtn("more", nui.T("More"), 14), func(m *nui.Menu) { g.menuItems(m, id) })
	})
}

// lineBox is "Send it a line" at the side card's bottom: Enter sends the
// agent the line (a sleeping agent wakes for it).
func (g *gview) lineBox(id string, a func() client.Agent) {
	line := g.s.line
	ph := nui.T("Send it a line")
	ui.Show(func() bool {
		a := a()
		return g.full() && !a.Draft && !a.Planned && a.BgTask == "" && a.Role != client.RoleSubagent && a.HandedTo == ""
	}, func() {
		send := func() {
			if text := strings.TrimSpace(line.Peek()); text != "" {
				g.sendLine(id, text)
			}
		}
		kit.Field(ui.Row().Style(style.Height(34), style.Padding(0, 4, 0, 10), style.Gap(6)), nui.RBtn).
			Style(style.Align(style.Center), style.NoShrink(true)).Children(func() {
			nui.PlainInput(line, ph).OnSubmit(send).Style(style.Grow(1), style.MinWidth(0), style.FontSize(nui.FSSm)).Label(ph)
			nui.IconBtn("arrow.up", nui.T("Send"), 12).Disabled(func() bool { return strings.TrimSpace(line.Get()) == "" }).OnClick(send)
		})
	})
}

// sendLine sends an agent a message from the side card.
func (g *gview) sendLine(id, text string) {
	g.s.line.Set("")
	g.p.App.Do(func(ctx context.Context, src client.Source) error {
		return src.Prompt(ctx, id, client.PromptInput{Text: text})
	}, func() { g.p.App.Toast(nui.T("Sent")) })
}
