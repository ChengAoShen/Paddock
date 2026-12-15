package team

import (
	"encoding/json"
	"fmt"
	"net/http"
	"sync"
	"time"

	"paddock/internal/agentd"
	"paddock/internal/store"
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

func (h *Hub) MergeRecordOf(id string) *MergeRecord {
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
	if s := h.Settings(team); s.AutoMerge != nil {
		return *s.AutoMerge
	}
	return h.ReclaimSettingsNow().autoMerge()
}

// mergeTarget is the session a member's branch goes into: whoever gave it
// its task when that one has a worktree, else the team's lead.
func (h *Hub) mergeTarget(me store.Session) (store.Session, agentd.Meta, bool) {
	try := func(id string) (store.Session, agentd.Meta, bool) {
		if id == "" || id == me.ID {
			return store.Session{}, agentd.Meta{}, false
		}
		x, err := h.db.Session(h.Current(id))
		if err != nil || x.ID == me.ID || x.Team != me.Team || x.Status == "handed_off" {
			return x, agentd.Meta{}, false
		}
		m, err := h.m.Session(x.ID)
		return x, m, err == nil && m.Worktree != "" && m.Branch != ""
	}
	if me.Origin != "fork" {
		if x, m, ok := try(h.Above(me)); ok {
			return x, m, true
		}
	}
	if t, err := h.db.Team(me.Team); err == nil {
		return try(t.Lead)
	}
	return store.Session{}, agentd.Meta{}, false
}

// AutoMerge merges a member that reported done, as the rules above say.
// It returns the record (nil when there was nothing to do) and the
// session told.
func (h *Hub) AutoMerge(me store.Session) (*MergeRecord, string) {
	if me.Team == "" || me.Kind != store.KindAgent || (me.Origin != "delegate" && me.Origin != originDelegateOnce) {
		return nil, ""
	}
	if t, err := h.db.Team(me.Team); err != nil || t.Lead == me.ID || !h.autoMergeOn(me.Team) {
		return nil, ""
	}
	meta, err := h.m.Session(me.ID)
	if err != nil {
		return nil, ""
	}
	into, im, ok := h.mergeTarget(me)
	if !ok {
		return nil, ""
	}
	rec, err := h.mergeInto(mergeReq{From: me, FromMeta: meta, Into: into, IntoMeta: im,
		Msg: fmt.Sprintf("Merge %s's branch %s (by Paddock)", FirstNonEmpty(me.Name, me.ID), meta.Branch)})
	if err != nil || rec == nil {
		return nil, ""
	}
	h.TeamEvent(me.Team, "merge", map[string]any{"session": me.ID, "name": me.Name, "into": into.ID, "record": rec})
	return rec, into.ID
}

// mergeNote is the line the target is told.
func (r *MergeRecord) note(name string) string {
	if r.State == MergeMerged {
		return fmt.Sprintf("Paddock merged %s's branch %s into your branch %s.", name, r.Branch, r.IntoBranch)
	}
	return fmt.Sprintf("%s's branch %s needs merging into %s (%s): Paddock merges it once that is fixed; resolve it yourself only if the person or the agent you work under asks you to.", name, r.Branch, r.IntoBranch, r.Reason)
}

func ClipList(xs []string, n int) []string {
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
		if !Decode(w, r, &req) {
			return
		}
		id := r.PathValue("id")
		if _, err := h.db.Team(id); err != nil {
			Reply(w, nil, NotFound(err))
			return
		}
		err := h.UpdateSettings(id, func(m map[string]json.RawMessage) {
			if req.On == nil {
				delete(m, "auto_merge")
			} else {
				m["auto_merge"], _ = json.Marshal(*req.On)
			}
		})
		Reply(w, map[string]bool{"on": h.autoMergeOn(id)}, err)
	})
}
