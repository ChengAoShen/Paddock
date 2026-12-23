package team

import (
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// store.Sessions() leaves archived and deleted rows out. Housekeeping
// (worktrees, cleanup, hand-off families, history, stats) must see them
// and reads AllSessions; a new caller of Sessions() has to be listed here
// on purpose, saying why archived rows do not matter to it.
func TestStoreSessionsCallers(t *testing.T) {
	allowed := map[string]string{
		"internal/team/autoreport.go":  "an archived teammate has no turn going",
		"internal/team/snapshot.go":    "the board's snapshot shows only the rows on the lists",
		"internal/team/xteam.go":       "only agents on the lists can be written to across teams",
		"internal/checkout/cachegc.go": "the log cap's second pass takes conversations on the lists; archived ones went in its first",
	}
	// The store as the Hub keeps it (h.db) or as others reach it
	// (H.Store(), x.Store()).
	call := regexp.MustCompile(`(\bdb|\bStore\(\))\.Sessions\(\)`)
	root := filepath.Join("..", "..")
	for _, dir := range []string{"internal", "cmd"} {
		err := filepath.WalkDir(filepath.Join(root, dir), func(path string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
				return err
			}
			b, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			rel, _ := filepath.Rel(root, path)
			rel = filepath.ToSlash(rel)
			if call.Match(b) && allowed[rel] == "" {
				t.Errorf("%s calls db.Sessions(), which leaves archived rows out: use AllSessions, or list it here with why", rel)
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
}
