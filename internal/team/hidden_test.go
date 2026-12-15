package team

import (
	"context"
	"errors"
	"slices"
	"testing"

	"paddock/internal/store"
)

// A start whose lead fails leaves no team behind; the teams such starts
// left before are swept away when the Hub starts, and a team with a
// conversation is never.
func TestEmptyTeamsGo(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	before, _ := e.h.db.Teams()
	if _, err := e.h.CreateTeam(ctx, CreateTeamRequest{Title: "Textus", Description: "hi", Dir: t.TempDir(), Lead: MemberSpec{Agent: "nope"}}); err == nil {
		t.Fatal("an unknown agent started")
	}
	if after, _ := e.h.db.Teams(); len(after) != len(before) {
		t.Fatalf("the failed start left a team: %+v", after)
	}
	ok, err := e.h.CreateTeam(ctx, CreateTeamRequest{Dir: t.TempDir(), Lead: MemberSpec{Agent: "fake"}})
	if err != nil {
		t.Fatal(err)
	}
	var old []string
	for range 3 { // as 0.0.8 left them
		tm, err := e.h.db.CreateTeam(store.Team{Title: "Textus", Name: "Textus"})
		if err != nil {
			t.Fatal(err)
		}
		old = append(old, tm.ID)
	}
	e.h.sweepEmptyTeams()
	for _, id := range old {
		if _, err := e.h.db.Team(id); err == nil {
			t.Errorf("empty team %s is still there", id)
		}
	}
	if _, err := e.h.db.Team(ok.ID); err != nil {
		t.Fatalf("the team that started went: %v", err)
	}
	if err := e.h.db.DeleteTeam(ok.ID); !errors.Is(err, store.ErrTeamInUse) {
		t.Fatalf("a team with a conversation: %v", err)
	}
}

// A start that fails after its lead began (a version that does not start)
// takes the whole team back: no team, and no conversation of it, is left.
func TestFailedVersionLeavesNoHalfTeam(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	beforeTeams, _ := e.h.db.Teams()
	beforeSessions, _ := e.h.db.AllSessions()
	_, err := e.h.CreateTeam(ctx, CreateTeamRequest{Template: TemplateVersions, Title: "v", Description: "do it", Dir: t.TempDir(),
		Lead: MemberSpec{Agent: "fake"}, Workers: []MemberSpec{{Agent: "fake"}, {Agent: "nope"}}})
	if err == nil {
		t.Fatal("an unknown agent started")
	}
	if after, _ := e.h.db.Teams(); len(after) != len(beforeTeams) {
		t.Fatalf("the failed start left a team: %+v", after)
	}
	if after, _ := e.h.db.AllSessions(); len(after) != len(beforeSessions) {
		t.Fatalf("the failed start left conversations: %d, was %d", len(after), len(beforeSessions))
	}
}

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
