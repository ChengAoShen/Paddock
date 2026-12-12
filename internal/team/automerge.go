package team

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"time"

	"paddock/internal/agentd"
	"paddock/internal/store"
	"paddock/internal/worktree"
)

// Auto-merge: when a delegated member reports done, its branch is merged
// into the branch of whoever gave it the task (else the lead's), when
//
//   - auto-merge is on (the Hub's setting, ReclaimSettings.AutoMerge, or
//     the team's own, Settings.AutoMerge; both default on);
//   - both work in worktrees Paddock made on this machine, in one
//     repository, and the target's branch is not protected (the
//     repository's default branch, main, master, or the branch of its main
//     checkout: worktree.Protected);
//   - the member's worktree is clean (Paddock never commits for it) and
//     its branch has commits the target lacks;
//   - the target's worktree is clean and the merge has no conflicts.
//
// Anything else leaves both alone: the report tells the target that the
// branch needs merging and why. Nothing is pushed. What happened is kept
// per member (kv automerge/<session>) and shown on the member.

const (
	MergeMerged  = "merged"
	MergeWaiting = "waiting" // needs merging by hand: Reason says why
)

// MergeRecord is what auto-merge did with a member's branch.
type MergeRecord struct {
	State      string    `json:"state"`
	Branch     string    `json:"branch"`
	Into       string    `json:"into"` // the session merged into
	IntoBranch string    `json:"into_branch"`
	Commit     string    `json:"commit,omitempty"`
	Conflicts  []string  `json:"conflicts,omitempty"`
	Reason     string    `json:"reason,omitempty"`
	Time       time.Time `json:"time"`
}

const mergeKey = "automerge/" // + session

// mergeMu serializes merges (two members done at once into one lead).
var mergeMu sync.Mutex

func (h *Hub) mergeRecord(id string) *MergeRecord {
	v, err := h.db.GetKV(mergeKey + id)
	if err != nil {
		return nil
	}
	var r MergeRecord
	if json.Unmarshal([]byte(v), &r) != nil || r.State == "" {
		return nil
	}
	return &r
}

// autoMergeOn says whether a team merges its members' branches.
func (h *Hub) autoMergeOn(team string) bool {
	if s := h.settings(team); s.AutoMerge != nil {
		return *s.AutoMerge
	}
	return h.reclaimSettings().autoMerge()
}

// mergeTarget is the session a member's branch goes into: whoever gave it
// its task when that one has a worktree, else the team's lead.
func (h *Hub) mergeTarget(me store.Session) (store.Session, agentd.Meta, bool) {
	try := func(id string) (store.Session, agentd.Meta, bool) {
		if id == "" || id == me.ID {
			return store.Session{}, agentd.Meta{}, false
		}
		x, err := h.db.Session(id)
		if err != nil || x.Team != me.Team || x.Status == "handed_off" {
			return x, agentd.Meta{}, false
		}
		m, err := h.m.Session(id)
		return x, m, err == nil && m.Worktree != "" && m.Branch != ""
	}
	if me.Origin != "fork" {
		if x, m, ok := try(me.Parent); ok {
			return x, m, true
		}
	}
	if t, err := h.db.Team(me.Team); err == nil {
		return try(t.Lead)
	}
	return store.Session{}, agentd.Meta{}, false
}

