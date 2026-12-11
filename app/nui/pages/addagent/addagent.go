// Package addagent is the sheet that adds an agent to a conversation that
// runs, turning it into a team: its program, model, mode, effort and
// machine (the start page's row), an optional name, and what it should do.
// The session page and the Team board both open it (Open) and draw it (View).
package addagent

import (
	"context"
	"strings"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
	"paddock/app/nui/pages/newtask"
)

// sheet is the sheet's state: one at a time, kept while the app runs.
type sheet struct {
	open  bool
	from  string // the session it was opened on
	under string // the agent it is to work under
	m     client.Member
	name  string
	task  string
	// tried: Start was pressed with nothing to do, so the field says so.
	tried bool
	busy  bool
	err   string
}

// Open opens the sheet for the conversation session, with the agent
// program of that conversation (or the first installed one) chosen.
func Open(app *nui.App, w *client.Workspace, session string) {
	prog := ""
	if a, ok := agentOf(w, session); ok {
		prog = a.Program
	}
	pageStateOf(app).cur = sheet{open: true, from: session, m: newtask.DefaultMember(w, prog)}
	// Under the agent it was opened on, where one can be (else the lead).
	lead, _ := leadOf(w, session)
	pageStateOf(app).cur.under = lead.ID
	for _, a := range parents(w, session) {
		if a.ID == session {
			pageStateOf(app).cur.under = session
		}
	}
}

func init() {
	nui.AddAgentUnder = func(a *nui.App, id string) {
		Open(a, a.Workspace(), id)
		// The session page and the board draw the sheet.
		if path := a.Router.Path(); !strings.HasPrefix(path, "/session/") && !strings.HasPrefix(path, "/board") {
			a.Go("/session/" + id)
		}
	}
}

// parents are the agents of session's team a new one can work under: not
// a history, a sub-agent its program runs, nor one not started yet.
func parents(w *client.Workspace, session string) []client.Agent {
	from, ok := agentOf(w, session)
	if !ok {
		return nil
	}
	var out []client.Agent
	for _, a := range w.Agents {
		if a.TaskID == from.TaskID && !nui.IsHistory(a) && a.Role != client.RoleSubagent && !a.Planned {
			out = append(out, a)
		}
	}
	return out
}

// Shown tells whether the sheet is open.
func Shown(a *nui.App) bool { return pageStateOf(a).cur.open }

func agentOf(w *client.Workspace, id string) (client.Agent, bool) {
	if w != nil {
		for _, a := range w.Agents {
			if a.ID == id {
				return a, true
			}
		}
	}
	return client.Agent{}, false
}

// leadOf is the agent the new one works under: the lead of the session's
// task, else the session itself (a conversation alone is its own lead).
func leadOf(w *client.Workspace, id string) (lead client.Agent, self bool) {
	a, _ := agentOf(w, id)
	if a.ID == "" {
		a.ID = id
	}
	if w != nil {
		for _, t := range w.Tasks {
			if t.ID == a.TaskID && t.Lead != "" {
				if l, ok := agentOf(w, t.Lead); ok {
					return l, l.ID == a.ID
				}
			}
		}
	}
	return a, true
}

// View draws the sheet while it is open: a sheet over the window, and on a
// phone one the width of the screen from the bottom, its rows 44 high.
func View(c *ui.Context, p *nui.Page, w *client.Workspace) {
	if !pageStateOf(p.App).cur.open {
		return
	}
	s := &pageStateOf(p.App).cur
	title := nui.T("Add an agent")
	// typed text, or a start under way, is not lost to a stray click
	busy := nui.Busy(s.busy || strings.TrimSpace(s.name) != "" || strings.TrimSpace(s.task) != "")
	body := func() { form(c, p, w, s) }
	foot := func() { footer(c, p, w, s) }
	if !p.Phone {
		nui.SheetDialog(c, &s.open, title, 560, body, foot, busy)
		return
	}
	k := nui.Tok(c)
	nui.GuardDialog(c, &s.open, []nui.DialogOpt{busy}, func(backdrop, panel ui.Element, closed *bool) {
		backdrop.Background(k.Scrim)
		nui.PhoneSheet(c, backdrop, panel) // its Start above the home indicator
		_, h := c.Size()
		panel.MaxHeight(h*.92).Clip().Background(k.SheetBG).Border(1, k.GlassBorder).Label(title)
		ui.Row(c).Padding(14, 14, 6, 20).Gap(8).Children(func() {
			ui.Text(c, title).FontSize(nui.FSH2).Bold().TextColor(k.Text).Grow(1).MinWidth(0).SingleLine()
			if nui.IconBtn(c, "xmark", nui.T("Close"), 14).Size(44, 44).Clicked() {
				*closed = true
			}
		})
		nui.Scroll(c).Shrink(1).MinHeight(0).Children(func() {
			ui.Column(c).Padding(4, 20-nui.ScrollGutter, 6, 20).Children(body)
		})
		ui.Column(c).Padding(12, 20, 16, 20).Gap(8).Children(foot)
	})
}

