package nodes

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"paddock/internal/agentd"
)

// The Hub lists its own folders, and forwards a node's to that node's
// agentd; a node too old for the route says so.
func TestDirsOnNode(t *testing.T) {
	var seen []string
	nodeAPI := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen = append(seen, r.Method+" "+r.URL.Path+"?"+r.URL.RawQuery)
		_ = json.NewEncoder(w).Encode(agentd.DirList{Path: "/home/me/src", Home: "/home/me", Dirs: []string{"a", "b"}})
	}))
	defer nodeAPI.Close()
	oldAPI := httptest.NewServer(http.NotFoundHandler())
	defer oldAPI.Close()
	home := t.TempDir()
	if err := os.MkdirAll(filepath.Join(home, "Projects", "app"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", home)
	hub := startHub(t, t.TempDir(), 0)
	fakeOnline(hub.h, "gpu", nodeAPI)
	fakeOnline(hub.h, "old", oldAPI)

	api := httptest.NewServer(hub.m.Handler())
	defer api.Close()
	get := func(path string) (int, string) {
		t.Helper()
		res, err := api.Client().Get(api.URL + path)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		b, _ := io.ReadAll(res.Body)
		return res.StatusCode, string(b)
	}
	var l agentd.DirList
	code, body := get("/v1/nodes/gpu/dirs?path=" + "~/src")
	if json.Unmarshal([]byte(body), &l); code != 200 || strings.Join(l.Dirs, ",") != "a,b" {
		t.Fatalf("a node's folders: %d %s", code, body)
	}
	if len(seen) != 1 || seen[0] != "GET /v1/dirs?path=~%2Fsrc" {
		t.Fatalf("the node's agentd saw %v", seen)
	}
	for _, path := range []string{"/v1/nodes/local/dirs?path=Projects", "/v1/dirs?path=Projects"} {
		l = agentd.DirList{}
		code, body = get(path)
		if json.Unmarshal([]byte(body), &l); code != 200 || strings.Join(l.Dirs, ",") != "app" {
			t.Fatalf("%s: %d %s", path, code, body)
		}
	}
	if code, body = get("/v1/dirs?path=/"); code != http.StatusForbidden {
		t.Fatalf("outside home: %d %s", code, body)
	}
	if code, body = get("/v1/nodes/local/dirs?path=/"); code < 400 || !strings.Contains(body, "is not offered") {
		t.Fatalf("outside home through the node route: %d %s", code, body)
	}
	if code, body = get("/v1/nodes/old/dirs"); code < 400 || !strings.Contains(body, "older Paddock") {
		t.Fatalf("an old node: %d %s", code, body)
	}
	if code, body = get("/v1/nodes/nope/dirs"); code < 400 || !strings.Contains(body, "no node nope") {
		t.Fatalf("unknown node: %d %s", code, body)
	}
}
