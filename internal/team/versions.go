package team

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"strings"
	"time"

	"paddock/internal/agentd"
	"paddock/internal/store"
	"paddock/internal/worktree"
)

// One task, several agents (the versions template, as Orca dispatches a
// prompt to several agents): each version works in its own worktree on
// its own branch, made from the same snapshot of the lead. The person
// compares them side by side and keeps one: its branch is merged into the
// lead's, and the other versions' folders are archived (their branches
// and conversations stay, so nothing is lost and any can be opened again).
//
//	GET  /v1/teams/{id}/versions        VersionsState
//	POST /v1/teams/{id}/versions/keep   {session} → KeepResult

// Version is one version of a versions team.
type Version struct {
	Session string `json:"session"`
	Name    string `json:"name"`
	Agent   string `json:"agent,omitempty"`
	Model   string `json:"model,omitempty"`
	Branch  string `json:"branch,omitempty"`
	// Exists: its folder is there (false: archived).
	Exists bool   `json:"exists"`
	Status string `json:"status,omitempty"` // its agent's
	// ReportStatus and Summary are its last report.
	ReportStatus string `json:"report_status,omitempty"`
	Summary      string `json:"summary,omitempty"`
	// Ahead counts its commits the lead's branch has not; Changes its
	// uncommitted files; Files what its branch changes.
	Ahead   int                   `json:"ahead"`
	Changes int                   `json:"changes"`
	Files   []worktree.FileChange `json:"files,omitempty"`
	Kept    bool                  `json:"kept,omitempty"`
	Error   string                `json:"error,omitempty"`
}

// VersionsState is a versions team's versions, compared with the lead's
// branch (what keeping one merges into).
type VersionsState struct {
	Team       string    `json:"team"`
	Lead       string    `json:"lead"`
	LeadBranch string    `json:"lead_branch,omitempty"`
	Kept       string    `json:"kept,omitempty"` // the session kept, once one is
	Versions   []Version `json:"versions"`
}

// KeepResult is what keeping a version did.
type KeepResult struct {
	Kept   string `json:"kept"`
	Merged bool   `json:"merged"` // false when it had nothing the lead lacked
	Commit string `json:"commit,omitempty"`
	// Archived are the other versions whose folders went; Left those
	// archiving refused, with why (their work is kept).
	Archived []string          `json:"archived"`
	Left     map[string]string `json:"left,omitempty"`
}

const (
	keptKey     = "versions/kept/" // + team
	maxVerFiles = 200
)

// versionsTeam is a versions team, its lead's row and meta.
func (h *Hub) versionsTeam(id string) (store.Team, store.Session, agentd.Meta, error) {
	t, err := h.db.Team(id)
	if err != nil {
		return t, store.Session{}, agentd.Meta{}, notFound(err)
	}
	if t.Template != TemplateVersions {
		return t, store.Session{}, agentd.Meta{}, badRequest(errors.New("this team is not one of versions"))
	}
	lead, err := h.db.Session(t.Lead)
	if err != nil {
		return t, lead, agentd.Meta{}, notFound(err)
	}
	lm, err := h.m.Session(t.Lead)
	if err != nil {
		return t, lead, lm, notFound(err)
	}
	return t, lead, lm, nil
}

// versionMembers are the team's versions, in the order they were made.
func (h *Hub) versionMembers(team string) []store.Session {
	ms, _ := h.members(team)
	var out []store.Session
	for _, x := range ms {
		if x.Origin == "versions" {
			out = append(out, x)
		}
	}
	return out
}

// Versions compares a versions team's versions with its lead's branch.
func (h *Hub) Versions(ctx context.Context, team string) (VersionsState, error) {
	t, _, lm, err := h.versionsTeam(team)
	if err != nil {
		return VersionsState{}, err
	}
	kept, _ := h.db.GetKV(keptKey + t.ID)
	st := VersionsState{Team: t.ID, Lead: t.Lead, LeadBranch: lm.Branch, Kept: kept, Versions: []Version{}}
	for _, x := range h.versionMembers(t.ID) {
		v := Version{Session: x.ID, Name: firstNonEmpty(x.Name, x.ID), Agent: x.Agent, Model: x.Model,
			ReportStatus: x.ReportStatus, Summary: x.ReportSummary, Kept: x.ID == kept}
		meta, err := h.m.Session(x.ID)
		if err != nil {
			v.Error = err.Error()
			st.Versions = append(st.Versions, v)
			continue
		}
		v.Branch, v.Status, v.Model = meta.Branch, meta.Status, firstNonEmpty(meta.Model, v.Model)
		switch {
		case meta.Node != "":
			v.Error = "its worktree is on " + meta.Node
		case meta.Worktree == "" || meta.Branch == "":
			v.Error = "it has no worktree of its own"
		default:
			if _, err := os.Stat(meta.Worktree); err == nil {
				v.Exists = true
				v.Changes, _ = worktree.Changes(meta.Worktree)
			}
			if lm.Branch != "" && worktree.BranchExists(meta.Repo, meta.Branch) {
				files, ahead, err := worktree.Compare(meta.Repo, lm.Branch, meta.Branch)
				if err != nil {
					v.Error = err.Error()
				}
				if len(files) > maxVerFiles {
					files = files[:maxVerFiles]
				}
				v.Files, v.Ahead = files, ahead
			}
		}
		st.Versions = append(st.Versions, v)
	}
	return st, nil
}

// busy says whether an agent is at work now.
func busy(m agentd.Meta) bool {
	switch m.Status {
	case agentd.StatusRunning, agentd.StatusWaiting, agentd.StatusStarting, agentd.StatusTerminal:
		return true
	}
	return false
}

