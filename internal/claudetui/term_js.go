//go:build js

package claudetui

import "errors"

// The website's demo compiles the client, which names the pool's types,
// and never runs this: a browser has no Claude Code to start.

// StartTerm can't start a program in a browser.
func StartTerm(string, []string, []string, string) (*Term, error) {
	return nil, errors.New("not in a browser")
}
