//go:build js

package claudebridge

import (
	"errors"
	"os"
)

// The website's demo compiles this package (the app's client names the
// pool's types) and never runs it: a browser has no Claude Code to start.

func ownedByMe(os.FileInfo) bool { return false }

func alive(int) bool { return false }

func startTerm(string, []string, []string, string) (*term, error) {
	return nil, errors.New("not in a browser")
}