// KeepVersion keeps one version of a versions team: what it left
// uncommitted is committed on its own branch, its branch is merged into
// the lead's, and the other versions' folders are archived. Nothing is
// merged while the lead or the version is at work, while the lead's
// worktree has uncommitted changes, or when the merge would conflict
// (409, nothing changed).
func (h *Hub) KeepVersion(ctx context.Context, team, session string) (KeepResult, error) {
	t, _, lm, err := h.versionsTeam(team)
	if err != nil {
		return KeepResult{}, err
	}
	vs := h.versionMembers(t.ID)
	var chosen *store.Session
	for i := range vs {
		if vs[i].ID == session {
			chosen = &vs[i]
		}
	}
	if chosen == nil {
		return KeepResult{}, badRequest(fmt.Errorf("%s is not a version of this team", session))
	}
	cm, err := h.m.Session(session)
	if err != nil {
		return KeepResult{}, notFound(err)
	}
	switch {
	case lm.Node != "" || cm.Node != "":
		return KeepResult{}, badRequest(errors.New("a version on another machine cannot be kept from here"))
	case lm.Worktree == "" || lm.Branch == "":
		return KeepResult{}, conflict(errors.New("the lead has no worktree of its own to merge into"))
	case cm.Worktree == "" || cm.Branch == "":
		return KeepResult{}, conflict(errors.New("this version has no worktree of its own"))
	case busy(lm):
		return KeepResult{}, conflict(errors.New("the lead is at work: stop it first"))
	case busy(cm):
		return KeepResult{}, conflict(errors.New("this version is still at work: stop it first"))
	}
	if _, err := worktree.Owned(lm.Repo, lm.Worktree, h.m.WorktreeDir()); err != nil || lm.Repo != cm.Repo {
		return KeepResult{}, conflict(errors.New("the lead works outside Paddock's worktrees: merge it yourself"))
	}
	if worktree.Protected(lm.Repo, lm.Branch) {
		return KeepResult{}, conflict(fmt.Errorf("%s is a protected branch: Paddock never merges into it", lm.Branch))
	}
	mergeMu.Lock()
	res := KeepResult{Kept: session, Archived: []string{}}
	name := firstNonEmpty(chosen.Name, chosen.ID)
	// Refuse before anything is touched: the version's work is committed
	// only once the lead can take the merge.
	if _, err := os.Stat(lm.Worktree); err != nil {
		mergeMu.Unlock()
		return res, conflict(errors.New("the lead's worktree is archived: open the lead first"))
	}
	if n, err := worktree.Changes(lm.Worktree); err != nil || n > 0 {
		mergeMu.Unlock()
		return res, conflict(errors.New("the lead's worktree has uncommitted changes: commit or discard them first"))
	}
	if _, err := os.Stat(cm.Worktree); err == nil {
		if _, err := worktree.CommitAll(cm.Worktree, fmt.Sprintf("%s's version (kept by Paddock)", name)); err != nil {
			mergeMu.Unlock()
			return res, err
		}
	}
	ahead, err := worktree.Ahead(lm.Repo, lm.Branch, cm.Branch)
	if err != nil {
		mergeMu.Unlock()
		return res, err
	}
	if ahead > 0 {
		msg := fmt.Sprintf("Keep %s's version: merge %s (by Paddock)", name, cm.Branch)
		conflicts, err := worktree.MergeInto(lm.Worktree, lm.Branch, cm.Branch, msg)
		switch {
		case errors.Is(err, worktree.ErrNotClean):
			mergeMu.Unlock()
			return res, conflict(errors.New("the lead's worktree has uncommitted changes: commit or discard them first"))
		case err != nil:
			mergeMu.Unlock()
			return res, err
		case len(conflicts) > 0:
			mergeMu.Unlock()
			return res, conflict(fmt.Errorf("merging it would conflict in %s: nothing was changed", strings.Join(clipList(conflicts, 8), ", ")))
		}
		res.Merged, res.Commit = true, worktree.Head(lm.Worktree)
	}
	rec := MergeRecord{State: MergeMerged, Branch: cm.Branch, Into: t.Lead, IntoBranch: lm.Branch, Commit: res.Commit, Time: time.Now().UTC()}
	if b, err := json.Marshal(rec); err == nil {
		_ = h.db.PutKV(mergeKey+session, string(b))
	}
	_ = h.db.PutKV(keptKey+t.ID, session)
	mergeMu.Unlock()

	for _, x := range vs {
		if x.ID == session {
			continue
		}
		m, err := h.m.Session(x.ID)
		if err != nil || m.Worktree == "" || m.Node != "" {
			continue
		}
		if _, err := os.Stat(m.Worktree); err != nil {
			continue // archived already
		}
		if _, err := h.ArchiveWorktree(ctx, x.ID, false); err != nil {
			if res.Left == nil {
				res.Left = map[string]string{}
			}
			res.Left[x.ID] = err.Error()
			continue
		}
		res.Archived = append(res.Archived, x.ID)
	}
	h.log.Info("kept a version", "team", t.ID, "session", session, "branch", cm.Branch, "into", lm.Branch, "merged", res.Merged, "archived", len(res.Archived))
	h.teamEvent(t.ID, "version_kept", map[string]any{"session": session, "name": name, "branch": cm.Branch, "into": lm.Branch, "result": res})
	return res, nil
}

func (h *Hub) versionsRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /v1/teams/{id}/versions", func(w http.ResponseWriter, r *http.Request) {
		v, err := h.Versions(r.Context(), r.PathValue("id"))
		reply(w, v, err)
	})
	mux.HandleFunc("POST /v1/teams/{id}/versions/keep", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Session string `json:"session"`
		}
		if !decode(w, r, &req) {
			return
		}
		v, err := h.KeepVersion(context.WithoutCancel(r.Context()), r.PathValue("id"), req.Session)
		reply(w, v, err)
	})
}
