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

// startUnder starts each agent of the form as a teammate under f.parent,
// with the prompt as its task, then opens the first one.
func startUnder(p *nui.Page, f *form) {
	parent, task := f.parent, strings.TrimSpace(f.prompt)
	var ins []client.AddAgentInput
	for _, m := range f.flat() {
		ins = append(ins, client.AddAgentInput{Program: m.Program, Model: m.Model, Mode: m.Mode, Effort: m.Effort,
			Device: m.Device, Task: task, Parent: parent})
	}
	app := p.App
	app.Do(func(ctx context.Context, s client.Source) error {
		var first string
		var err error
		ad, ok := s.(client.TeamAPI)
		if !ok {
			err = client.ErrUnsupported
		}
		for _, in := range ins {
			if err != nil {
				break
			}
			var id string
			if id, err = ad.AddAgent(ctx, parent, in); first == "" {
				first = id
			}
		}
		app.Update(func() {
			f.busy = false
			if first != "" {
				app.Reload("session:" + parent)
			}
			if err != nil {
				f.err = nui.ErrText(err)
				return
			}
			p.Go("/session/" + first)
		})
		return nil
	}, nil)
}
