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
// correct, so only the native files are held to it. Two meanings of one
// English string get two English keys ("in {0}" a time, "used by {0}"
// the groups that name a model).
func TestZhOneTranslationEach(t *testing.T) {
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
			if old, ok := seen[en]; ok && old != zh {
				t.Errorf("%s: %s is %s here and %s in %s", f, en, zh, old, where[en])
				continue
			}
			seen[en], where[en] = zh, f
		}
	}
}
