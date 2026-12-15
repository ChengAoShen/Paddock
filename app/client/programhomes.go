package client

import (
	"strings"

	"paddock/internal/agentcfg"
	"paddock/internal/providers"
)

// ProgramSignIn is a program whose accounts Paddock keeps one folder each
// (providers.ProgramHomes): it signs in with its own login command, in a
// terminal.
type ProgramSignIn struct {
	Kind  string // the accounts' kind ("home-kimi", "grok")
	Name  string // the program's name
	Icon  string // its logo
	Login string // its login command
	Slash string // what to type in it, when the command opens its own screen
	Usage bool   // Paddock reads its usage
}

// ProgramSignIns lists them, in the table's order.
func ProgramSignIns() []ProgramSignIn {
	var out []ProgramSignIn
	for _, h := range providers.ProgramHomes {
		ps := ProgramSignIn{Kind: h.Kind, Name: h.Name, Login: strings.Join(h.Login, " "), Slash: h.Slash, Usage: h.Reads()}
		if a := agentcfg.Find(h.Program); a != nil {
			ps.Icon = a.Icon
		}
		out = append(out, ps)
	}
	return out
}

// ProgramSignInOf is kind's, if it is one.
func ProgramSignInOf(kind string) (ProgramSignIn, bool) {
	for _, p := range ProgramSignIns() {
		if p.Kind == kind {
			return p, true
		}
	}
	return ProgramSignIn{}, false
}
