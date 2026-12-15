package browser_test

import (
	"os"
	"testing"
)

// The real-browser tests (not run with -short) launch Chrome, whose
// arguments read the proxy setting from Paddock's home: a temp home, never
// the person's (config's guard panicked in TestTabs and
// TestHubViewerRealBrowser on a machine with Chrome).
func TestMain(m *testing.M) {
	if os.Getenv("PADDOCK_HOME") == "" {
		dir, err := os.MkdirTemp("", "paddock-browser-test")
		if err != nil {
			panic(err)
		}
		os.Setenv("PADDOCK_HOME", dir)
		code := m.Run()
		os.RemoveAll(dir)
		os.Exit(code)
	}
	os.Exit(m.Run())
}
