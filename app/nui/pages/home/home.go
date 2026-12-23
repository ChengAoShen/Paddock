// Package home renders the workspace Overview.
package home

import (
	"cmp"
	"context"
	"github.com/egoist/mygo/ui/markdown"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
	"paddock/app/nui/kit"
)

func init() {
	nui.Register(nui.PageDef{Head: "home", Title: "Overview", View: view})
}

type state struct {
	// comp is the line to the Secretary Bot (the shared compact composer):
	// its Text is the draft.
	comp    nui.MiniComposer
	sending bool
	chat    ui.ListState // the Bot widget's messages
	// md draws what the Bot said as Markdown (tables, lists, code); mdTok
	// is the tokens its theme was made for.
	md       markdown.Options
	mdTok    *nui.Tokens
	proposal *botProposal
	// gallery is the add-widget dialog (sheet on a phone) while open.
	gallery galleryState
}

func view(c *ui.Context, p *nui.Page) {
	w := p.Workspace()
	gs := gridStateOf(p.App)
	ui.Column(c).Gap(14).Children(func() {
		if w == nil {
			nui.Loading(c)
			return
		}
		head(c, p, gs)
		quotaNudge(c.Key("quota-nudge"), p, w.Accounts)
		firstRun(c, p, w)
		widgetGrid(c.Key("grid"), p, w, gs, layoutOf(p.App.Settings(), p.Phone))
		gallery(c.Key("gallery"), p, w)
	})
}

// head is the page's title, Edit, and in edit mode the bar: add a widget,
// reset to the default, done.
func head(c *ui.Context, p *nui.Page, gs *gridState) {
	st := homeState(p.App)
	buttons := func() {
		if !gs.editing {
			// New: the one "＋ New" menu, under this button (0.0.23, E4);
			// a computer's only (a phone's Overview is for a look).
			if !p.Phone {
				if b := nui.Btn(c, nui.T("New"), "plus", nui.BtnDefault, nui.BtnSm); b.Clicked() {
					p.App.OpenNew(nui.NewAt{Anchor: b.Bounds()})
				}
			}
			if nui.Btn(c, nui.T("Edit"), "edit", nui.BtnDefault, nui.BtnSm).Clicked() {
				gs.editing = true
			}
			return
		}
		if !p.Phone {
			// How to move and resize floats from the bar, not a grey line
			// under the title (SPEC §11.3).
			kit.HowItWorks(c, nui.T("Drag to move (widgets of the same size swap) · drag the corner to resize"))
		}
		if nui.Btn(c, nui.T("Add widget"), "plus", nui.BtnDefault, nui.BtnSm).Clicked() {
			st.gallery.open = true
		}
		if nui.Btn(c, nui.T("Reset to default"), "", nui.BtnDefault, nui.BtnSm).Clicked() {
			phone := p.Phone
			p.App.SaveSettings(func(s *nui.Settings) { resetLayout(s, phone) })
		}
		if nui.Btn(c, nui.T("Done"), "", nui.BtnPrimary, nui.BtnSm).Clicked() {
			gs.editing, gs.drag = false, nil
		}
	}
	if p.Phone {
		// The system's bar shows the title (the tab's name): the page does
		// not draw it again. Edit is the bar's button; the editing buttons
		// stay in the page.
		if !gs.editing && p.BarAction(nui.T("Edit"), "edit", func() { gs.editing = true }) {
			nui.PhoneTitle(c, p, nui.T("Overview"))
			return
		}
		ui.Row(c).Wrap().AlignItems(ui.Center).Gap(8).Children(func() {
			nui.PhoneTitle(c, p, nui.T("Overview"))
			ui.Spacer(c)
			buttons()
		})
		return
	}
	nui.PageHead(c, nui.T("Overview"), "", buttons)
}

// homeState is the Overview's state, which its widgets share.
func homeState(a *nui.App) *state {
	return nui.StateOf(a, "home", func() *state { return &state{} })
}

// botRoute is the Secretary Bot's conversation ("" without one: what is
// typed then starts a conversation of its own, newConversation).
func botRoute(w *client.Workspace) (session, route string) {
	session, route = "", ""
	if w != nil && w.Secretary != nil && w.Secretary.Enabled {
		session = w.Secretary.Session
		route = "/session/" + cmp.Or(session, "secretary")
	}
	return session, route
}

// composer is the line to the Secretary Bot at the bottom of its widget:
// what is typed goes to it (or becomes a proposal to confirm, or a new
// task when there is no Bot).
//
// It is the conversation's composer in small (nui.MiniComposer: attach,
// paste, Send, Stop), with New project and New task beside it. d is the
// Bot's conversation when it has one: while it works, Stop shows.
func composer(c *ui.Context, p *nui.Page, w *client.Workspace, st *state, d *client.SessionDetail) {
	session, _ := botRoute(w)
	working := d != nil && (d.Busy || d.Agent.Status == client.StatusRunning)
	send := func() {
		if st.sending {
			return
		}
		message := strings.TrimSpace(st.comp.Text)
		if message == "" && len(st.comp.Ats.List) == 0 {
			return
		}
		if _, hasWS := p.App.Backend().Source().(client.WorkspaceAPI); hasWS && nui.Can(w, "full") && len(st.comp.Ats.List) == 0 {
			if prop := parseBotProposal(message, time.Now()); prop != nil {
				prop.projectID = defaultProposalProject(w, message, prop.kind == proposalRule)
				st.proposal = prop
				return
			}
		}
		if session == "" {
			return // the line shows only while the Bot is on
		}
		sendToBot(p, st, session, message)
	}
	stop := func() {
		p.App.Do(func(ctx context.Context, s client.Source) error { return s.Control(ctx, session, "cancel") },
			func() { p.App.Reload("session:" + session) })
	}
	// The line alone: New is the Overview's own button (0.0.23, E4).
	ui.Box(c).MinWidth(0).Shrink(0).FillWidth().Children(func() {
		st.comp.Draw(c, p, "home-bot-line", nui.T("Say something, or assign a task…"), working, st.sending, send, stop)
	})
}

// sendToBot sends message (with the line's attachments when it is the
// line's draft) to the Bot's conversation and stays on the Overview: the
// reply shows in the widget.
func sendToBot(p *nui.Page, st *state, session, message string) {
	in := client.PromptInput{Text: message}
	if strings.TrimSpace(st.comp.Text) == message {
		for _, at := range st.comp.Ats.List {
			if at.Image() {
				in.Images = append(in.Images, client.ImageInput{Data: at.Data, Mime: at.Mime})
			} else {
				in.Files = append(in.Files, client.FileInput{Name: at.Name, Data: at.Data})
			}
		}
	}
	st.sending = true
	p.App.DoErr(func(ctx context.Context, src client.Source) error {
		return src.Prompt(ctx, session, in)
	}, func(err error) {
		st.sending = false
		if err == nil {
			if strings.TrimSpace(st.comp.Text) == message {
				st.comp.Clear()
			}
			st.chat.ScrollToEnd()
			p.App.Reload("session:" + session)
		}
	})
}

func link(c *ui.Context, label, route string, p *nui.Page) {
	if nui.Btn(c, label, "", nui.BtnGhost, nui.BtnSm).MinWidth(0).AlignSelf(ui.Start).MarginLeft(-10).Tooltip(label).Clicked() {
		p.Go(route)
	}
}
