package checkout

import (
	"context"
	"net/http"
	"os"
	"paddock/internal/team"
	"slices"
	"strings"
	"time"

	"paddock/internal/agentd"
	"paddock/internal/store"
	"paddock/internal/worktree"
)

// A project's worktrees (the project sheet's 工作目录, as Orca lists a
// repository's workspaces): every worktree Paddock made for a conversation
// of the project, archived ones too, and Claude Code's own in
// .claude/worktrees. The actions are the existing ones (archive, delete,
// pin: wtlife.go).
//
//	GET /v1/projects/{id}/worktrees   ProjectWorktrees

// Worktree states.
const (
	WTRunning  = "running"  // its agent is up
	WTAsleep   = "asleep"   // its agent stopped, the folder is there
	WTArchived = "archived" // the folder went, the branch stays
	WTGone     = "gone"     // folder and branch went
	WTIdle     = "idle"     // a Claude Code worktree: nobody works in it
	WTBusy     = "busy"     // a Claude Code worktree a process works in
)

// ProjectWorktree is one worktree of a project.
type ProjectWorktree struct {
	// Session is the conversation it belongs to ("" for Claude Code's).
	Session string `json:"session,omitempty"`
	Name    string `json:"name"`
	Kind    string `json:"kind"` // paddock | claude
	Path    string `json:"path"`
	Branch  string `json:"branch,omitempty"`
	Base    string `json:"base,omitempty"` // what ahead/behind count against
	State   string `json:"state"`
	Exists  bool   `json:"exists"`
	Pinned  bool   `json:"pinned"`
	Locked  bool   `json:"locked,omitempty"`
	Ahead   int    `json:"ahead"`
	Behind  int    `json:"behind"`
	Changes int    `json:"changes"`
	// LastActive is the conversation's last change or the HEAD commit's.
	LastActive time.Time `json:"last_active,omitzero"`
	Error      string    `json:"error,omitempty"`
}

// ProjectWorktrees is GET /v1/projects/{id}/worktrees.
type ProjectWorktrees struct {
	Project   string            `json:"project"`
	Repo      string            `json:"repo"`
	Worktrees []ProjectWorktree `json:"worktrees"`
}

// worktreeState is the state word of a session's worktree.
func worktreeStateWord(exists, branch bool, meta agentd.Meta) string {
	switch {
	case !exists && branch:
		return WTArchived
	case !exists:
		return WTGone
	case !team.Exited(meta):
		return WTRunning
	}
	return WTAsleep
}

