package team

// The worktree cleanup conditions are a part of ReclaimSettings; the
// checkout part (internal/checkout) applies them.

// The cleanup conditions.
const (
	// CleanupMemberMerged: a teammate reported done and auto-merge merged its
	// branch cleanly (automerge.go). On by default.
	CleanupMemberMerged = "member_merged"
	// CleanupMerged: every commit of it is on a base. Off by default.
	CleanupMerged = "merged"
	// CleanupUnchanged: no commit and no edit of its own, for UnchangedFor.
	// Off by default.
	CleanupUnchanged = "unchanged_1d"
	// CleanupInactive: no activity for InactiveFor. Off by default.
	CleanupInactive = "inactive_30d"
)

// CleanupOrder are the conditions in the order they are tried.
var CleanupOrder = []string{CleanupMemberMerged, CleanupMerged, CleanupUnchanged, CleanupInactive}

// CleanupConditions are the cleanup conditions (ReclaimSettings.Cleanup); nil is
// each condition's default.
type CleanupConditions struct {
	MemberMerged *bool `json:"member_merged,omitempty"`
	Merged       *bool `json:"merged,omitempty"`
	Unchanged    *bool `json:"unchanged_1d,omitempty"`
	Inactive     *bool `json:"inactive_30d,omitempty"`
}

func (r *CleanupConditions) Field(rule string) (**bool, bool) {
	switch rule {
	case CleanupMemberMerged:
		return &r.MemberMerged, true
	case CleanupMerged:
		return &r.Merged, false
	case CleanupUnchanged:
		return &r.Unchanged, false
	case CleanupInactive:
		return &r.Inactive, false
	}
	return nil, false
}

// On says whether condition is on.
func (r *CleanupConditions) On(rule string) bool {
	var zero CleanupConditions
	if r == nil {
		r = &zero
	}
	p, def := r.Field(rule)
	if p == nil {
		return false
	}
	if *p == nil {
		return def
	}
	return **p
}

// Resolved has every condition set.
func (r *CleanupConditions) Resolved() *CleanupConditions {
	out := &CleanupConditions{}
	for _, rule := range CleanupOrder {
		on := r.On(rule)
		p, _ := out.Field(rule)
		*p = &on
	}
	return out
}

// Over is r with what next sets.
func (r *CleanupConditions) Over(next *CleanupConditions) *CleanupConditions {
	if next == nil {
		return r
	}
	out := &CleanupConditions{}
	if r != nil {
		*out = *r
	}
	for _, rule := range CleanupOrder {
		if p, _ := next.Field(rule); *p != nil {
			q, _ := out.Field(rule)
			v := **p
			*q = &v
		}
	}
	return out
}
