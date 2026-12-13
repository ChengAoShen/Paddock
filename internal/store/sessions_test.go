package store

import (
	"slices"
	"testing"
)

// Sessions lists only the rows on the lists: archived and deleted (not yet
// purged) rows are left out; AllSessions keeps them for housekeeping.
func TestSessionsLeavesOutHidden(t *testing.T) {
	s := open(t)
	for _, id := range []string{"keep", "arch", "del"} {
		if err := s.PutSession(Session{ID: id, Agent: "fake"}); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.SetArchived([]string{"arch"}, true); err != nil {
		t.Fatal(err)
	}
	if err := s.SoftDelete([]string{"del"}); err != nil {
		t.Fatal(err)
	}
	ids := func(xs []Session, err error) []string {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, x := range xs {
			out = append(out, x.ID)
		}
		slices.Sort(out)
		return out
	}
	if got := ids(s.Sessions()); !slices.Equal(got, []string{"keep"}) {
		t.Errorf("Sessions() = %v, want [keep]", got)
	}
	if got := ids(s.AllSessions()); !slices.Equal(got, []string{"arch", "del", "keep"}) {
		t.Errorf("AllSessions() = %v, want all three", got)
	}
	// brought back from the archive: listed again
	if err := s.SetArchived([]string{"arch"}, false); err != nil {
		t.Fatal(err)
	}
	if got := ids(s.Sessions()); !slices.Equal(got, []string{"arch", "keep"}) {
		t.Errorf("after unarchive Sessions() = %v", got)
	}
}
