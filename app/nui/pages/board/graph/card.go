package graph

// The side card (the owner's design of 2026-12-10): a click on a card
// shows what the agent is doing now (its latest step, not its prompt),
// its last report, its deliverables, what became of its branch and what
// waits for the person (approved or rejected right there); at its bottom
// "Send it a line" sends the agent a message without opening the
// conversation. Double click, Enter or "Open conversation" opens it;
// ⌘-click opens it beside. A draft's card is its editor (drafts.go).
//
// What needs the person shows on the card itself too: an orange bubble
// ("Approve?", "Blocked", "Conflict") that opens the side card at it.
//
// Keys while the Graph has the keyboard (no field takes text): N the
// "＋ New" menu, Enter the conversation, Space the side card, Delete a
// draft (or puts an agent to sleep, asked first), Esc closes, ⌘Z undoes
// the last change of the structure (undo.go).

import (
	"context"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
)

// bubble opens a triage item or the side card when several items wait.
func (g *gview) bubble(a *client.Agent) {
	c, k, s := g.c, g.k, g.s
	items := client.AttentionForSession(g.w, a.ID)
	if len(items) == 0 || g.lod == LodFar {
		return
	}
	label := nui.AttentionLabel(items[0])
	if len(items) > 1 {
		label = nui.T("Needs your attention · {0}", len(items))
	}
	fs := g.fz(11, 12, 14)
	b := ui.ButtonBase(c.Key("need:"+a.ID)).Absolute().Left(12).Top(-fs*.9).Height(fs*1.8).Padding(0, fs*.7).Gap(fs*.3).Radius(999).
		Background(k.Orange).TextColor(ui.RGB(255, 255, 255)).Shadow(0, 2, 8, 0, k.GlassShadow).ZIndex(4).Label(label)
	b.Children(func() {
		ui.Text(c, label).FontSize(fs).FontWeight(700).SingleLine()
	})
	if b.Clicked() {
		if len(items) == 1 {
			if path := nui.AttentionPath(items[0]); path != "" {
				g.p.Go(path)
				return
			}
		}
		s.selected, s.cardAt, s.lastInput = a.ID, "", g.now
		if g.p.Phone {
			s.sheet = a.ID
		}
	}
}

// approvalsOf are the approvals waiting on an agent.
func (g *gview) approvalsOf(id string) []client.Approval {
	var out []client.Approval
	for _, ap := range g.w.Approvals {
		if ap.SessionID == id {
			out = append(out, ap)
		}
	}
	return out
}

