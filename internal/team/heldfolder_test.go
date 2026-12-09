package team

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// A project whose folder the machine does not let Paddock read (macOS
// holds Downloads while it asks at that machine) fails at once with why,
// and no task or team is left behind: from another device the create
// waited until its request timed out.
func TestCreateTeamHeldFolder(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root reads any folder")
	}
	e := newEnv(t)
	shut := filepath.Join(t.TempDir(), "Downloads")
	if err := os.Mkdir(shut, 0o700); err != nil {
		t.Fatal(err)
	}
	os.Chmod(shut, 0)
	defer os.Chmod(shut, 0o700)
	start := time.Now()
	_, err := e.h.CreateTeam(context.Background(), CreateTeamRequest{Dir: shut, Description: "x", Lead: MemberSpec{Agent: "fake"}})
	if err == nil || !strings.Contains(err.Error(), "has not allowed Paddock to read") {
		t.Fatalf("got %v", err)
	}
	if d := time.Since(start); d > 5*time.Second {
		t.Fatalf("answered after %v", d)
	}
	if teams, _ := e.h.db.Teams(); len(teams) != 0 {
		t.Fatalf("a team was left: %+v", teams)
	}
}
