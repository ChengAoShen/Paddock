// Package hometest gives a test binary a Paddock home of its own: a test
// must never use, or move, the folder of the Paddock installed on the
// machine (config refuses a test that resolves the real user's home).
//
// It also gives the tests a user home of their own: HOME, with the
// programs' own folder variables (CLAUDE_CONFIG_DIR, CODEX_HOME,
// XDG_CONFIG_HOME) cleared so they follow it.
// A test once wrote over and deleted the person's ~/.claude/settings.json
// through a path built from the real home (2026-12-17): no test may read
// or write the programs' settings of the machine it runs on.
package hometest

import (
	"os"
	"path/filepath"
)

// Run runs the tests with PADDOCK_HOME and HOME set to temp folders of
// their own, unless the environment names them already
// (a test's child process inherits its parent's). Go's caches stay where
// they were. Use it in TestMain: os.Exit(hometest.Run(m)).
func Run(m interface{ Run() int }) int {
	if os.Getenv("PADDOCK_TEST_HOME") != "" {
		return m.Run()
	}
	// Not under the system's temp folder: the danger guard treats that as
	// scratch space, and tests of it need a home that is not.
	base := ""
	if c, err := os.UserCacheDir(); err == nil {
		base = filepath.Join(c, "paddock-tests")
		_ = os.MkdirAll(base, 0o700)
	}
	dir, err := os.MkdirTemp(base, "home-")
	if err != nil {
		panic(err)
	}
	// Go's build and module caches are found from HOME when not set:
	// keep them where they are, so tests that build stay fast.
	if os.Getenv("GOCACHE") == "" {
		if c, err := os.UserCacheDir(); err == nil {
			os.Setenv("GOCACHE", filepath.Join(c, "go-build"))
		}
	}
	if os.Getenv("GOPATH") == "" {
		if h, err := os.UserHomeDir(); err == nil {
			os.Setenv("GOPATH", filepath.Join(h, "go"))
		}
	}
	home := filepath.Join(dir, "home")
	for _, d := range []string{home, filepath.Join(home, ".claude"), filepath.Join(home, ".codex"), filepath.Join(home, ".config")} {
		_ = os.MkdirAll(d, 0o700)
	}
	if os.Getenv("PADDOCK_HOME") == "" {
		os.Setenv("PADDOCK_HOME", filepath.Join(dir, "paddock"))
	}
	os.Setenv("HOME", home)
	// The programs' own folders follow HOME (a test that moves HOME moves
	// them too): any the environment named are dropped.
	for _, v := range []string{"CLAUDE_CONFIG_DIR", "CODEX_HOME", "XDG_CONFIG_HOME"} {
		os.Unsetenv(v)
	}
	os.Setenv("PADDOCK_TEST_HOME", dir)
	code := m.Run()
	os.RemoveAll(dir)
	return code
}
