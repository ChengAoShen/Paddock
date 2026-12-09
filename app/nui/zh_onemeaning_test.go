package nui

import (
	"os"
	"path/filepath"
	"regexp"
	"testing"
)

// An English string has one Chinese: the zh files add to one table in
// init order, so two translations of one string showed whichever file
// came last ("Update available" was 有更新 on Extensions and 可更新 on
// the machine cards). zh_gen.go is the generated base the native files
// correct, so only the native files are held to it. known are the
// strings found with two translations when this test came (0.0.9), left
// for their pages' owners: one of each pair is what the page shows.
func TestZhOneTranslationEach(t *testing.T) {
	known := map[string]bool{`"What should the advisor look at?"`: true, `"Its turn was stopped"`: true, `"Its turn failed"`: true,
		`"Waiting for your approval"`: true, `"Round {0} of {1}"`: true, `"in {0}"`: true, `"rate limited"`: true}
	files, _ := filepath.Glob("zh_native*.go")
	pair := regexp.MustCompile(`(?m)^\s*("(?:[^"\\]|\\.)*")\s*:\s*("(?:[^"\\]|\\.)*"),\s*$`)
	seen := map[string]string{}
	where := map[string]string{}
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range pair.FindAllStringSubmatch(string(b), -1) {
			en, zh := m[1], m[2]
			if old, ok := seen[en]; ok && old != zh && !known[en] {
				t.Errorf("%s: %s is %s here and %s in %s", f, en, zh, old, where[en])
				continue
			}
			seen[en], where[en] = zh, f
		}
	}
}
