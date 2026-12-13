package session

import (
	"context"
	"encoding/json"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"

	"paddock/app/client"
	"paddock/app/nui"
)

// A team's advisor (client/advisor.go): a strong model in a read-only
// conversation that the team's agents consult. Its conversation is this
// page without a worktree's tools (as the secretary's); in any
// conversation a consultation is one quiet line, the advisor's notes are
// lines that open to its review, and the ⋯ menu and the tree can ask it.

func isAdvisor(a client.Agent) bool { return a.Role == client.RoleAdvisor }

// bare: the conversation has none of a worktree's tools (changes, split,
// terminal, tree): the secretary's and the advisor's.
func bare(a client.Agent) bool { return isSecretary(a) || isAdvisor(a) }

// advisorAsk is the "Ask the advisor…" dialog's.
type advisorAsk struct {
	open bool
	text string
}

// consultTool tells whether an item is a call of the paddock consult tool.
func consultTool(it *client.Item) bool {
	if it.Kind != "tool" || it.Tool == nil {
		return false
	}
	name, ok := paddockTool(it.Tool.Title)
	return ok && name == "consult"
}

// consultQuestion is the question a consult call asked.
func consultQuestion(tc *client.ToolCall) string {
	var m map[string]any
	if json.Unmarshal([]byte(tc.Input), &m) != nil {
		return ""
	}
	s, _ := m["question"].(string)
	return strings.TrimSpace(s)
}

// consultLine is a consultation: a quiet line, centered, that opens to the
// question and the advisor's answer (or what the tool said instead).
func consultLine(c *ui.Context, st *state, it *client.Item) {
	k := nui.Tok(c)
	tc := it.Tool
	model, answer := client.ConsultAnswer(tc.Output)
	label := nui.T("Consulted the advisor")
	switch {
	case answer != "" && model != "":
		label = nui.T("Consulted the advisor · {0}", model)
	case answer == "" && tc.Output == "" && toolState(tc.Status) != "done" && toolState(tc.Status) != "error":
		label = nui.T("Consulting the advisor…")
	}
	open := st.open[it.ID]
	ui.Column(c).FillWidth().Gap(8).Children(func() {
		quietToggle(c, st, it.ID, "bubble", label, open)
		if !open {
			return
		}
		nui.Card(c).Padding(10, 12).Gap(8).Children(func() {
			if q := consultQuestion(tc); q != "" {
				nui.SectLabel(c, nui.T("Question"))
				ui.Text(c, q).FontSize(nui.FSSm).TextColor(k.Text)
			}
			switch {
			case answer != "":
				nui.SectLabel(c, nui.T("The advisor's answer"))
				markdown.View(c, answer, &st.md)
			case strings.TrimSpace(tc.Output) != "":
				ui.Text(c, strings.TrimSpace(tc.Output)).FontSize(nui.FSSm).TextColor(k.Text2)
			}
		})
	})
}

// quietToggle is a quiet line that opens what is under it (the
// secretary's runs, a consultation, an advisor's note); col is its color
// (Text3 for a quiet one).
func quietToggle(c *ui.Context, st *state, key, icon, label string, open bool, col ...ui.Color) {
	k := nui.Tok(c)
	fg := k.Text3
	if len(col) > 0 {
		fg = col[0]
	}
	ui.Row(c).Justify(ui.Center).Children(func() {
		b := ui.ButtonBase(c).Gap(5).Padding(2, 10).Radius(nui.RBtn).Shrink(1).MinWidth(0).Label(label).Expanded(open)
		if b.Hovered() {
			b.Background(k.Hover)
		}
		if b.Clicked() {
			toggle(st, key)
		}
		b.Children(func() {
			nui.Icon(c, icon, 11).TextColor(fg)
			ui.Text(c, label).FontSize(nui.FSXs).TextColor(fg).Shrink(1)
			nui.Icon(c, map[bool]string{false: "chevron.down", true: "chevron.up"}[open], 10).TextColor(fg)
		})
	})
}

