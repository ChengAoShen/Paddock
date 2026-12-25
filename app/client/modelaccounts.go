package client

import (
	"slices"
	"strings"
)

// ModelAccounts is how many of a provider's accounts may use the pool's
// model ref ("claude/claude-mythos-5-2"), and of how many; 0, 0 when the
// accounts do not differ or nothing says.
func ModelAccounts(w *Workspace, ref string) (n, of int) {
	prov, model, ok := strings.Cut(ref, "/")
	if w == nil || !ok {
		return 0, 0
	}
	model = strings.TrimSuffix(model, "[1m]")
	for _, a := range w.Accounts {
		if a.Provider != prov || len(a.Offers) == 0 {
			continue
		}
		of++
		if slices.Contains(a.Offers, model) {
			n++
		}
	}
	return n, of
}
