package team

import (
	"bytes"
	"encoding/json"
	"flag"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"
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

func TestGoldenListTeammates(t *testing.T) {
	e := newEnv(t)
	w := e.worker(t)
	r := e.call(t, w.ID, "list_teammates", nil)
	golden(t, "list_teammates", r.Content[0].Text, map[string]string{w.ID: "SESSION", w.Dir: "DIR"})
}

// The tree view's JSON (children always an array, empties omitted) is what
// the App and /v1/team readers get.
func TestGoldenSessionTree(t *testing.T) {
	e := newEnv(t)
	w := e.worker(t)
	var raw json.RawMessage
	e.get(t, "/v1/sessions/"+w.ID+"/tree", &raw)
	var buf bytes.Buffer
	json.Indent(&buf, raw, "", "  ")
	golden(t, "session_tree", buf.String(), map[string]string{w.ID: "SESSION"})
}

// list_agents with all: the team, then the other teams' agents an agent
// may write to.
func TestGoldenListAgentsAll(t *testing.T) {
	e := newEnv(t)
	w := e.xteamWorld(t)
	r := e.call(t, "a2", "list_agents", map[string]any{"all": true})
	golden(t, "list_agents_all", r.Content[0].Text, map[string]string{w.p1.Name: "PROJECT1", w.p2.Name: "PROJECT2"})
}

// A report as the report page reads it (GET /v1/reports).
func TestGoldenReport(t *testing.T) {
	e := newEnv(t)
	w := e.xteamWorld(t)
	ref := e.h.GiveTask("a1", w.a2, "Add the login form")
	r := e.call(t, "a2", "report", map[string]any{"task_id": ref, "status": "done", "summary": "Login form added.\nTests pass.\nNo styling yet.",
		"files": []string{"web/login.go", "web/login_test.go"}, "deliverables": []string{"https://example.com/preview"}})
	if r.IsError {
		t.Fatal(r.Joined())
	}
	var list struct{ Reports []Report }
	e.get(t, "/v1/reports?session=a2", &list) // a teammate's: asked by session
	if len(list.Reports) != 1 {
		t.Fatalf("%+v", list)
	}
	rep := list.Reports[0]
	if rep.Created.IsZero() || rep.Reported.IsZero() {
		t.Fatalf("no times: %+v", rep)
	}
	b, _ := json.MarshalIndent(rep, "", "  ")
	got := string(b)
	for _, ts := range []string{rep.Created.Format(time.RFC3339Nano), rep.Reported.Format(time.RFC3339Nano)} {
		got = strings.ReplaceAll(got, ts, "T")
	}
	golden(t, "report", got, map[string]string{w.p1.ID: "PROJECT_ID", w.p1.Name: "PROJECT", w.a2.Team: "TEAM", ref: "TASK"})
}
