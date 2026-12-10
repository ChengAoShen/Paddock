package store

import (
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"time"
)

// Draft agents: nodes the person put on the board's Graph that are not
// started yet (internal/team drafts.go). A draft is no session: no
// process, no quota, only what it will be when launched. The Hub keeps
// them, so every device sees the same ones. They live in the kv table
// ("draft/<id>"), as the other small documents of the layers above.

const draftPrefix = "draft/"

// Draft is an agent the person set up and has not launched.
type Draft struct {
	ID string `json:"id"`
	// Name, program, model, effort and machine, as a member's.
	Name   string `json:"name,omitempty"`
	Agent  string `json:"agent,omitempty"`
	Model  string `json:"model,omitempty"`
	Effort string `json:"effort,omitempty"`
	Device string `json:"device,omitempty"`
	// Dir is the project or folder it works in; Repo is that folder's
	// repository (set by the Hub, for the board's project regions).
	Dir  string `json:"dir,omitempty"`
	Repo string `json:"repo,omitempty"`
	// Duty is what it is there for, in a sentence or two (told to it).
	Duty string `json:"duty,omitempty"`
	// Mode is its permission mode (ask, edits, plan, bypass, ...).
	Mode string `json:"mode,omitempty"`
	// What it may do: start teammates (delegate), merge branches into its
	// own, or only read.
	MayDelegate bool `json:"may_delegate,omitempty"`
	MayMerge    bool `json:"may_merge,omitempty"`
	ReadOnly    bool `json:"read_only,omitempty"`
	// Task is its first task (none: it starts idle).
	Task string `json:"task,omitempty"`
	// Parent is the agent it works under: a session, or another draft.
	// Team is the running team it joins (a session parent's team).
	Parent string `json:"parent,omitempty"`
	Team   string `json:"team,omitempty"`
	// Role is lead, worker, reviewer or advisor ("" is worker under a
	// parent, lead without one).
	Role string `json:"role,omitempty"`
	// Reclaim is when Paddock puts it to sleep once it runs: "done" when
	// it reports done, "idle" after the idle time (the default), "keep"
	// never by itself.
	Reclaim string    `json:"reclaim,omitempty"`
	Created time.Time `json:"created"`
	Updated time.Time `json:"updated"`
}

// Drafts lists the drafts, oldest first.
func (s *Store) Drafts() ([]Draft, error) {
	kv, err := s.KVPrefix(draftPrefix)
	if err != nil {
		return nil, err
	}
	out := make([]Draft, 0, len(kv))
	for _, p := range kv {
		var d Draft
		if json.Unmarshal([]byte(p[1]), &d) == nil && d.ID != "" {
			out = append(out, d)
		}
	}
	sortDrafts(out)
	return out, nil
}

func sortDrafts(ds []Draft) {
	slices.SortStableFunc(ds, func(a, b Draft) int {
		if c := a.Created.Compare(b.Created); c != 0 {
			return c
		}
		return strings.Compare(a.ID, b.ID)
	})
}

// Draft reads one; ErrNotFound when there is none.
func (s *Store) Draft(id string) (Draft, error) {
	v, err := s.GetKV(draftPrefix + id)
	if err != nil {
		return Draft{}, err
	}
	var d Draft
	if err := json.Unmarshal([]byte(v), &d); err != nil {
		return Draft{}, err
	}
	return d, nil
}

// PutDraft saves a draft: a new one (no ID) gets an id and its creation
// time; Updated is now.
func (s *Store) PutDraft(d Draft) (Draft, error) {
	t := time.Now().UTC()
	if d.ID == "" {
		d.ID = NewID("d_")
		d.Created = t
	} else if d.Created.IsZero() {
		if old, err := s.Draft(d.ID); err == nil {
			d.Created = old.Created
		} else if errors.Is(err, ErrNotFound) {
			d.Created = t
		}
	}
	d.Updated = t
	b, err := json.Marshal(d)
	if err != nil {
		return d, err
	}
	return d, s.PutKV(draftPrefix+d.ID, string(b))
}

// DeleteDraft removes one (no error when there is none).
func (s *Store) DeleteDraft(id string) error { return s.DeleteKV(draftPrefix + id) }
