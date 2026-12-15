package secretary

import (
	"flag"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

var updateGolden = flag.Bool("update-golden", false, "rewrite testdata/*.golden.json")

// golden compares got, with the run's ids and paths replaced by names, to
// testdata/<name>.golden.json: the MCP tools' JSON (keys, omission, empty
// arrays) is what agents read, so it must not move by accident.
func golden(t *testing.T, name, got string, subst map[string]string) {
	t.Helper()
	// Longest first: a path must be replaced before its own base name.
	keys := make([]string, 0, len(subst))
	for from := range subst {
		keys = append(keys, from)
	}
	sort.Slice(keys, func(i, j int) bool { return len(keys[i]) > len(keys[j]) })
	for _, from := range keys {
		got = strings.ReplaceAll(got, from, subst[from])
	}
	p := filepath.Join("testdata", name+".golden.json")
	if *updateGolden {
		os.MkdirAll("testdata", 0o755)
		if err := os.WriteFile(p, []byte(got+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	if strings.TrimSpace(string(want)) != strings.TrimSpace(got) {
		t.Fatalf("%s changed:\n--- got\n%s\n--- want\n%s", name, got, want)
	}
}

func TestGoldenOverview(t *testing.T) {
	e := newEnv(t)
	w := e.worker(t)
	sec := e.enableSecretary(t, SecretarySettings{}).Session
	r := e.call(t, sec, "overview", nil)
	got := blankTimes(r.Content[0].Text)
	golden(t, "overview", got, map[string]string{w.ID: "SESSION", w.Dir: "DIR", filepath.Base(w.Dir): "PROJECT"})
}

// blankTimes replaces the times in an overview, which change every run.
func blankTimes(s string) string {
	out := []string{}
	for _, l := range strings.Split(s, "\n") {
		trim := strings.TrimSpace(l)
		for _, k := range []string{`"now":`, `"updated":`} {
			if strings.HasPrefix(trim, k) {
				l = l[:len(l)-len(strings.TrimLeft(l, " "))] + k + ` "T"`
				if strings.HasSuffix(trim, ",") {
					l += ","
				}
			}
		}
		out = append(out, l)
	}
	return strings.Join(out, "\n")
}