// autoMerge merges a member that reported done, as the rules above say.
// It returns the record (nil when there was nothing to do) and the
// session told.
func (h *Hub) autoMerge(me store.Session) (*MergeRecord, string) {
	if me.Team == "" || me.Kind != store.KindAgent || (me.Origin != "delegate" && me.Origin != originDelegateOnce) {
		return nil, ""
	}
	if t, err := h.db.Team(me.Team); err != nil || t.Lead == me.ID || !h.autoMergeOn(me.Team) {
		return nil, ""
	}
	meta, err := h.m.Session(me.ID)
	if err != nil || meta.Branch == "" {
		return nil, ""
	}
	crossNode := meta.Node != ""
	if !crossNode && (meta.Worktree == "" || meta.Repo == "") {
		return nil, ""
	}
	into, im, ok := h.mergeTarget(me)
	if !ok || im.Node != "" || im.Repo == "" {
		return nil, ""
	}
	mergeMu.Lock()
	defer mergeMu.Unlock()
	rec := &MergeRecord{State: MergeWaiting, Branch: meta.Branch, Into: into.ID, IntoBranch: im.Branch, Time: time.Now().UTC()}
	if !crossNode {
		if _, err := worktree.Owned(meta.Repo, meta.Worktree, h.m.WorktreeDir()); err != nil {
			return nil, ""
		}
		if _, err := worktree.Owned(meta.Repo, im.Worktree, h.m.WorktreeDir()); err != nil || im.Repo != meta.Repo {
			return nil, "" // the target works in the person's checkout or another repository: never touched
		}
	} else {
		if _, err := worktree.Owned(im.Repo, im.Worktree, h.m.WorktreeDir()); err != nil {
			return nil, ""
		}
	}
	if worktree.Protected(im.Repo, im.Branch) {
		return nil, ""
	}
	if crossNode {
		if !strings.HasPrefix(meta.Branch, "paddock/") {
			return nil, ""
		}
		if err := worktree.FetchBranch(im.Repo, "origin", meta.Branch); err != nil {
			rec.Reason = fmt.Sprintf("remote branch on %s could not be fetched: %v", meta.Node, err)
		}
	} else {
		switch n, err := worktree.Changes(meta.Worktree); {
		case err != nil:
			rec.Reason = err.Error()
		case n > 0:
			// never committed for it: the target is told what is left
			rec.Reason = fmt.Sprintf("its worktree has %d uncommitted files", n)
		}
	}
	if rec.Reason == "" {
		if n, err := worktree.Ahead(im.Repo, im.Branch, meta.Branch); err != nil || n == 0 {
			if err == nil {
				_ = h.db.DeleteKV(mergeKey + me.ID)
			}
			return nil, "" // nothing to merge
		}
	}
	if rec.Reason == "" {
		msg := fmt.Sprintf("Merge %s's branch %s (by Paddock)", firstNonEmpty(me.Name, me.ID), meta.Branch)
		conflicts, err := worktree.MergeInto(im.Worktree, im.Branch, meta.Branch, msg)
		switch {
		case errors.Is(err, worktree.ErrNotClean):
			rec.Reason = "your worktree has uncommitted changes"
		case err != nil:
			rec.Reason = err.Error()
		case len(conflicts) > 0:
			rec.Conflicts, rec.Reason = conflicts, "conflicts in "+strings.Join(clipList(conflicts, 8), ", ")
		default:
			rec.State = MergeMerged
			rec.Commit = worktree.Head(im.Worktree)
		}
	}
	b, _ := json.Marshal(rec)
	_ = h.db.PutKV(mergeKey+me.ID, string(b))
	h.log.Info("auto-merge", "session", me.ID, "branch", meta.Branch, "into", im.Branch, "state", rec.State, "reason", rec.Reason)
	h.teamEvent(me.Team, "merge", map[string]any{"session": me.ID, "name": me.Name, "into": into.ID, "record": rec})
	return rec, into.ID
}

// mergeNote is the line the target is told.
func (r *MergeRecord) note(name string) string {
	if r.State == MergeMerged {
		return fmt.Sprintf("Paddock merged %s's branch %s into your branch %s.", name, r.Branch, r.IntoBranch)
	}
	return fmt.Sprintf("%s's branch %s needs merging into %s (%s): merge it yourself.", name, r.Branch, r.IntoBranch, r.Reason)
}

func clipList(xs []string, n int) []string {
	if len(xs) <= n {
		return xs
	}
	return append(append([]string{}, xs[:n]...), fmt.Sprintf("%d more", len(xs)-n))
}

// autoMergeRoutes:
//
//	PUT /v1/teams/{id}/auto-merge   {on: bool|null}: the team's own setting (null: the Hub's)
func (h *Hub) autoMergeRoutes(mux *http.ServeMux) {
	mux.HandleFunc("PUT /v1/teams/{id}/auto-merge", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			On *bool `json:"on"`
		}
		if !decode(w, r, &req) {
			return
		}
		id := r.PathValue("id")
		if _, err := h.db.Team(id); err != nil {
			reply(w, nil, notFound(err))
			return
		}
		err := h.updateSettings(id, func(m map[string]json.RawMessage) {
			if req.On == nil {
				delete(m, "auto_merge")
			} else {
				m["auto_merge"], _ = json.Marshal(*req.On)
			}
		})
		reply(w, map[string]bool{"on": h.autoMergeOn(id)}, err)
	})
}
