package team

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"paddock/internal/agentd"
	"paddock/internal/store"
	"paddock/internal/worktree"
	"slices"
	"time"
)

// ---- worktrees ----

// MemberWorktree is one member's worktree in the clean action.
type MemberWorktree struct {
	Session string `json:"session"`
	Name    string `json:"name"`
	Path    string `json:"path"`
	Branch  string `json:"branch,omitempty"`
	// Changes are its files with uncommitted changes and Unmerged its
	// commits on none of the bases (Bases: the branches compared with).
	Changes  int      `json:"changes"`
	Unmerged int      `json:"unmerged"`
	Bases    []string `json:"bases,omitempty"`
	// Safe: clean and merged, offered ticked. Blocked says why it cannot
	// be removed at all now: "running" (its agent is at work), "error"
	// (it could not be checked: Error).
	Safe    bool   `json:"safe"`
	Blocked string `json:"blocked,omitempty"`
	Error   string `json:"error,omitempty"`
	// Removed is set in the answer of a clean that removed it.
	Removed bool `json:"removed,omitempty"`
}

// CleanRequest is POST /v1/teams/{id}/worktrees/clean's body.
type CleanRequest struct {
	// DryRun only lists the worktrees and what removing each would lose.
	DryRun bool `json:"dry_run,omitempty"`
	// Remove are the sessions whose worktrees to remove. Not given: the
	// safe ones. One that is not safe is removed only when named here.
	Remove []string `json:"remove,omitempty"`
}

// CleanResult is the clean action's answer.
type CleanResult struct {
	Worktrees []MemberWorktree `json:"worktrees"`
}

// Bases are the branches a member's work is merged into when it is
// finished: the branch of whoever gave it the task, the lead's, and the
// repository's branch it started from.
func (h *Hub) Bases(x store.Session, meta agentd.Meta) (branches, checkpoints []string) {
	add := func(b string) {
		if b != "" && b != meta.Branch && !slices.Contains(branches, b) {
			branches = append(branches, b)
		}
	}
	if x.Parent != "" && x.Parent != x.ID {
		if p, err := h.m.Session(x.Parent); err == nil {
			add(p.Branch)
			add(p.RepoBranch)
		}
		checkpoints = append(checkpoints, x.Parent) // it branched from a snapshot of its parent
	}
	if t, err := h.db.Team(x.Team); err == nil && t.Lead != "" && t.Lead != x.ID {
		if l, err := h.m.Session(t.Lead); err == nil {
			add(l.Branch)
			add(l.RepoBranch)
		}
	}
	add(meta.RepoBranch)
	return branches, checkpoints
}

// InspectWorktree checks a session's worktree on its machine: that it is
// one Paddock made, and what removing it would lose.
func (h *Hub) InspectWorktree(ctx context.Context, x store.Session, meta agentd.Meta) MemberWorktree {
	w := MemberWorktree{Session: x.ID, Name: FirstNonEmpty(x.Name, x.Title, x.ID), Path: meta.Worktree, Branch: meta.Branch}
	branches, cps := h.Bases(x, meta)
	w.Bases = branches
	var in worktree.Inspection
	var err error
	if meta.Node != "" {
		in, err = h.m.InspectWorktree(ctx, x.ID, agentd.InspectWorktreeRequest{Bases: branches, Checkpoints: cps})
	} else if _, err = worktree.Owned(meta.Repo, meta.Worktree, h.m.WorktreeDir()); err == nil {
		in, err = worktree.Inspect(meta.Worktree, branches, cps)
	}
	if err != nil {
		w.Blocked, w.Error = "error", err.Error()
		return w
	}
	w.Branch = FirstNonEmpty(in.Branch, w.Branch)
	w.Changes, w.Unmerged, w.Safe = in.Changes, in.Unmerged, in.Safe()
	switch meta.Status {
	case agentd.StatusRunning, agentd.StatusWaiting, agentd.StatusStarting, agentd.StatusTerminal:
		w.Blocked = "running"
	}
	if w.Blocked != "" {
		w.Safe = false
	}
	return w
}

