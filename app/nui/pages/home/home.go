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
	message   string
	sending   bool
	customize bool
	memory    *memoryEditor
	proposal  *botProposal
}

func view(c *ui.Context, p *nui.Page) {
	root := ui.Column(c).Gap(14)
	st := ui.Local(root, "overview", func() state { return state{} })
	w := p.Workspace()
	root.Children(func() {
		if w == nil {
			nui.Loading(c)
			return
		}
		if p.Phone {
			quotaButton(c, p, w)
		}
		quotaNudge(c.Key("quota-nudge"), p, w.Accounts)
		composer(c, p, w, st)
		body := ui.Row(c).Gap(14)
		if p.Phone {
			body = ui.Column(c).Gap(14)
		}
		body.Children(func() {
			triage := ui.Column(c).Gap(12)
			if !p.Phone {
				width := float32(280)
				if len(w.Attention) == 0 {
					width = 220
				}
				triage.Width(width).MinWidth(150)
			}
			triage.Children(func() {
				attention(c, p, w)
				today(c, p, w)
			})
			widgets(c, p, w, st)
		})
		statusBar(c, p, w)
		if st.customize {
			customize(c.Key("customize"), p, &st.customize)
		}
		if st.memory != nil {
			memory(c.Key("memory"), p, st)
		}
	})
}

func composer(c *ui.Context, p *nui.Page, w *client.Workspace, st *state) {
	session, route := "", "/new"
	if w.Secretary != nil && w.Secretary.Enabled {
		session = w.Secretary.Session
		route = "/session/" + cmp.Or(session, "secretary")
	}
	nui.Card(c).Padding(12).Gap(8).Children(func() {
		ui.Row(c).Gap(8).Children(func() {
			heading(c, nui.T("General Bot"))
			ui.Spacer(c)
			link(c, nui.T("Open conversation"), route, p)
			nui.IconBtn(c, "plus", nui.T("Create"), 16).PopoverMenuButton(func(m *ui.Menu) {
				if m.Item(nui.T("New task")).Chosen() {
					p.Go("/new")
				}
				if m.Item(nui.T("New event")).Chosen() {
					p.Go("/schedule?new=1")
				}
			}, nui.MenuLook(c))
		})
		ui.Row(c).Gap(8).Children(func() {
			input := nui.TextBox(c, &st.message, nui.T("Say something, or assign a task…")).Grow(1).MinWidth(0)
			button := nui.Btn(c, nui.T("Send"), "", nui.BtnPrimary, nui.BtnMd).Disabled(st.sending)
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
				p.Go(route)
				return
			}
			sendToBot(p, st, session, route, message)
		})
		proposalCard(c, p, w, st, session, route)
	})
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

func attention(c *ui.Context, p *nui.Page, w *client.Workspace) {
	nui.Card(c).Padding(12).Gap(6).Children(func() {
		ui.Row(c).Gap(7).Children(func() {
			heading(c, nui.T("Needs you"))
			nui.Count(c, len(w.Attention))
		})
		if len(w.Attention) == 0 {
			muted(c, nui.T("All clear"))
			return
		}
		for _, item := range w.Attention {
			route := "/board?attention=1"
			if item.Kind != client.AttentionApproval && item.SessionID != "" {
				route = "/session/" + url.PathEscape(item.SessionID)
			}
			link(c.Key(item.ID), cmp.Or(item.Title, item.Detail, nui.T("Needs you")), route, p)
		}
		link(c, nui.T("Open attention"), "/board?attention=1", p)
	})
}

func today(c *ui.Context, p *nui.Page, w *client.Workspace) {
	now := time.Now()
	day := now.Format(time.DateOnly)
	events := slices.Clone(w.Events)
	slices.SortStableFunc(events, func(a, b client.Event) int { return a.DeadlineAt.Compare(b.DeadlineAt) })
	nui.Card(c).Padding(12).Gap(6).Children(func() {
		heading(c, nui.T("Today"))
		shown := 0
		for _, event := range events {
			deadline := event.DeadlineAt.Local()
			start := event.PlannedStart.Local()
			urgent := event.Status == "at_risk" && deadline.Before(now.Add(24*time.Hour))
			if !urgent && deadline.Format(time.DateOnly) != day && start.Format(time.DateOnly) != day {
				continue
			}
			shown++
			label := event.Title
			if !deadline.IsZero() {
				label += " · " + deadline.Format("15:04")
			}
			link(c.Key(event.ID), label, eventRoute(event.ID), p)
		}
		if shown == 0 {
			muted(c, nui.T("No events today"))
		}
		link(c, nui.T("Open schedule"), "/schedule", p)
	})
}

func eventRoute(id string) string { return "/schedule?event=" + url.QueryEscape(id) }

func heading(c *ui.Context, title string) {
	ui.Text(c, title).FontSize(nui.FSH2).Bold().TextColor(nui.Tok(c).Text)
}

func muted(c *ui.Context, label string) {
	ui.Text(c, label).FontSize(nui.FSSm).TextColor(nui.Tok(c).Text2)
}

func link(c *ui.Context, label, route string, p *nui.Page) {
	if nui.Btn(c, label, "", nui.BtnGhost, nui.BtnSm).MinWidth(0).Tooltip(label).Clicked() {
		p.Go(route)
	}
}
