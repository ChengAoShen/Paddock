package nui

import (
	"slices"

	"paddock/app/client"
)

// TeamTree is a task as a phone lists it: its lead and its other members.
type TeamTree struct {
	Task    client.Task
	Lead    client.Agent
	Members []client.Agent
}

// ProjectTree is a project and its tasks, newest first.
type ProjectTree struct {
	ID, Name string
	Teams    []TeamTree
	Mark     string // the folder is gone or away (ProjectMark)
}

// ProjectTrees groups the workspace's live conversations by project and
// task, as the computer's sidebar does (SPEC §9): a task's members leave
// out a program's sub-agents and hand-off history. Projects keep the
// workspace's order; a task with no project goes under "Other".
func ProjectTrees(w *client.Workspace) []ProjectTree {
	if w == nil {
		return nil
	}
	byTask := map[string][]client.Agent{}
	for _, a := range w.Agents {
		if a.TaskID == "" || IsHistory(a) || InProgram(a) || a.Role == client.RoleSecretary {
			continue
		}
		byTask[a.TaskID] = append(byTask[a.TaskID], a)
	}
	var out []ProjectTree
	index := map[string]int{}
	add := func(id, name string) int {
		i, ok := index[id]
		if !ok {
			i = len(out)
			index[id] = i
			out = append(out, ProjectTree{ID: id, Name: name})
		}
		return i
	}
	for _, pr := range w.Projects {
		out[add(pr.ID, pr.Name)].Mark = ProjectMark(pr)
	}
	for _, t := range SortTasks(w) {
		agents := byTask[t.ID]
		if len(agents) == 0 {
			continue
		}
		lead := max(0, slices.IndexFunc(agents, func(a client.Agent) bool { return a.ID == t.Lead }))
		i, ok := index[t.ProjectID]
		if !ok {
			i = add("", T("Other"))
		}
		out[i].Teams = append(out[i].Teams, TeamTree{Task: t, Lead: agents[lead], Members: slices.Delete(slices.Clone(agents), lead, lead+1)})
	}
	return slices.DeleteFunc(out, func(p ProjectTree) bool { return len(p.Teams) == 0 })
}
