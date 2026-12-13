package store

import (
	"sort"
	"strings"
	"testing"

	"paddock/internal/agents"
)

// ConvFilter.State matches the stored row's status exactly; it is SQL and
// stays (docs/DESIGN-代码结构.md 矛盾 17). This keeps it consistent with
// internal/agents: filtering by agents.ProcessesOf(state) lists exactly the
// rows whose stored status StateOf reads as that state.
func TestConvFilterStateMatchesAgents(t *testing.T) {
	s := open(t)
	ids := map[string]string{} // raw status → session id
	for i, raw := range agents.Processes() {
		id := "s" + string(rune('a'+i))
		ids[raw] = id
		if err := s.PutSession(Session{ID: id, Agent: "fake", Title: id, Status: raw}); err != nil {
			t.Fatal(err)
		}
	}
	list := func(states []string) []string {
		t.Helper()
		pg, err := s.ListConversations(ConvFilter{State: states, Status: "all"})
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, r := range pg.Conversations {
			out = append(out, r.ID)
		}
		sort.Strings(out)
		return out
	}
	// each stored value matches itself only
	for raw, id := range ids {
		if raw == "" {
			continue // an empty filter value is dropped: no filter
		}
		if got := list([]string{raw}); strings.Join(got, ",") != id {
			t.Errorf("State=[%q] lists %v, want %s", raw, got, id)
		}
	}
	for _, st := range []agents.State{agents.Starting, agents.Running, agents.NeedsYou, agents.Idle, agents.Done, agents.Error, agents.Stopped} {
		var want, filter []string
		for _, raw := range agents.ProcessesOf(st) {
			if raw == "" {
				continue // not selectable through the filter (see above)
			}
			filter = append(filter, raw)
			want = append(want, ids[raw])
		}
		if len(filter) == 0 {
			continue // done: no stored agent status reads as done
		}
		sort.Strings(want)
		if got := list(filter); strings.Join(got, ",") != strings.Join(want, ",") {
			t.Errorf("%s: State=%v lists %v, want %v", st, filter, got, want)
		}
	}
}