// lastReport is the agent's last words to the agent it works under (or
// to the person): its report's summary.
func (g *gview) lastReport(a *client.Agent) (client.TeamMessage, bool) {
	var best client.TeamMessage
	ok := false
	for _, m := range g.w.Messages {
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
	for _, d := range g.w.Deliverables {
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

// cardBody is a running agent's side card (the docked panel, the
// floating card). compact: the floating card's (no seat picker, no
// history).
func (g *gview) cardBody(a *client.Agent, compact bool) {
	if compact {
		g.compactBody(a)
		return
	}
	c, k, s, p := g.c, g.k, g.s, g.p
	section := func(key, title string, hot bool, body func()) {
		col := ui.Column(c.Key("sec:" + key)).Gap(4)
		if hot {
			col.Padding(8, 10).Radius(nui.RTile).Background(k.OrangeBG).Border(1, k.Orange.Alpha(.55))
		}
		col.Children(func() {
			nui.Faint(c, title)
			body()
		})
	}
	// State.
	ui.Row(c).Gap(6).Wrap().Children(func() {
		if n := g.approvals[a.ID]; n > 0 {
			pill(c, nui.T("Awaiting approval · {0}", n), nui.ToneWarn, nui.FSXs)
		} else {
			g.statePill(a, nui.FSXs)
		}
		if a.Mode == "bypass" {
			g.bypass(a, nui.FSXs)
		}
	})
	// What waits for the person, first.
	if items := client.AttentionForSession(g.w, a.ID); len(items) > 1 {
		for _, item := range items {
			if item.Kind != client.AttentionApproval {
				nui.AttentionRow(c, g.p, item)
			}
		}
	}
	if aps := g.approvalsOf(a.ID); len(aps) > 0 {
		section("approve", nui.T("Needs you"), s.cardAt == "approve" || s.cardAt == "", func() {
			for _, ap := range aps {
				g.approvalRow(ap)
			}
		})
	}
	if a.Merge != nil && len(a.Merge.Conflicts) > 0 {
		section("conflict", nui.T("Merge conflict"), true, func() {
			ui.Text(c, nui.T("{0} does not merge into {1}: {2}", a.Merge.Branch, a.Merge.IntoBranch, strings.Join(a.Merge.Conflicts, ", "))).
				FontSize(nui.FSSm).TextColor(k.Text).MaxLines(4)
		})
	}
	// Now.
	now := g.nowLine(a)
	section("now", nui.T("Now"), false, func() {
		ui.Text(c, now).FontSize(nui.FSSm).TextColor(k.Text).MaxLines(3)
	})
	// The last report.
	words, tone := reportWords(a.ReportStatus)
	rep, hasRep := g.lastReport(a)
	if words != "" || hasRep {
		section("report", nui.T("Last report"), s.cardAt == "blocked", func() {
			ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
				if words != "" {
					pill(c, words, tone, nui.FSXs)
				}
				if hasRep {
					nui.Faint(c, nui.AgoText(rep.Time))
				}
			})
			if hasRep {
				ui.Text(c, rep.Text).FontSize(nui.FSSm).TextColor(k.Text2).MaxLines(4)
			}
		})
	}
	// Deliverables.
	if ds := g.deliverablesOf(a.ID); len(ds) > 0 {
		section("dlv", nui.T("Deliverables"), false, func() {
			for i, d := range ds {
				if i >= 4 {
					nui.Faint(c, nui.T("{0} more", len(ds)-4))
					break
				}
				b := ui.ButtonBase(c.Key("dlv:"+d.ID)).MinHeight(26).Padding(0, 6).Gap(6).Radius(nui.RBtn).Justify(ui.Start).Label(d.Title)
				if b.Hovered() {
					b.Background(k.Hover)
				}
				b.Children(func() {
					nui.Icon(c, "paperclip", 13).TextColor(k.Text3)
					ui.Text(c, d.Title).FontSize(nui.FSSm).TextColor(k.Text).SingleLine().MinWidth(0)
				})
				if b.Clicked() {
					p.Go("/deliverables?session=" + a.ID)
				}
			}
		})
	}
	// The branch.
	if mg := a.Merge; mg != nil && len(mg.Conflicts) == 0 {
		section("merge", nui.T("Branch"), false, func() {
			ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
				if mg.State == client.MergeMerged {
					nui.Icon(c, "branch", 14).TextColor(k.GreenFG)
					ui.Text(c, nui.T("Merged into {0}", mg.IntoBranch)).FontSize(nui.FSSm).TextColor(k.Text).SingleLine().MinWidth(0)
				} else {
					nui.Icon(c, "branch", 14).TextColor(k.OrangeFG)
					ui.Text(c, nui.T("Waiting to merge into {0}", mg.IntoBranch)).FontSize(nui.FSSm).TextColor(k.Text).SingleLine().MinWidth(0)
				}
			})
		})
	}
	// Actions.
	ui.Row(c).Gap(8).Wrap().MarginTop(2).Children(func() {
		if nui.Btn(c, nui.T("Open conversation"), "", nui.BtnPrimary, nui.BtnSm).Tooltip(nui.T("Double click · Enter")).Clicked() {
			g.act("open", a.ID)
		}
		if g.canFull && nui.Sleeping(*a) {
			if nui.Btn(c, nui.T("Wake"), "play", nui.BtnDefault, nui.BtnSm).Clicked() {
				g.act("resume", a.ID)
			}
		}
		if n := s.L.ByID[a.ID]; n != nil {
			more := nui.Btn(c, nui.T("More"), "more", nui.BtnDefault, nui.BtnSm)
			more.PopoverMenuButton(func(m *ui.Menu) { g.menuItems(m, n, a) }, nui.MenuLook(c, ui.PopoverMenuButtonOptions{}))
		}
	})
	g.seatAndHistory(a)
}

// nowLine is what the agent is doing now, in a line.
func (g *gview) nowLine(a *client.Agent) string {
	switch {
	case nui.Sleeping(*a):
		return nui.AsleepText(*a)
	case a.Activity != "":
		return ShortPaths(a.Activity)
	}
	return stateWord(string(a.Status))
}

