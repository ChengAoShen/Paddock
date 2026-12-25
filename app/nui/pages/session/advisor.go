package session

import (
	"cmp"
	"context"
	"encoding/json"
	"slices"
	"strings"

	s "github.com/egoist/mygo/style"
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

// consultLine is a consultation: a quiet line, centered, that opens to the
// question and the advisor's answer (or what the tool said instead).
func (cv *convo) consultLine(it *ui.Memo[*client.Item]) {
	k, id := nui.Tok(), ui.Untrack(it.Get).ID
	last := ui.Untrack(it.Get).Tool
	tc := ui.NewMemo(func() *client.ToolCall {
		if t := it.Get().Tool; t != nil {
			last = t
		}
		return last
	})
	ui.Column().Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
		cv.quietToggle(id, "bubble", func() string {
			model, answer := client.ConsultAnswer(tc.Get().Output)
			switch {
			case answer != "" && model != "":
				return nui.T("Consulted the advisor · {0}", model)
			case answer == "" && tc.Get().Output == "" && toolState(tc.Get().Status) != "done" && toolState(tc.Get().Status) != "error":
				return nui.T("Consulting the advisor…")
			}
			return nui.T("Consulted the advisor")
		}, nil)
		ui.Show(cv.opened(id), func() {
			nui.Card().Style(s.Padding(10, 12), s.Gap(8)).Children(func() {
				ui.DynamicOn(tc.Get, func(tc *client.ToolCall) {
					if q := consultQuestion(tc); q != "" {
						nui.SectLabel(nui.T("Question"))
						ui.Text(q).Style(s.FontSize(nui.FSSm), s.TextColor(k.Text))
					}
					if _, answer := client.ConsultAnswer(tc.Output); answer != "" {
						nui.SectLabel(nui.T("The advisor's answer"))
						markdown.View(answer, cv.st.md)
					} else if out := strings.TrimSpace(tc.Output); out != "" {
						ui.Text(out).Style(s.FontSize(nui.FSSm), s.TextColor(k.Text2))
					}
				})
			})
		})
	})
}

// quietToggle is a quiet line that opens what is under it (the secretary's
// runs, a consultation, an advisor's note), its open state kept by key; ink
// is its color (nil: a quiet one).
func (cv *convo) quietToggle(key, icon string, label func() string, ink func() s.Color) {
	k, open := nui.Tok(), cv.opened(key)
	if ink == nil {
		ink = func() s.Color { return k.Text3 }
	}
	row, b := ui.Row(), s.Of(s.Gap(5), s.Padding(2, 10))
	size, fs := float32(11), float32(nui.FSXs)
	if cv.p.Phone { // a line of its own to tap, from the left
		row.Style(s.Margin(-8, 0))
		b, size, fs = s.Of(s.Gap(8), s.Height(nui.PhoneTap)), 16, 14
	} else {
		row.Style(s.Justify(s.Center))
	}
	row.Children(func() {
		ui.ButtonBase().Style(b, s.Radius(nui.RBtn), s.Shrink(1), s.MinWidth(0), s.TextColor(ink), s.Hover(s.Background(k.Hover))).Label(label).Expanded(open).
			OnClick(func() { cv.toggle(key) }).Children(func() {
			nui.Icon(icon, size)
			ui.Text(label).Style(s.FontSize(fs), s.Shrink(1), s.MinWidth(0))
			nui.Icon(func() string {
				if open() {
					return "chevron.up"
				}
				return "chevron.down"
			}, 10)
		})
	})
}

