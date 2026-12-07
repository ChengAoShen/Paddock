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
