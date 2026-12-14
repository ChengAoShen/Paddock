// Package home renders the workspace Overview.
package home

import (
	"cmp"
	"context"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
	"paddock/app/nui/kit"
	"paddock/app/nui/newmenu"
)

func init() {
	nui.Register(nui.PageDef{Head: "home", Title: "Overview", View: view})
}

type state struct {
	message  string
	sending  bool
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
		widgetGrid(c.Key("grid"), p, w, gs, layoutOf(p.App.Settings(), p.Phone))
		gallery(c.Key("gallery"), p, w)
	})
}

// head is the page's title, Edit, and in edit mode the bar: add a widget,
// reset to the default, done.
func head(c *ui.Context, p *nui.Page, gs *gridState) {
	st := homeState(p.App)
	nui.PageHead(c, nui.T("Overview"), "", func() {
		if !gs.editing {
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
	})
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
func composer(c *ui.Context, p *nui.Page, w *client.Workspace, st *state) {
	session, route := botRoute(w)
	ui.Column(c).Gap(8).MinWidth(0).Shrink(0).Children(func() {
		// The line to it follows what it said, not the column's foot: a
		// full-column Bot is taller than the window.
		ui.Row(c).Gap(8).Children(func() {
			input := nui.TextBox(c, &st.message, nui.T("Say something, or assign a task…")).Grow(1).MinWidth(0)
			button := nui.Btn(c, nui.T("Send"), "", nui.BtnPrimary, nui.BtnMd).Disabled(st.sending)
			nui.IconBtn(c, "plus", nui.T("Create"), 16).PopoverMenuButton(func(m *ui.Menu) {
				if m.Item(nui.T("New task")).Chosen() {
					p.App.OpenNew(nui.NewAt{})
				}
				if m.Item(nui.T("New event")).Chosen() {
					p.Go("/plan?new=1")
				}
			}, nui.MenuLook(c))
			if st.sending || (!input.Submitted() && !button.Clicked()) {
				return
			}
			message := strings.TrimSpace(st.message)
			if message == "" {
				if session == "" {
					p.App.OpenNew(nui.NewAt{})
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
				// No Bot to take it: a conversation starts with it as its
				// first message, in the default project and program.
				newConversation(p, w, st, message)
				return
			}
			sendToBot(p, st, session, route, message)
		})
	})
}

// newConversation starts a conversation with message as its first
// message (the "＋ New" menu's New conversation with its defaults) and
// opens it; with no project to start in, the menu opens with it instead.
func newConversation(p *nui.Page, w *client.Workspace, st *state, message string) {
	dir := newmenu.DefaultProject(w)
	if dir == "" || newmenu.DefaultMember(w, "").Program == "" {
		st.message = ""
		p.App.OpenNew(nui.NewAt{Prompt: message})
		return
	}
	st.sending = true
	newmenu.StartConversation(p.App, dir, "", message, func(id string, err error) {
		st.sending = false
		if err != nil {
			return // the App's toast says why; the line keeps what was typed
		}
		st.message = ""
		if id != "" {
			p.Go("/session/" + id)
		}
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

func link(c *ui.Context, label, route string, p *nui.Page) {
	if nui.Btn(c, label, "", nui.BtnGhost, nui.BtnSm).MinWidth(0).AlignSelf(ui.Start).MarginLeft(-10).Tooltip(label).Clicked() {
		p.Go(route)
	}
}
