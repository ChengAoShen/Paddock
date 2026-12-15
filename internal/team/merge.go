package team

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	"paddock/internal/agentd"
	"paddock/internal/store"
	"paddock/internal/worktree"
)

// mergeInto is the team layer's one merge of a member's branch into
// another's: auto-merge on a done report (automerge.go), keeping a version
// (versions.go) and the merge op (ops.go Merge) all call it. Agents never
// merge by hand; one is asked only to resolve what this could not merge
// (conflicts, uncommitted work).
//
// It touches only Paddock's own worktrees on this machine, of one
// repository, never a protected branch (worktree.Protected); a branch of
// another machine is fetched from origin when it is a paddock/ branch.
type mergeReq struct {
	From     store.Session
	FromMeta agentd.Meta
	Into     store.Session
	IntoMeta agentd.Meta
	Msg      string
	// Commit commits what From left uncommitted on its own branch first:
	// the person chose its work (a kept version, the merge op). Without
	// it, uncommitted work leaves the merge waiting (Paddock never commits
	// for an agent on its own).
	Commit bool
	// Strict refuses (an error, nothing recorded) where the merge would
	// otherwise wait: the target's worktree is dirty or gone, or the merge
	// conflicts. The person asked for this merge and is answered now.
	Strict bool
}

// errNoMerge: Paddock does not merge these at all (another repository,
// the person's checkout, a protected branch...). Nothing was touched.
type errNoMerge struct{ why string }

func (e errNoMerge) Error() string { return e.why }

// mergeInto merges r.From's branch into r.Into's. It returns the record
// kept for From (nil: nothing to merge) or an errNoMerge (or, Strict, a
// Conflict) when nothing was done.
func (h *Hub) mergeInto(r mergeReq) (*MergeRecord, error) {
	fm, im := r.FromMeta, r.IntoMeta
	crossNode := fm.Node != ""
	switch {
	case fm.Branch == "":
		return nil, errNoMerge{"it has no branch of its own"}
	case im.Node != "" || im.Repo == "" || im.Worktree == "" || im.Branch == "":
		return nil, errNoMerge{"the target has no worktree of its own here"}
	case !crossNode && (fm.Worktree == "" || fm.Repo == ""):
		return nil, errNoMerge{"it has no worktree of its own"}
	case crossNode && !strings.HasPrefix(fm.Branch, "paddock/"):
		return nil, errNoMerge{"its branch on " + fm.Node + " is not Paddock's"}
	}
	if !crossNode {
		if _, err := worktree.Owned(fm.Repo, fm.Worktree, h.m.WorktreeDir()); err != nil {
			return nil, errNoMerge{"it works outside Paddock's worktrees"}
		}
		if im.Repo != fm.Repo {
			return nil, errNoMerge{"the target works in another repository"}
		}
	}
	if _, err := worktree.Owned(im.Repo, im.Worktree, h.m.WorktreeDir()); err != nil {
		return nil, errNoMerge{"the target works outside Paddock's worktrees"}
	}
	if worktree.Protected(im.Repo, im.Branch) {
		return nil, errNoMerge{im.Branch + " is a protected branch: Paddock never merges into it"}
	}
	mergeMu.Lock()
	defer mergeMu.Unlock()
	rec := &MergeRecord{State: MergeWaiting, Branch: fm.Branch, Into: r.Into.ID, IntoBranch: im.Branch, Time: time.Now().UTC()}
	if r.Strict {
		// Refuse before anything is touched: From's work is committed only
		// once the target can take the merge.
		if _, err := os.Stat(im.Worktree); err != nil {
			return nil, Conflict(errors.New("the worktree it merges into is archived: open its agent first"))
		}
		if n, err := worktree.Changes(im.Worktree); err != nil || n > 0 {
			return nil, Conflict(errors.New("the worktree it merges into has uncommitted changes: commit or discard them first"))
		}
	}
	switch {
	case crossNode:
		if err := worktree.FetchBranch(im.Repo, "origin", fm.Branch); err != nil {
			rec.Reason = fmt.Sprintf("remote branch on %s could not be fetched: %v", fm.Node, err)
		}
	case r.Commit:
		if _, err := os.Stat(fm.Worktree); err == nil {
			if _, err := worktree.CommitAll(fm.Worktree, fmt.Sprintf("%s's work (kept by Paddock)", FirstNonEmpty(r.From.Name, r.From.ID))); err != nil {
				return nil, err
			}
		}
	default:
		switch n, err := worktree.Changes(fm.Worktree); {
		case err != nil:
			rec.Reason = err.Error()
		case n > 0:
			rec.Reason = fmt.Sprintf("its worktree has %d uncommitted files", n)
		}
	}
	if rec.Reason == "" {
		n, err := worktree.Ahead(im.Repo, im.Branch, fm.Branch)
		if err != nil && r.Strict {
			return nil, err
		}
		if err != nil || n == 0 {
			if err == nil && !r.Strict {
				_ = h.db.DeleteKV(mergeKey + r.From.ID)
			}
			return nil, nil // nothing to merge
		}
		conflicts, err := worktree.MergeInto(im.Worktree, im.Branch, fm.Branch, r.Msg)
		switch {
		case errors.Is(err, worktree.ErrNotClean):
			rec.Reason = "your worktree has uncommitted changes"
		case err != nil:
			rec.Reason = err.Error()
		case len(conflicts) > 0:
			rec.Conflicts, rec.Reason = conflicts, "conflicts in "+strings.Join(ClipList(conflicts, 8), ", ")
		default:
			rec.State = MergeMerged
			rec.Commit = worktree.Head(im.Worktree)
		}
	}
	if r.Strict && rec.State != MergeMerged {
		if len(rec.Conflicts) > 0 {
			return nil, Conflict(fmt.Errorf("merging it would conflict in %s: nothing was changed", strings.Join(ClipList(rec.Conflicts, 8), ", ")))
		}
		return nil, Conflict(errors.New(rec.Reason))
	}
	b, _ := json.Marshal(rec)
	_ = h.db.PutKV(mergeKey+r.From.ID, string(b))
	h.log.Info("merge", "session", r.From.ID, "branch", fm.Branch, "into", im.Branch, "state", rec.State, "reason", rec.Reason)
	return rec, nil
}
