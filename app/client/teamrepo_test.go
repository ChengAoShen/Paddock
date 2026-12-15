package client

import "testing"

// A team's project is its lead's repository; a member's folder in one of
// Paddock's worktrees stands for the repository it was made from.
func TestTeamRepo(t *testing.T) {
	ts := TeamStatus{Lead: "l", Members: []TeamMember{
		{ID: "w", Dir: "/src/other"},
		{ID: "l", Dir: "/src/app/.paddock/worktrees/abc"},
	}}
	if _, r := teamRepo(ts, nil); r != "/src/app" {
		t.Errorf("repo %q, want the lead's /src/app", r)
	}
	ts.Lead = ""
	if _, r := teamRepo(ts, nil); r != "/src/other" {
		t.Errorf("repo %q, want the first member's", r)
	}
	ts.Members = []TeamMember{{ID: "x", Dir: "/src/app/.paddock/worktrees/abc"}}
	if _, r := teamRepo(ts, map[string]AgentdMeta{"x": {Repo: "/src/app2"}}); r != "/src/app2" {
		t.Errorf("repo %q, want the session's own repo", r)
	}
}