func form(c *ui.Context, p *nui.Page, w *client.Workspace, s *sheet) {
	k := nui.Tok(c)
	ui.Column(c).Gap(14).Children(func() {
		ui.Column(c).Gap(6).Children(func() {
			nui.SectLabel(c, nui.T("Agent program"))
			newtask.MemberRow(c, p, w, &s.m)
		})
		ui.Column(c).Gap(6).Children(func() {
			nui.SectLabel(c, nui.T("Name or role (optional)"))
			ph := s.m.Program
			for _, pr := range w.Programs {
				if pr.ID == s.m.Program {
					ph = pr.Name
				}
			}
			in := nui.TextBox(c, &s.name, ph)
			if p.Phone {
				in.MinHeight(44)
			}
			if in.Changed() && len([]rune(s.name)) > 32 {
				s.name = string([]rune(s.name)[:32])
			}
		})
		ui.Column(c).Gap(6).Children(func() {
			nui.SectLabel(c, nui.T("What should it do?"))
			area := nui.TextAreaBox(c, &s.task, nui.T("What to change, where, and how to know it is done")).Lines(4, 10).FontSize(nui.FS)
			if s.tried && strings.TrimSpace(s.task) == "" {
				area.BorderColor(k.Red)
				nui.ErrorText(c, nui.T("Say what it should do."))
			}
		})
		ui.Column(c).Gap(6).Children(func() {
			nui.SectLabel(c, nui.T("Works under"))
			under := s.under
			var opts []nui.Option
			for _, a := range parents(w, s.from) {
				opts = append(opts, nui.Option{Value: a.ID, Label: nui.RoleName(a), Logo: a.Icon})
				if a.ID == s.under {
					under = nui.RoleName(a)
				}
			}
			if len(opts) > 1 {
				dd := nui.Dropdown(c, &s.under, opts, nui.DropdownOpts{Field: true})
				if p.Phone {
					dd.MinHeight(44)
				}
			} else {
				row := ui.Row(c).Gap(8).Padding(0, 12).MinHeight(32).Radius(nui.RBtn).Background(k.Well).AlignItems(ui.Center)
				if p.Phone {
					row.MinHeight(44)
				}
				row.Children(func() {
					ui.Text(c, under).FontSize(nui.FSSm).TextColor(k.Text).SingleLine().MinWidth(0).Shrink(1)
				})
			}
			ui.Text(c, nui.T("It works on its own and reports to {0} when done.", under)).
				FontSize(nui.FSXs).LineHeight(1.5).TextColor(k.Text3)
		})
		if s.err != "" {
			nui.ErrorText(c, s.err)
		}
	})
}

func footer(c *ui.Context, p *nui.Page, w *client.Workspace, s *sheet) {
	cancel := nui.Btn(c, nui.T("Cancel"), "", nui.BtnDefault, nui.BtnMd)
	start := nui.Btn(c, nui.T("Start"), "play", nui.BtnPrimary, nui.BtnMd).Disabled(s.busy)
	if p.Phone {
		start.MinHeight(44).Justify(ui.Center)
		cancel.MinHeight(44).Justify(ui.Center)
	}
	if cancel.Clicked() {
		s.open = false
	}
	if start.Clicked() {
		begin(p, w, s)
	}
}

// begin adds the agent: a field left empty says so; a refusal of the Hub
// shows in the sheet, which stays open; else the sheet closes and a toast
// offers to open the new conversation.
func begin(p *nui.Page, w *client.Workspace, s *sheet) {
	if s.busy {
		return
	}
	if strings.TrimSpace(s.task) == "" {
		s.tried = true
		return
	}
	s.busy, s.err = true, ""
	in := client.AddAgentInput{Program: s.m.Program, Model: s.m.Model, Mode: s.m.Mode, Effort: s.m.Effort, Device: s.m.Device,
		Name: strings.TrimSpace(s.name), Task: s.task, Parent: s.under}
	from := s.from
	var id string
	var fail error
	p.App.Do(func(ctx context.Context, src client.Source) error {
		ad, ok := src.(client.TeamAPI)
		if !ok {
			fail = client.ErrUnsupported
			return nil
		}
		id, fail = ad.AddAgent(ctx, from, in)
		return nil
	}, func() {
		s.busy = false
		if fail != nil {
			s.err = nui.ErrText(fail)
			return
		}
		s.open = false
		name := in.Name
		if a, ok := agentOf(p.Workspace(), id); ok {
			name = nui.RoleName(a)
		}
		if name == "" {
			name = in.Program
		}
		p.App.Reload("session:" + from)
		p.App.ToastAction(nui.T("Added {0}", name), nui.T("Open"), func() { p.Go("/session/" + id) })
	})
}
