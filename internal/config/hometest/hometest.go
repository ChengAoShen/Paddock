// Package hometest gives a test binary a Paddock home of its own: a test
// must never use, or move, the folder of the Paddock installed on the
// machine (config refuses a test that resolves the real user's home).
package hometest

import "os"

// Run runs the tests with PADDOCK_HOME set to a temp folder of their own,
// unless the environment names one already (a test's child process
// inherits its parent's). Use it in TestMain: os.Exit(hometest.Run(m)).
func Run(m interface{ Run() int }) int {
	if os.Getenv("PADDOCK_HOME") != "" {
		return m.Run()
	}
	dir, err := os.MkdirTemp("", "paddock-home-")
	if err != nil {
		panic(err)
	}
	os.Setenv("PADDOCK_HOME", dir)
	code := m.Run()
	os.RemoveAll(dir)
	return code
}