// memberWorktrees are the team's members (not its lead) with a worktree
// on this machine that still exists, with their sessions.
func (h *Hub) memberWorktrees(team string) ([]store.Session, []agentd.Meta, error) {
	t, err := h.db.Team(team)
	if err != nil {
		return nil, nil, NotFound(fmt.Errorf("no team %s", team))
	}
	all, err := h.db.TeamSessions(team)
	if err != nil {
		return nil, nil, err
	}
	var xs []store.Session
	var metas []agentd.Meta
	for _, x := range all {
		if x.Kind != store.KindAgent || x.ID == t.Lead || x.Role == RoleHistory || x.Status == "handed_off" {
			continue // a handed-off session's worktree is its successor's
		}
		meta, err := h.m.Session(x.ID)
		if err != nil || meta.Node != "" || meta.Worktree == "" || meta.Repo == "" || !worktree.IsRepo(meta.Worktree) {
			continue // another machine's, none, or already gone
		}
		xs, metas = append(xs, x), append(metas, meta)
	}
	return xs, metas, nil
}

// CleanWorktrees lists the team's member worktrees (DryRun) or removes
// those asked for: the safe ones, and the others only when named. Each is
// checked again just before it goes; a running member's never goes.
func (h *Hub) CleanWorktrees(ctx context.Context, team string, req CleanRequest) (CleanResult, error) {
	xs, metas, err := h.memberWorktrees(team)
	if err != nil {
		return CleanResult{}, err
	}
	out := CleanResult{Worktrees: []MemberWorktree{}}
	for i, x := range xs {
		w := h.InspectWorktree(ctx, x, metas[i])
		named := slices.Contains(req.Remove, x.ID)
		if !req.DryRun && w.Blocked == "" && (named || (req.Remove == nil && w.Safe)) {
			if err := h.removeWorktree(ctx, x, metas[i], w); err != nil {
				w.Error = err.Error()
			} else {
				w.Removed = true
				h.TeamEvent(team, "worktree_removed", map[string]string{"session": x.ID, "path": w.Path})
			}
		}
		out.Worktrees = append(out.Worktrees, w)
	}
	return out, nil
}

// removeWorktree removes a checked worktree: an idle member is stopped
// first (its agent works in it). The branch goes too only when nothing on
// it is unmerged, so a removed worktree with commits keeps them.
func (h *Hub) removeWorktree(ctx context.Context, x store.Session, meta agentd.Meta, w MemberWorktree) error {
	if _, err := worktree.Owned(meta.Repo, meta.Worktree, h.m.WorktreeDir()); err != nil {
		return err
	}
	if meta.Status == agentd.StatusIdle {
		if err := h.m.StopIdleSession(ctx, x.ID); err != nil {
			return err
		}
	}
	return worktree.Remove(meta.Repo, meta.Worktree, w.Unmerged == 0)
}

// purgeWorktrees removes the worktrees of conversations being purged
// that are clean and merged; the others are kept and returned (with why).
// All are checked before any is removed (a member is compared with its
// parent's branch, which may be in the same purge).
func (h *Hub) purgeWorktrees(ids []string) []MemberWorktree {
	type item struct {
		meta agentd.Meta
		w    MemberWorktree
	}
	var items []item
	// a worktree a session not purged works in stays (a hand-off's
	// successor carries on in its predecessor's)
	inUse := map[string]bool{}
	if all, err := h.m.Sessions(); err == nil {
		for _, s := range all {
			if s.Worktree != "" && !slices.Contains(ids, s.ID) {
				inUse[s.Worktree] = true
			}
		}
	}
	for _, id := range ids {
		meta, err := h.m.Session(id)
		if err != nil || meta.Node != "" || meta.Worktree == "" || meta.Repo == "" || inUse[meta.Worktree] || !worktree.IsRepo(meta.Worktree) {
			continue
		}
		x, _ := h.db.Session(id)
		x.ID = id
		items = append(items, item{meta, h.InspectWorktree(h.ctx, x, meta)})
	}
	var kept []MemberWorktree
	for _, it := range items {
		w := it.w
		if w.Safe {
			if _, err := worktree.Owned(it.meta.Repo, it.meta.Worktree, h.m.WorktreeDir()); err != nil {
				w.Error = err.Error()
			} else if err := worktree.Remove(it.meta.Repo, it.meta.Worktree, true); err != nil {
				w.Error = err.Error()
			} else {
				continue
			}
		}
		h.log.Info("kept the worktree of a purged conversation", "session", w.Session, "path", w.Path,
			"changes", w.Changes, "unmerged", w.Unmerged, "err", w.Error)
		kept = append(kept, w)
	}
	return kept
}