// advisorNote is an advisor's note: a line (in the warning's color when it
// held or objected) that opens to its review, or to the question and its
// answer; the card asks it again (the ⋯ has no "Ask the advisor…").
func (cv *convo) advisorNote(it *client.Item) {
	k, n := nui.Tok(), it.Note
	col := k.OrangeFG
	if n.Kind == client.NoteAdvisorAnswer {
		col = k.Text2
	}
	ui.Column().Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
		cv.quietToggle(it.ID, "bubble", func() string { return advisorNoteText(n) }, func() s.Color { return col })
		ui.Show(cv.opened(it.ID), func() {
			nui.Card().Style(s.Padding(10, 12), s.Gap(8)).Children(func() {
				if n.Kind == client.NoteAdvisorAnswer {
					if q := strings.TrimSpace(n.Title); q != "" {
						nui.SectLabel(nui.T("Question"))
						ui.Text(q).Style(s.FontSize(nui.FSSm), s.TextColor(k.Text))
					}
					nui.SectLabel(nui.T("The advisor's answer"))
				} else {
					nui.SectLabel(nui.T("Advisor's review"))
				}
				if d := strings.TrimSpace(n.Detail); d != "" {
					markdown.View(d, cv.st.md)
				}
				ui.Show(cv.canAskAdvisor, func() {
					ui.Row().Children(func() {
						nui.Btn(nui.T("Ask the advisor…"), "bubble", nui.BtnDefault, nui.BtnXs).OnClick(cv.askAdvisor)
					})
				})
			})
		})
	})
}

// canAskAdvisor: the session's team has an advisor that is not this session,
// the source can ask it and the device may act.
func (cv *convo) canAskAdvisor() bool {
	adv := taskAdvisor(cv.d(), cv.w())
	_, ok := cv.app.Backend().Source().(client.TeamAPI)
	return ok && cv.full && adv != nil && adv.Session != cv.id && cv.kind != kindAdvisor
}

// canAddAdvisor: the session's team has none and one can be added.
func (cv *convo) canAddAdvisor() bool {
	d := cv.d()
	_, ok := cv.app.Backend().Source().(client.TeamAPI)
	return ok && cv.full && d.Task.ID != "" && taskAdvisor(d, cv.w()) == nil && !cv.bare()
}

// askAdvisor asks for the question; the answer comes later, as a note of
// this conversation.
func (cv *convo) askAdvisor() {
	d := cv.d()
	task, text := cmp.Or(d.Task.ID, d.Agent.TaskID), ui.NewSignal("")
	some := func() bool { return strings.TrimSpace(text.Get()) != "" }
	cv.app.OpenDialog(func(open *ui.Signal[bool]) {
		nui.Modal(open, nui.T("Ask the advisor"), 460, func(func()) {
			nui.Faint(nui.T("It reads this conversation's work and answers here."))
			nui.TextAreaBox(text, nui.T("What should the advisor look at?")).Lines(3, 8).Style(s.Width(s.Fill)).AutoFocus().Label(nui.T("Question"))
		}, nui.DialogFoot(nui.T("Ask"), nui.BtnPrimary, func() bool { return !some() }, func() {
			open.Set(false)
			q := strings.TrimSpace(text.Peek())
			cv.app.Do(func(ctx context.Context, src client.Source) error {
				t, err := teamOps(src)
				if err != nil {
					return err
				}
				return t.AskAdvisor(ctx, task, cv.id, q)
			}, func() { cv.app.Toast(nui.T("The answer shows in this conversation.")) })
		}), nui.Busy(some))
	})
}

// addAdvisor gives the team an advisor: Claude where it is installed, else
// the lead's program; the backend picks its strongest model.
func (cv *convo) addAdvisor() {
	d, w := cv.d(), cv.w()
	spec := client.DefaultAdvisorSpec()
	spec.Program = d.Agent.Program
	if l, ok := agentOf(w, d.Task.Lead); ok {
		spec.Program = l.Program
	}
	if w != nil && slices.ContainsFunc(w.Programs, func(pr client.Program) bool { return pr.ID == "claude" && pr.Installed }) {
		spec.Program = "claude"
	}
	cv.app.Do(func(ctx context.Context, src client.Source) error {
		t, err := teamOps(src)
		if err != nil {
			return err
		}
		return t.AddAdvisor(ctx, d.Task.ID, spec)
	}, nil)
}