// compactBody is the floating card's (a narrow area): the state, what
// waits for the person, what it does now, one row of marks (its last
// report, deliverables, branch) and the actions; what waits scrolls when
// long.
func (g *gview) compactBody(a *client.Agent) {
	c, k, s := g.c, g.k, g.s
	ui.Row(c).Gap(6).Wrap().Children(func() {
		if n := g.approvals[a.ID]; n > 0 {
			pill(c, nui.T("Awaiting approval · {0}", n), nui.ToneWarn, nui.FSXs)
		} else {
			g.statePill(a, nui.FSXs)
		}
		if a.Mode == "bypass" {
			g.bypass(a, nui.FSXs)
		}
	})
	if items := client.AttentionForSession(g.w, a.ID); len(items) > 1 {
		for _, item := range items {
			if item.Kind != client.AttentionApproval {
				nui.AttentionRow(c, g.p, item)
			}
		}
	}
	if aps := g.approvalsOf(a.ID); len(aps) > 0 {
		nui.Scroll(c.Key("pop-aps")).MaxHeight(120).Children(func() {
			ui.Column(c).Gap(8).Padding(8, 10).Radius(nui.RTile).Background(k.OrangeBG).Children(func() {
				for _, ap := range aps {
					g.approvalRow(ap)
				}
			})
		})
	}
	ui.Text(c, g.nowLine(a)).FontSize(nui.FSSm).TextColor(k.Text2).MaxLines(2)
	words, tone := reportWords(a.ReportStatus)
	dl := len(g.deliverablesOf(a.ID))
	if words != "" || dl > 0 || a.Merge != nil {
		ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
			if words != "" {
				pill(c, words, tone, nui.FSXs).Tooltip(nui.T("Last report"))
			}
			if dl > 0 {
				ui.Row(c).Gap(2).AlignItems(ui.Center).Tooltip(nui.T("Deliverables")).Children(func() {
					nui.Icon(c, "paperclip", 13).TextColor(k.Text3)
					ui.Text(c, itoa(dl)).FontSize(nui.FSXs).TextColor(k.Text2)
				})
			}
			if mg := a.Merge; mg != nil {
				col, tip := k.OrangeFG, nui.T("Waiting to merge into {0}", mg.IntoBranch)
				switch {
				case len(mg.Conflicts) > 0:
					col, tip = k.RedFG, nui.T("Merge conflict")
				case mg.State == client.MergeMerged:
					col, tip = k.GreenFG, nui.T("Merged into {0}", mg.IntoBranch)
				}
				nui.Icon(c, "branch", 13).TextColor(col).Tooltip(tip)
			}
		})
	}
	ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
		if nui.Btn(c, nui.T("Open conversation"), "", nui.BtnPrimary, nui.BtnSm).Clicked() {
			g.act("open", a.ID)
		}
		if g.canFull && nui.Sleeping(*a) && nui.Btn(c, nui.T("Wake"), "play", nui.BtnDefault, nui.BtnSm).Clicked() {
			g.act("resume", a.ID)
		}
		ui.Box(c).Grow(1)
		if n := s.L.ByID[a.ID]; n != nil {
			more := nui.IconBtn(c, "more", nui.T("More"), 14)
			more.PopoverMenuButton(func(m *ui.Menu) { g.menuItems(m, n, a) }, nui.MenuLook(c, ui.PopoverMenuButtonOptions{}))
		}
	})
}

// approvalRow is one approval in the side card: what it asks and
// Approve / Reject (a question opens the conversation).
func (g *gview) approvalRow(ap client.Approval) {
	c, k := g.c, g.k
	ui.Column(c.Key("ap:" + ap.ID)).Gap(6).Children(func() {
		what := ap.Title
		if ap.Command != "" {
			what = ap.Command
		}
		t := ui.Text(c, what).FontSize(nui.FSSm).TextColor(k.Text).MaxLines(3)
		if ap.Command != "" {
			t.Font(nui.Mono)
		}
		ui.Row(c).Gap(8).Children(func() {
			if ap.Kind == "question" || ap.Kind == "workflow_limit" {
				if nui.Btn(c, nui.T("Answer…"), "", nui.BtnPrimary, nui.BtnSm).Clicked() {
					g.act("open", ap.SessionID)
				}
				return
			}
			if nui.Btn(c, nui.T("Approve"), "checkmark", nui.BtnPrimary, nui.BtnSm).Clicked() {
				g.answer(ap.ID, "allow_once")
			}
			if nui.Btn(c, nui.T("Reject"), "xmark", nui.BtnDefault, nui.BtnSm).Clicked() {
				g.answer(ap.ID, "reject_once")
			}
		})
	})
}

// answer answers an approval.
func (g *gview) answer(id, decision string) {
	g.s.cardAt = ""
	g.p.App.Do(func(ctx context.Context, src client.Source) error {
		if ap, ok := src.(client.SessionAPI); ok {
			return ap.AnswerWith(ctx, client.AnswerInput{ID: id, Decision: decision})
		}
		return src.Answer(ctx, id, decision)
	}, nil)
}