// advisorNoteKind tells whether a note is the advisor's.
func advisorNoteKind(n *client.Note) bool {
	switch n.Kind {
	case client.NoteAdvisorHeld, client.NoteAdvisorObjected, client.NoteAdvisorOverruled, client.NoteAdvisorAnswer:
		return true
	}
	return false
}

// advisorNoteText words an advisor's note.
func advisorNoteText(n *client.Note) string {
	switch n.Kind {
	case client.NoteAdvisorHeld:
		return nui.T("The advisor asked for changes")
	case client.NoteAdvisorObjected:
		return nui.T("The advisor objected")
	case client.NoteAdvisorOverruled:
		return nui.T("Reported over the advisor's objection")
	}
	return nui.T("The advisor answered")
}

// advisorNote is an advisor's note: a line (in the warning's color when it
// held or objected) that opens to its review, or to the question and its
// answer; the card asks it again (the ⋯ has no "Ask the advisor…":
// docs/archive/PLAN-整修.md 3.1).
func advisorNote(c *ui.Context, p *nui.Page, st *state, w *client.Workspace, it *client.Item) {
	k := nui.Tok(c)
	n := it.Note
	col := k.OrangeFG
	if n.Kind == client.NoteAdvisorAnswer {
		col = k.Text2
	}
	open := st.open[it.ID]
	ui.Column(c).FillWidth().Gap(8).Children(func() {
		quietToggle(c, st, it.ID, "bubble", advisorNoteText(n), open, col)
		if !open {
			return
		}
		nui.Card(c).Padding(10, 12).Gap(8).Children(func() {
			if n.Kind == client.NoteAdvisorAnswer {
				if q := strings.TrimSpace(n.Title); q != "" {
					nui.SectLabel(c, nui.T("Question"))
					ui.Text(c, q).FontSize(nui.FSSm).TextColor(k.Text)
				}
				nui.SectLabel(c, nui.T("The advisor's answer"))
			} else {
				nui.SectLabel(c, nui.T("Advisor's review"))
			}
			if d := strings.TrimSpace(n.Detail); d != "" {
				markdown.View(c, d, &st.md)
			}
			if det := loadDetail(p, st.id).Value; det != nil && canAskAdvisor(p, det, w) {
				ui.Row(c).Children(func() {
					if nui.Btn(c, nui.T("Ask the advisor…"), "bubble", nui.BtnDefault, nui.BtnXs).Clicked() {
						openAskAdvisor(st)
					}
				})
			}
		})
	})
}

// taskAdvisor is the advisor of the session's team, as the workspace has
// it now (the detail's task as it was read otherwise); nil for none.
func taskAdvisor(d *client.SessionDetail, w *client.Workspace) *client.TaskAdvisor {
	id := d.Task.ID
	if id == "" {
		id = d.Agent.TaskID
	}
	if w != nil && id != "" {
		for i := range w.Tasks {
			if w.Tasks[i].ID == id {
				return w.Tasks[i].Advisor
			}
		}
	}
	return d.Task.Advisor
}

// advisorOps is the source's, when it has advisors.
func advisorOps(p *nui.Page) (client.TeamAPI, bool) {
	ops, ok := p.App.Backend().Source().(client.TeamAPI)
	return ops, ok
}

// canAskAdvisor: the session's team has an advisor that is not this
// session, the source can ask it and the device may act.
func canAskAdvisor(p *nui.Page, d *client.SessionDetail, w *client.Workspace) bool {
	adv := taskAdvisor(d, w)
	if adv == nil || adv.Session == d.Agent.ID || isAdvisor(d.Agent) || !nui.Can(w, "full") {
		return false
	}
	_, ok := advisorOps(p)
	return ok
}

// canAddAdvisor: the session's team has none and one can be added.
func canAddAdvisor(p *nui.Page, d *client.SessionDetail, w *client.Workspace) bool {
	if d.Task.ID == "" || taskAdvisor(d, w) != nil || bare(d.Agent) || !nui.Can(w, "full") {
		return false
	}
	_, ok := advisorOps(p)
	return ok
}

// openAskAdvisor opens the "Ask the advisor…" dialog.
func openAskAdvisor(st *state) { st.advisor = &advisorAsk{open: true} }

