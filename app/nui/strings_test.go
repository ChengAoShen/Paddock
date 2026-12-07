package nui_test

import (
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"paddock/app/nui"
)

// Every string literal given to T in the native views has its Chinese
// (zh.ts, zh_pages.ts via zh_gen.go, or zh_native.go).
func TestStringsHaveChinese(t *testing.T) {
	re := regexp.MustCompile(`\bT\(("(?:[^"\\]|\\.)*")`)
	_ = filepath.WalkDir(".", func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") || strings.Contains(path, "internal") {
			return nil
		}
		b, _ := os.ReadFile(path)
		for _, m := range re.FindAllStringSubmatch(string(b), -1) {
			s, err := strconv.Unquote(m[1])
			if err == nil && !nui.HasZh(s) {
				t.Errorf("%s: no Chinese for %q (add it to frontend/src/zh.ts and go generate, or to nui/zh_native.go)", path, s)
			}
		}
		return nil
	})
}
