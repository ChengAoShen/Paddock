package newmenu

import (
	"context"
	"errors"
	"strings"

	"paddock/app/client"
	"paddock/app/nui"
)

// What the menus start: a conversation in a project, an agent under one
// running, drafts. Each calls then on the main thread.

// StartConversation starts one agent of prog (else the default program)
// in the project at dir, with prompt as its first message (empty: it
// waits for the person's); then is given its id.
func StartConversation(a *nui.App, dir, prog, prompt string, then func(id string, err error)) {
	w := a.Workspace()
	m := DefaultMember(w, prog)
	m.Role = client.RoleLead
	in := client.NewTask{ProjectPath: dir, Template: "solo", Members: []client.Member{m}, Prompt: strings.TrimSpace(prompt)}
	var id string
	a.DoErr(func(ctx context.Context, src client.Source) error {
		t, err := src.CreateTask(ctx, in)
		if err == nil && t != nil {
			id = t.Lead
		}
		if err == nil && id == "" {
			// No conversation to open: an error, not a jump to /session/.
			err = errors.New(nui.T("The Hub did not start the agent"))
		}
		return err
	}, func(err error) { then(id, err) })
}

// Projects are the projects a conversation can start in: those with a
// folder, open for new work.
func Projects(w *client.Workspace) []client.Project {
	if w == nil {
		return nil
	}
	var out []client.Project
	for _, p := range w.Projects {
		if p.Path != "" && !p.NoNewWork() {
			out = append(out, p)
		}
	}
	return out
}

// DefaultProject is the folder a conversation starts in with none chosen:
// the first project open for new work.
func DefaultProject(w *client.Workspace) string {
	if ps := Projects(w); len(ps) > 0 {
		return ps[0].Path
	}
	return ""
}

// projectPath is the folder of a project by its id (a draft's project
// too); "" when there is none.
func projectPath(w *client.Workspace, id string) string {
	if w == nil || id == "" {
		return ""
	}
	for _, p := range w.Projects {
		if p.ID == id {
			return p.Path
		}
	}
	for _, p := range client.DraftProjects(w) {
		if p.ID == id {
			return p.Path
		}
	}
	return ""
}

// ParentOf is the agent new ones can work under for id: id itself, else
// (a history, a sub-agent its program runs, one not started yet) the lead
// of its team; false when there is none.
func ParentOf(w *client.Workspace, id string) (client.Agent, bool) {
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

// AddUnder starts m as a teammate under parent, task its first message;
// then is given its id. An answer with no id and no error is an error:
// there is no conversation to open.
func AddUnder(a *nui.App, parent string, m client.Member, task string, then func(id string, err error)) {
	in := client.AddAgentInput{Program: m.Program, Model: m.Model, Mode: m.Mode, Effort: m.Effort,
		Device: m.Device, Name: m.Name, Task: strings.TrimSpace(task), Parent: parent}
	var id string
	a.DoErr(func(ctx context.Context, s client.Source) error {
		err := client.ErrUnsupported
		if ad, ok := s.(client.TeamAPI); ok {
			id, err = ad.AddAgent(ctx, parent, in)
		}
		if err == nil && id == "" {
			err = errors.New(nui.T("The Hub did not start the agent"))
		}
		return err
	}, func(err error) {
		if err == nil {
			a.Reload("session:" + parent)
		}
		then(id, err)
	})
}