// ProjectWorktreesOf lists a project's worktrees: running first, then
// asleep, then archived; the newest first within each.
func (svc *Svc) ProjectWorktreesOf(ctx context.Context, id string) (ProjectWorktrees, error) {
	h := svc.h
	p, err := h.Store().Project(id)
	if err != nil {
		return ProjectWorktrees{}, team.NotFound(err)
	}
	out := ProjectWorktrees{Project: p.ID, Repo: p.Repo, Worktrees: []ProjectWorktree{}}
	if p.Repo == "" || !worktree.IsRepo(p.Repo) {
		return out, nil
	}
	main := realDir(p.Repo)
	if l, err := worktree.List(p.Repo); err == nil && len(l) > 0 {
		main = realDir(l[0].Path)
	}
	ms, err := h.Manager().Sessions()
	if err != nil {
		return out, err
	}
	all, _ := h.Store().AllSessions()
	rows := map[string]store.Session{}
	for _, x := range all {
		rows[x.ID] = x
	}
	seen := map[string]bool{}
	for _, m := range ms {
		if m.Node != "" || m.Worktree == "" || m.Repo == "" || seen[realDir(m.Worktree)] {
			continue
		}
		if realDir(m.Repo) != main && realDir(m.Checkout) != main {
			continue
		}
		x, ok := rows[m.ID]
		if ok && (x.Status == "handed_off" || x.Role == team.RoleHistory || x.Kind != "" && x.Kind != store.KindAgent) {
			continue
		}
		if !ok {
			x = store.Session{ID: m.ID, Title: m.Title}
		}
		seen[realDir(m.Worktree)] = true
		w := ProjectWorktree{Session: m.ID, Name: team.FirstNonEmpty(x.Name, x.Title, m.Title, m.ID), Kind: "paddock", Path: m.Worktree,
			Branch: m.Branch, Pinned: svc.pinned(m.ID, m.Worktree), LastActive: svc.lastActive(x, m)}
		if _, err := os.Stat(m.Worktree); err == nil {
			w.Exists = true
			if b := worktree.CurrentBranch(m.Worktree); b != "" {
				w.Branch = b
			}
			if n, err := worktree.Changes(m.Worktree); err == nil {
				w.Changes = n
			} else {
				w.Error = err.Error()
			}
		}
		branch := worktree.BranchExists(m.Repo, w.Branch)
		w.State = worktreeStateWord(w.Exists, branch, m)
		if branch {
			w.Base = svc.compareBase(x, m)
			w.Ahead, w.Behind, _ = worktree.AheadBehind(m.Repo, w.Base, w.Branch)
		}
		out.Worktrees = append(out.Worktrees, w)
	}
	if list, err := worktree.ClaudeWorktrees(p.Repo); err == nil {
		base := team.FirstNonEmpty(worktree.CurrentBranch(main), worktree.DefaultBranch(main))
		for _, wt := range list {
			if seen[realDir(wt.Path)] {
				continue
			}
			w := ProjectWorktree{Name: team.FirstNonEmpty(strings.TrimPrefix(wt.Branch, worktree.ClaudeBranch), wt.Path), Kind: "claude",
				Path: wt.Path, Branch: wt.Branch, Base: base, Exists: true, State: WTIdle, Locked: wt.Locked,
				Pinned: svc.pinned("", wt.Path), LastActive: worktree.HeadTime(wt.Path)}
			if pids, err := worktree.ProcessesIn(wt.Path); err == nil && len(pids) > 0 {
				w.State = WTBusy
			}
			if n, err := worktree.Changes(wt.Path); err == nil {
				w.Changes = n
			} else {
				w.Error = err.Error()
			}
			w.Ahead, w.Behind, _ = worktree.AheadBehind(main, base, wt.Branch)
			out.Worktrees = append(out.Worktrees, w)
		}
	}
	rank := map[string]int{WTRunning: 0, WTBusy: 0, WTAsleep: 1, WTIdle: 1, WTArchived: 2, WTGone: 3}
	slices.SortStableFunc(out.Worktrees, func(a, b ProjectWorktree) int {
		if d := rank[a.State] - rank[b.State]; d != 0 {
			return d
		}
		return b.LastActive.Compare(a.LastActive)
	})
	return out, nil
}

// compareBase is the branch a session's ahead/behind count against: its
// lead's or parent's branch, else the branch the project was on.
func (svc *Svc) compareBase(x store.Session, m agentd.Meta) string {
	h := svc.h
	bases, _ := h.Bases(x, m)
	for _, b := range bases {
		if worktree.BranchExists(m.Repo, b) {
			return b
		}
	}
	top := m.Repo
	if l, err := worktree.List(m.Repo); err == nil && len(l) > 0 {
		top = l[0].Path
	}
	return worktree.DefaultBranch(top)
}

// ProjectSetupState is GET /v1/projects/{id}/setup: the command and its
// last run in a new worktree.
type ProjectSetupState struct {
	ProjectSetup
	Last *agentd.SetupRun `json:"last,omitempty"`
}

func (svc *Svc) projectSetupState(id string) (ProjectSetupState, error) {
	h := svc.h
	p, err := h.Store().Project(id)
	if err != nil {
		return ProjectSetupState{}, team.NotFound(err)
	}
	st := ProjectSetupState{ProjectSetup: svc.projectSetup(id)}
	if p.Repo != "" {
		if r, ok := h.Manager().LastSetup(p.Repo); ok {
			st.Last = &r
		}
	}
	return st, nil
}

func (svc *Svc) projectWorktreeRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /v1/projects/{id}/worktrees", func(w http.ResponseWriter, r *http.Request) {
		v, err := svc.ProjectWorktreesOf(r.Context(), r.PathValue("id"))
		team.Reply(w, v, err)
	})
}