// lineBox is "Send it a line" at the side card's bottom: Enter sends the
// agent the line (a sleeping agent wakes for it).
func (g *gview) lineBox(a *client.Agent) {
	c, k, s := g.c, g.k, g.s
	if !g.canFull || a.Draft || a.Planned || a.BgTask != "" || a.Role == client.RoleSubagent || a.HandedTo != "" {
		return
	}
	ph := nui.T("Send it a line")
	ui.Row(c.Key("line:"+a.ID)).Height(34).Padding(0, 4, 0, 10).Gap(6).Radius(nui.RBtn).Background(k.FieldBG).Border(1, k.FieldBorder).
		AlignItems(ui.Center).Shrink(0).Children(func() {
		in := ui.TextInput(c, &s.line).Placeholder(ph).Grow(1).MinWidth(0).Background(ui.Transparent).Border(0, ui.Transparent).Padding(0).
			FontSize(nui.FSSm).Label(ph)
		send := nui.IconBtn(c, "arrow.up", nui.T("Send"), 12).Disabled(strings.TrimSpace(s.line) == "")
		if (in.Submitted() || send.Clicked()) && strings.TrimSpace(s.line) != "" {
			g.sendLine(a.ID, strings.TrimSpace(s.line))
		}
	})
}

// sendLine sends an agent a message from the side card.
func (g *gview) sendLine(id, text string) {
	s, p := g.s, g.p
	s.line = ""
	p.App.Do(func(ctx context.Context, src client.Source) error {
		return src.Prompt(ctx, id, client.PromptInput{Text: text})
	}, func() { p.App.Toast(nui.T("Sent")) })
}

// ── Put to sleep, asked first (Delete on an agent) ──

// sleepAsk is "Put X to sleep?".
type sleepAsk struct {
	open bool
	id   string
}

func (g *gview) sleepDialog() {
	c, s := g.c, g.s
	d := &s.sleep
	if !d.open {
		return
	}
	a := agentByID(g.w, d.id)
	if a == nil {
		*d = sleepAsk{}
		return
	}
	nui.Modal(c, &d.open, nui.T("Put {0} to sleep?", nui.RoleName(*a)), 420, func() {
		ui.Text(c, nui.SleepTip()).FontSize(nui.FSSm).TextColor(g.k.Text)
	}, func() {
		if nui.Btn(c, nui.T("Cancel"), "", nui.BtnDefault, nui.BtnMd).Clicked() {
			*d = sleepAsk{}
		}
		ui.Spacer(c)
		if nui.Btn(c, nui.SleepText(), "moon", nui.BtnPrimary, nui.BtnMd).Clicked() {
			g.p.App.SleepAgent(d.id)
			*d = sleepAsk{}
		}
	})
	if !d.open {
		*d = sleepAsk{}
	}
}

// ── Keys ──

// keys are the Graph's keys while no field takes text (and no dialog of
// its own shows).
func (g *gview) keys() {
	c, s := g.c, g.s
	if g.p.Phone || c.FocusTakesText() || s.renaming != "" || s.sleep.open || s.role.open || s.dlg.open || s.ask.open {
		return
	}
	if g.canNew() && !s.nm.m.IsOpen() {
		c.OnWindowShortcut(0, ui.KeyN, func() { g.openNewFromToolbar(ui.Rect{}) })
	}
	c.OnWindowShortcut(0, ui.KeySpace, func() {
		s.lastInput = g.now
		if s.selected != "" {
			s.lastSel, s.selected, s.cardAt = s.selected, "", ""
			return
		}
		id := s.lastSel
		if id == "" || g.findAgent(id) == nil {
			id = g.nearestCenter()
		}
		s.selected = id
	})
	del := func() {
		a := g.findAgent(s.selected)
		if a == nil {
			return
		}
		switch {
		case a.Draft && g.canDraft():
			g.deleteDraft(a.ID)
		case g.canFull && !a.Planned && a.BgTask == "" && a.Role != client.RoleSubagent && !nui.Sleeping(*a) && a.HandedTo == "":
			s.sleep = sleepAsk{open: true, id: a.ID}
		}
	}
	if s.selected != "" {
		c.OnWindowShortcut(0, ui.KeyDelete, del)
		c.OnWindowShortcut(0, ui.KeyBackspace, del)
	}
	if len(s.undo) > 0 {
		c.OnWindowShortcut(ui.Cmd, ui.KeyZ, g.undoLast)
	}
}

// held says whether the Graph keeps its order now: something is open over
// it, or it was changed a moment ago.
func (g *gview) held(now time.Time) bool {
	s := g.s
	return s.nm.m.IsOpen() || s.selected != "" || s.legend || s.sleep.open || now.Sub(s.editAt) < editHold
}
