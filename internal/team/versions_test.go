package team

import (
	"testing"
)

// Keeping is only for a versions team's versions.
func TestKeepVersionRefusesOthers(t *testing.T) {
	repo := gitRepo(t)
	e := newEnv(t)
	ts, w := delegatedTeam(t, e, repo, false)
	if code, _ := e.postStatus(t, "/v1/teams/"+ts.ID+"/versions/keep", map[string]string{"session": w.ID}); code != 400 {
		t.Fatalf("lead+workers team: %d", code)
	}
}