// reclaimRoutes:
//
//	GET  /v1/reclaim                      ReclaimSettings
//	PUT  /v1/reclaim                      ReclaimSettings: set them
//	POST /v1/teams/{id}/worktrees/clean   CleanRequest → CleanResult
//	POST /v1/teams/{id}/sleep-idle        {dry_run} → {sessions}: put idle members to sleep now
func (h *Hub) reclaimRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /v1/reclaim", func(w http.ResponseWriter, r *http.Request) {
		s := h.ReclaimSettingsNow()
		if s.IdleMinutes == nil {
			n := int(DefaultIdleStop / time.Minute)
			s.IdleMinutes = &n
		}
		cap := s.maxIdleAlive()
		s.MaxIdleAlive = &cap
		am, ac := s.autoMerge(), s.AutoCleanOn()
		s.AutoMerge, s.AutoClean = &am, &ac
		s.Cleanup = s.Cleanup.Resolved()
		Reply(w, s, nil)
	})
	mux.HandleFunc("PUT /v1/reclaim", func(w http.ResponseWriter, r *http.Request) {
		var s ReclaimSettings
		if !Decode(w, r, &s) {
			return
		}
		v, err := h.SetReclaimSettings(s)
		if err == nil {
			ac := v.AutoCleanOn()
			v.AutoClean, v.Cleanup = &ac, v.Cleanup.Resolved()
		}
		Reply(w, v, err)
	})
	mux.HandleFunc("POST /v1/teams/{id}/worktrees/clean", func(w http.ResponseWriter, r *http.Request) {
		var req CleanRequest
		if !Decode(w, r, &req) {
			return
		}
		v, err := h.CleanWorktrees(context.WithoutCancel(r.Context()), r.PathValue("id"), req)
		Reply(w, v, err)
	})
	mux.HandleFunc("POST /v1/teams/{id}/members/{session}/dismiss", func(w http.ResponseWriter, r *http.Request) {
		t, err := h.db.Team(r.PathValue("id"))
		if err != nil {
			Reply(w, nil, NotFound(err))
			return
		}
		id := r.PathValue("session")
		x, err := h.db.Session(id)
		if err != nil || x.Team != t.ID {
			Reply(w, nil, NotFound(fmt.Errorf("no member %s in this team", id)))
			return
		}
		res, err := h.dismiss(context.WithoutCancel(r.Context()), store.Session{ID: t.Lead, Team: t.ID}, id, false)
		if res.IsError {
			err = BadRequest(errors.New(res.Joined()))
		}
		Reply(w, json.RawMessage(res.Joined()), err)
	})
	mux.HandleFunc("POST /v1/teams/{id}/sleep-idle", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			DryRun bool `json:"dry_run"`
		}
		if !Decode(w, r, &req) {
			return
		}
		ids, err := h.SleepIdleNow(context.WithoutCancel(r.Context()), r.PathValue("id"), req.DryRun)
		Reply(w, map[string][]string{"sessions": append([]string{}, ids...)}, err)
	})
	mux.HandleFunc("POST /v1/reclaim/sleep-all", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			DryRun bool `json:"dry_run"`
		}
		if r.Body != nil && r.ContentLength != 0 {
			if !Decode(w, r, &req) {
				return
			}
		}
		ids, err := h.SleepAllIdleNow(context.WithoutCancel(r.Context()), req.DryRun)
		Reply(w, map[string][]string{"sessions": append([]string{}, ids...)}, err)
	})
}
