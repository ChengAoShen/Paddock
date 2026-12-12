// Package home renders the workspace Overview.
package home

import (
	"cmp"
	"context"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
)

func init() {
	nui.Register(nui.PageDef{Head: "home", Title: "Overview", View: view})
}

type state struct {
	message  string
	sending  bool
	memory   *memoryEditor
	proposal *botProposal
}

func view(c *ui.Context, p *nui.Page) {
	st := homeState(p.App)
	w := p.Workspace()
	ui.Column(c).Gap(14).Children(func() {
		if w == nil {
			nui.Loading(c)
			return
		}
		if p.Phone {
			quotaButton(c, p, w)
		}
		quotaNudge(c.Key("quota-nudge"), p, w.Accounts)
		// The line under the grid is gone: its quota is the Quota widget,
		// sleeping idle members is in Running, signing in again in Quota,
		// and a machine down shows on the sidebar's Devices.
		nui.WidgetGrid(c.Key("grid"), p, w, defaultGrid(p.App.Settings()), presets()...)
		if st.memory != nil {
			memory(c.Key("memory"), p, st)
		}
	})
}

// homeState is the Overview's state, which its widgets share.
func homeState(a *nui.App) *state {
	return nui.StateOf(a, "home", func() *state { return &state{} })
}

// botRoute is the Secretary Bot's conversation, or a new task without one.
func botRoute(w *client.Workspace) (session, route string) {
	session, route = "", "/new"
	if w != nil && w.Secretary != nil && w.Secretary.Enabled {
		session = w.Secretary.Session
		route = "/session/" + cmp.Or(session, "secretary")
	}
	return session, route
}

// composer is the Secretary Bot widget: what it said last (or what to ask
// it), what it proposes, and a line to it at the bottom.
func composer(c *ui.Context, p *nui.Page, w *client.Workspace, st *state) {
	session, route := botRoute(w)
	k := nui.Tok(c)
	ui.Column(c).Gap(8).Grow(1).MinWidth(0).Children(func() {
		switch sec := w.Secretary; {
		case sec == nil || !sec.Enabled:
			nui.WidgetEmpty(c, nui.T("The Secretary Bot is off. Turn it on in Settings to have it watch every team."))
		case sec.Last != "":
			ui.Column(c).Gap(4).Padding(10, 12).Radius(nui.RTile).Background(k.Well).MinWidth(0).Children(func() {
				if !sec.LastTime.IsZero() {
					nui.Faint(c, nui.RunTime(sec.LastTime, true))
				}
				ui.Text(c, sec.Last).FontSize(nui.FSSm).TextColor(k.Text).MaxLines(8)
			})
		default:
			nui.WidgetEmpty(c, nui.T("Tell it what you want done, such as \"finish the login page by Friday\"."))
		}
		proposalCard(c, p, w, st, session, route)
		// The line to it follows what it said, not the column's foot: a
		// full-column Bot is taller than the window.
		ui.Row(c).Gap(8).Children(func() {
			input := nui.TextBox(c, &st.message, nui.T("Say something, or assign a task…")).Grow(1).MinWidth(0)
			button := nui.Btn(c, nui.T("Send"), "", nui.BtnPrimary, nui.BtnMd).Disabled(st.sending)
			nui.IconBtn(c, "plus", nui.T("Create"), 16).PopoverMenuButton(func(m *ui.Menu) {
				if m.Item(nui.T("New task")).Chosen() {
					p.Go("/new")
				}
				if m.Item(nui.T("New event")).Chosen() {
					p.Go("/schedule?new=1")
				}
			}, nui.MenuLook(c))
			if st.sending || (!input.Submitted() && !button.Clicked()) {
				return
			}
			message := strings.TrimSpace(st.message)
			if message == "" {
				if session == "" {
					p.Go(route)
				}
				return
			}
			if _, hasWS := p.App.Backend().Source().(client.WorkspaceAPI); hasWS && nui.Can(w, "full") {
				if prop := parseBotProposal(message, time.Now()); prop != nil {
					prop.projectID = defaultProposalProject(w, message, prop.kind == proposalRule)
					st.proposal = prop
					return
				}
			}
			if session == "" {
				// No Bot to take it: the new task starts with it as its
				// prompt, not an empty box.
				st.message = ""
				p.Go(newTaskRoute(route, message))
				return
			}
			sendToBot(p, st, session, route, message)
		})
	})
}

