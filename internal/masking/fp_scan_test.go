package masking

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestRepoSourceFalsePositives masks the repository's own source (the
// code an agent reads most) and allows hits only in the files that hold
// secret-shaped values on purpose: the sample workspace's fixtures and the
// public OAuth client secrets of Google's CLIs. Test files are counted,
// not checked: their fixtures are fake keys made to look real.
func TestRepoSourceFalsePositives(t *testing.T) {
	if testing.Short() {
		t.Skip("reads the whole repository")
	}
	allowed := map[string]bool{
		"app/client/mock_catalog.json":   true, // a sample URL with a password
		"app/client/sample_catalog.json": true, // the published catalog: sample URIs (user:password@localhost)
		"app/client/mock_libimport.go":   true, // a sample's fake token
		"internal/providers/google.go":   true, // Gemini CLI's OAuth client secrets
	}
	m := New([]byte(strings.Repeat("k", 32)), Options{})
	files, testHits := 0, 0
	root := "../.."
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			switch d.Name() {
			case ".git", "node_modules", ".claude", ".paddock", "release", "marketing", "stores", "site", "third_party", "testdata":
				return filepath.SkipDir
			}
			return nil
		}
		switch filepath.Ext(p) {
		case ".go", ".md", ".ts", ".tsx", ".js", ".json", ".yml", ".yaml", ".sh", ".toml", ".swift", ".kt":
		default:
			return nil
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		files++
		rel, _ := filepath.Rel(root, p)
		rel = filepath.ToSlash(rel)
		_, kinds := m.MaskText(string(b))
		n := 0
		for _, c := range kinds {
			n += c
		}
		switch {
		case n == 0:
		case strings.HasSuffix(rel, "_test.go"):
			testHits += n
		case !allowed[rel]:
			t.Errorf("%s: %d masked (%v): a false positive, or a secret in the source", rel, n, kinds)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("%d files read; %d fixture secrets in tests", files, testHits)
}