// askAdvisorDialog asks for the question; the answer comes later, as a
// note of this conversation.
func askAdvisorDialog(c *ui.Context, p *nui.Page, st *state, d *client.SessionDetail) {
	aa := st.advisor
	if aa == nil {
		return
	}
	k := nui.Tok(c)
	title := nui.T("Ask the advisor")
	send := func() {
		q := strings.TrimSpace(aa.text)
		if q == "" {
			return
		}
		aa.open = false
		task, id := d.Task.ID, d.Agent.ID
		if task == "" {
			task = d.Agent.TaskID
		}
		p.App.Do(func(ctx context.Context, s client.Source) error {
			ops, ok := s.(client.TeamAPI)
			if !ok {
				return client.ErrUnsupported
			}
			return ops.AskAdvisor(ctx, task, id, q)
		}, func() { p.App.Toast(nui.T("The answer shows in this conversation.")) })
	}
	nui.GuardDialog(c, &aa.open, []nui.DialogOpt{nui.Busy(strings.TrimSpace(aa.text) != "")}, func(backdrop, panel ui.Element, _ *bool) {
		backdrop.Background(k.Scrim)
		panel.Width(460).Padding(20).Gap(12).Radius(nui.RCard).Background(k.SheetBG).Border(1, k.GlassBorder).Shadow(0, 8, 32, 0, k.GlassShadow).Label(title)
		panel.Children(func() {
			ui.Text(c, title).FontSize(nui.FSH2).FontWeight(600).TextColor(k.Text)
			nui.Faint(c, nui.T("It reads this conversation's work and answers here."))
			ui.TextArea(c, &aa.text).Lines(3, 8).FillWidth().AutoFocus().Label(nui.T("Question")).Placeholder(nui.T("What should the advisor look at?"))
			ui.Row(c).Gap(8).Justify(ui.End).Children(func() {
				if nui.Btn(c, nui.T("Cancel"), "", nui.BtnDefault, nui.BtnMd).Clicked() {
					aa.open = false
				}
				if nui.Btn(c, nui.T("Ask"), "", nui.BtnPrimary, nui.BtnMd).Disabled(strings.TrimSpace(aa.text) == "").Clicked() {
					send()
				}
			})
		})
	})
	if !aa.open {
		st.advisor = nil
	}
}

// addAdvisor gives the team an advisor: Claude where it is installed,
// else the lead's program; the backend picks its strongest model.
func addAdvisor(p *nui.Page, d *client.SessionDetail, w *client.Workspace) {
	prog := ""
	if w != nil {
		for _, pr := range w.Programs {
			if pr.ID == "claude" && pr.Installed {
				prog = "claude"
			}
		}
	}
	if prog == "" {
		prog = d.Agent.Program
		if w != nil {
			if l, ok := findAgent(w.Agents, d.Task.Lead); ok {
				prog = l.Program
			}
		}
	}
	spec := client.DefaultAdvisorSpec()
	spec.Program = prog
	task := d.Task.ID
	p.App.Do(func(ctx context.Context, s client.Source) error {
		ops, ok := s.(client.TeamAPI)
		if !ok {
			return client.ErrUnsupported
		}
		return ops.AddAdvisor(ctx, task, spec)
	}, nil)
}

// advisorMenu is the advisor's ⋯: find, compact.
func advisorMenu(c *ui.Context, p *nui.Page, st *state, d *client.SessionDetail) {
	b := nui.IconBtn(c, "more", nui.T("More"), 18)
	b.PopoverMenuButton(func(m *ui.Menu) {
		if m.Item(nui.T("Find in conversation")).Chosen() {
			st.phoneTab = "chat"
			openFind(st)
		}
		ok, why := canCompact(d)
		if m.Item(nui.T("Compact now")).Subtitle(nui.T("Summarize to free up context")).Disabled(!ok).Tooltip(why).Chosen() && ok {
			compactNow(p, d)
		}
		closeColumnItem(m, p, st)
	}, nui.MenuLook(c, ui.PopoverMenuButtonOptions{At: ui.AnchorBottomEnd, Self: ui.AnchorTopEnd}))
}