// newTaskRoute carries message to the new-task page as its prompt; other
// routes (the Bot's conversation, waiting to start) take it as they are.
func newTaskRoute(route, message string) string {
	if route != "/new" || message == "" {
		return route
	}
	return "/new?prompt=" + url.QueryEscape(message)
}

func sendToBot(p *nui.Page, st *state, session, route, message string) {
	st.sending = true
	p.App.DoErr(func(ctx context.Context, src client.Source) error {
		return src.Prompt(ctx, session, client.PromptInput{Text: message})
	}, func(err error) {
		st.sending = false
		if err == nil {
			if strings.TrimSpace(st.message) == message {
				st.message = ""
			}
			p.Go(route)
		}
	})
}

func attention(c *ui.Context, p *nui.Page, w *client.Workspace, size nui.WidgetSize) {
	if len(w.Attention) == 0 {
		nui.WidgetEmpty(c, nui.T("All clear"))
		return
	}
	for _, item := range w.Attention[:min(size.Rows(), len(w.Attention))] {
		route := "/board?attention=1"
		if item.Kind != client.AttentionApproval && item.SessionID != "" {
			route = "/session/" + url.PathEscape(item.SessionID)
		}
		link(c.Key(item.ID), cmp.Or(item.Title, item.Detail, nui.T("Needs you")), route, p)
	}
}

// plan is a planned task: an event to do, or a rule's next run.
type plan struct {
	id, title, route, status string
	at                       time.Time
	rule                     bool
}

// plans are the events still to do (from today on) and the rules' next
// runs, soonest first.
func plans(w *client.Workspace, now time.Time) []plan {
	y, m, d := now.Date()
	today := time.Date(y, m, d, 0, 0, 0, 0, now.Location())
	var out []plan
	for _, e := range w.Events {
		at := cmp.Or(e.DeadlineAt, e.PlannedStart)
		if e.Status == "done" || e.Status == "completed" || at.IsZero() || at.Before(today) {
			continue
		}
		out = append(out, plan{id: e.ID, title: e.Title, route: eventRoute(e.ID), status: e.Status, at: at})
	}
	for _, r := range w.Workflows {
		if r.Disabled || r.Paused || r.NextRun.IsZero() {
			continue
		}
		out = append(out, plan{id: r.ID, title: r.Title, route: "/rules", at: r.NextRun, rule: true})
	}
	slices.SortStableFunc(out, func(a, b plan) int { return a.at.Compare(b.at) })
	return out
}

func planned(c *ui.Context, p *nui.Page, w *client.Workspace, size nui.WidgetSize) {
	items := plans(w, time.Now())
	if len(items) == 0 {
		nui.WidgetEmpty(c, nui.T("Nothing planned yet."))
		return
	}
	k := nui.Tok(c)
	for _, it := range items[:min(size.Rows(), len(items))] {
		ui.Row(c.Key(it.id)).Gap(6).MinWidth(0).Children(func() {
			if it.rule {
				nui.Icon(c, "schedule", 12).TextColor(k.Text2)
			} else {
				nui.Dot(c, k.Text3, 7)
			}
			link(c, it.title+" · "+nui.RunTime(it.at, true), it.route, p)
		})
	}
}

func eventRoute(id string) string { return "/schedule?event=" + url.QueryEscape(id) }

func link(c *ui.Context, label, route string, p *nui.Page) {
	if nui.Btn(c, label, "", nui.BtnGhost, nui.BtnSm).MinWidth(0).AlignSelf(ui.Start).MarginLeft(-10).Tooltip(label).Clicked() {
		p.Go(route)
	}
}
