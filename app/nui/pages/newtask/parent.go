package newtask

import (
	"context"
	"strings"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
)

// The page started under a running agent (/new?parent=id): the agents it
// starts join that agent's team, work under it and report to it.

// parentOf is the agent new ones can work under for id: id itself, else
// (a history, a sub-agent its program runs, one not started yet) the lead
// of its team; false when there is none.
func parentOf(w *client.Workspace, id string) (client.Agent, bool) {
	if id == "" || w == nil {
		return client.Agent{}, false
	}
	find := func(id string) (client.Agent, bool) {
		for _, a := range w.Agents {
			if a.ID == id {
				return a, true
			}
		}
		return client.Agent{}, false
	}
	ok := func(a client.Agent) bool {
		return !nui.IsHistory(a) && a.Role != client.RoleSubagent && !a.Planned
	}
	a, found := find(id)
	if !found {
		return client.Agent{}, false
	}
	if ok(a) {
		return a, true
	}
	for _, t := range w.Tasks {
		if t.ID == a.TaskID && t.Lead != "" {
			if l, found := find(t.Lead); found && ok(l) {
				return l, true
			}
		}
	}
	return client.Agent{}, false
}

// underView is the step that stands for the project and the workflow
// while the page starts agents under f.parent.
func underView(c *ui.Context, p *nui.Page, w *client.Workspace, f *form) {
	k := nui.Tok(c)
	name := f.parent
	if a, ok := parentOf(w, f.parent); ok {
		name = nui.RoleName(a)
	}
	nui.SectLabel(c, nui.T("Works under"))
	ui.Text(c, name).FontSize(nui.FSSm).Bold().TextColor(k.Text).SingleLine().MinWidth(0)
	nui.Faint(c, nui.T("It works under {0} and reports to it", name))
}

// startUnder starts the form's agent as a teammate under f.parent, the
// prompt its task, then shows its conversation in the page's place (Back
// does not lead to the filled form, to start it twice); the parent's,
// when the Hub gives no id for it.
func startUnder(p *nui.Page, f *form) {
	if len(f.members) == 0 {
		f.busy = false
		return
	}
	parent, m := f.parent, f.members[0]
	in := client.AddAgentInput{Program: m.Program, Model: m.Model, Mode: m.Mode, Effort: m.Effort,
		Device: m.Device, Task: strings.TrimSpace(f.prompt), Parent: parent}
	app := p.App
	app.Do(func(ctx context.Context, s client.Source) error {
		var id string
		err := client.ErrUnsupported
		if ad, ok := s.(client.TeamAPI); ok {
			id, err = ad.AddAgent(ctx, parent, in)
		}
		app.Update(func() {
			f.busy = false
			if err != nil {
				f.err = nui.ErrText(err)
				return
			}
			app.Reload("session:" + parent)
			if id == "" {
				// Added, but the Hub did not say as whom: its parent's
				// conversation, where the new teammate shows, rather than
				// "/session/", which is no conversation.
				p.Replace("/session/" + parent)
				return
			}
			p.Replace("/session/" + id)
		})
		return nil
	}, nil)
}
