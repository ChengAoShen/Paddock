package providers

import (
	"os"
	"path/filepath"
	"sort"
)

// ManagedHomes are the sign-in homes Paddock made for more accounts of a
// subscription (kind "claude": CLAUDE_CONFIG_DIRs, "codex": CODEX_HOMEs):
// the folders in <paddockHome>/accounts/<kind>/, oldest first.
func ManagedHomes(paddockHome, kind string) []string {
	dir := filepath.Join(paddockHome, "accounts", kind)
	ents, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	var out []string
	for _, e := range ents {
		if e.IsDir() {
			out = append(out, filepath.Join(dir, e.Name()))
		}
	}
	sort.Strings(out)
	return out
}

// HomeAdder is a subscription provider that takes more sign-in homes
// while it runs.
type HomeAdder interface {
	AddHomes(homes []string) int
}
