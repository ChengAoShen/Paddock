package claude

import (
	"slices"
	"testing"
)

// The default mode is passed too: a user's settings.json defaulting to
// bypassPermissions must not replace the mode Paddock chose.
func TestArgsNameDefaultMode(t *testing.T) {
	s := newSession(&agent{}, "id", t.TempDir(), nil)
	args := s.args()
	i := slices.Index(args, "--permission-mode")
	if i < 0 || i+1 >= len(args) || args[i+1] != modeDefault {
		t.Fatalf("args %q: want --permission-mode %s", args, modeDefault)
	}
}

// Every mode, on a new session and on a resumed one, is named on the
// command line: Claude Code's own default never decides.
func TestArgsNameEveryMode(t *testing.T) {
	for _, mode := range []string{modeDefault, modeEdits, modePlan, modeBypass} {
		for _, resume := range []bool{false, true} {
			s := newSession(&agent{}, "id", t.TempDir(), nil)
			s.mode, s.prompted = mode, resume
			args := s.args()
			i := slices.Index(args, "--permission-mode")
			if i < 0 || i+1 >= len(args) || args[i+1] != mode {
				t.Errorf("mode %s resume %v: args %q", mode, resume, args)
			}
		}
	}
}
