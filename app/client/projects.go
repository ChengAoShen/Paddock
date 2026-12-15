package client

import (
	"context"
	"errors"
	"slices"
)

// Projects are not a list anyone edits: the workspace derives them from
// the conversations and teams that are on the lists. The rule is one: a
// project is listed while it has something to show, a conversation that
// is not archived or deleted, or a team with such a member. What is left
// of one after that (a team whose launch failed or whose conversations
// were purged, a stopped session's folder, the picker's recent folders)
// brings none back. A project whose folder is gone from the disk stays
// only while something in it is at work, marked Gone; nothing new starts
// in it.

// projectRoot is the folder a session's project stands for.
func projectRoot(s AgentdMeta) string {
	if s.Repo != "" {
		return s.Repo
	}
	return checkoutOf(s.Dir)
}

// atWork is a status of an agent that works or waits on the person.
func atWork(st Status) bool {
	return st == StatusRunning || st == StatusWaiting || st == StatusStarting
}

// goneIdle are the sessions of projects whose folder is gone from the
// disk with nothing in them at work: they leave the board and the lists,
// as archived ones do (the Conversations page still has them).
func goneIdle(sessions []AgentdMeta) map[string]bool {
	gone, busy := map[string]bool{}, map[string]bool{}
	for _, s := range sessions {
		r := projectRoot(s)
		gone[r] = gone[r] || s.DirGone
		busy[r] = busy[r] || atWork(mapStatus(s.Status))
	}
	out := map[string]bool{}
	for _, s := range sessions {
		if r := projectRoot(s); gone[r] && !busy[r] {
			out[s.ID] = true
		}
	}
	return out
}

// ListedProjects keeps the projects with at least one agent in them.
func ListedProjects(w *Workspace) []Project {
	in := map[string]bool{}
	task := map[string]string{}
	for _, t := range w.Tasks {
		task[t.ID] = t.ProjectID
	}
	for _, a := range w.Agents {
		in[task[a.TaskID]] = true
	}
	return slices.DeleteFunc(w.Projects, func(p Project) bool { return !in[p.ID] })
}

// ProjectConversations are the conversations of a project on the lists
// (sub-agents its programs run aside: they go with their parent) and how
// many of them are at work.
func ProjectConversations(w *Workspace, projectID string) (ids []string, working int) {
	in := map[string]bool{}
	for _, t := range w.Tasks {
		if t.ProjectID == projectID {
			in[t.ID] = true
		}
	}
	for _, a := range w.Agents {
		if !in[a.TaskID] || a.Planned || (a.Role == RoleSubagent && a.ParentID != "") {
			continue
		}
		ids = append(ids, a.ID)
		if atWork(a.Status) {
			working++
		}
	}
	return ids, working
}

// RemoveProject takes a project off every list, on every device of the
// Hub: what is at work in it is stopped, and its conversations are
// archived (restorable from Conversations). Nothing on the disk is
// touched.
func RemoveProject(ctx context.Context, s Source, projectID string) error {
	cv, ok := s.(WorkspaceAPI)
	if !ok {
		return ErrUnsupported
	}
	w, err := s.Workspace(ctx)
	if err != nil {
		return err
	}
	ids, _ := ProjectConversations(w, projectID)
	var errs []error
	for _, a := range w.Agents {
		if slices.Contains(ids, a.ID) && atWork(a.Status) {
			if err := s.Control(ctx, a.ID, "stop"); err != nil {
				errs = append(errs, err)
			}
		}
	}
	// Archiving a conversation takes what is below it along: only the
	// tops are archived.
	parent := map[string]string{}
	for _, a := range w.Agents {
		parent[a.ID] = a.ParentID
	}
	for _, id := range ids {
		top := true
		for p, i := parent[id], 0; p != "" && i < 32; p, i = parent[p], i+1 {
			top = top && !slices.Contains(ids, p)
		}
		if !top {
			continue
		}
		if err := cv.Archive(ctx, id, true); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

// CheckoutOf is the project folder a session's folder stands for: a
// folder in one of Paddock's worktrees is its repository's.
func CheckoutOf(dir string) string { return checkoutOf(dir) }
