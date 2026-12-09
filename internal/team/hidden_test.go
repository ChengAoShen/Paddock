package team

import (
	"context"
	"slices"
	"testing"
)

// The conversations off the lists (archived, deleted) are one list the
// workspace reads on every refresh; the folder picker's recent projects
// leave their folders out too.
func TestHiddenConversations(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	dirs := []string{t.TempDir(), t.TempDir(), t.TempDir()}
	var leads []string
	for _, d := range dirs {
		ts, err := e.h.CreateTeam(ctx, CreateTeamRequest{Dir: d, Lead: MemberSpec{Agent: "fake"}})
		if err != nil {
			t.Fatal(err)
		}
		leads = append(leads, ts.Lead)
	}
	hidden := func() []string {
		var r struct {
			IDs []string `json:"ids"`
		}
		e.get(t, "/v1/conversations/hidden", &r)
		slices.Sort(r.IDs)
		return r.IDs
	}
	if got := hidden(); len(got) != 0 {
		t.Fatalf("hidden before: %v", got)
	}
	if _, err := e.h.Archive(leads[0], true, true); err != nil {
		t.Fatal(err)
	}
	if _, err := e.h.Delete(ctx, leads[1], false); err != nil {
		t.Fatal(err)
	}
	want := []string{leads[0], leads[1]}
	slices.Sort(want)
	if got := hidden(); !slices.Equal(got, want) {
		t.Fatalf("hidden %v, want %v", got, want)
	}
	r, err := e.m.Roots()
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Recent) != 1 {
		t.Fatalf("recent %v, want only %s", r.Recent, dirs[2])
	}
}
