package browser

import (
	"path/filepath"
	"testing"
)

// The default home keeps DefaultPort; other homes get ports of their own,
// so that two Paddocks never drive one browser.
func TestHomePort(t *testing.T) {
	user := t.TempDir()
	t.Setenv("HOME", user)
	t.Setenv("XDG_CONFIG_HOME", "")
	if p := HomePort(filepath.Join(user, ".paddock")); p != DefaultPort {
		t.Errorf("default home: %d", p)
	}
	a, b := HomePort("/tmp/one/home"), HomePort("/tmp/two/home")
	if a == DefaultPort || b == DefaultPort || a == b {
		t.Errorf("other homes: %d %d", a, b)
	}
	if HomePort("/tmp/one/home/") != a {
		t.Error("the same home, written otherwise, has another port")
	}
}
