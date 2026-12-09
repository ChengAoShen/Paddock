package client

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// The folder picker's listing: the Hub's own folders, a node's through
// the Hub, and a Hub from before the route.
func TestLiveListDirs(t *testing.T) {
	var calls []string
	mux := http.NewServeMux()
	mux.HandleFunc("GET /v1/dirs", func(w http.ResponseWriter, r *http.Request) {
		calls = append(calls, r.URL.RequestURI())
		fmt.Fprint(w, `{"path":"/home/hub/Projects","home":"/home/hub","dirs":["app","lib"]}`)
	})
	mux.HandleFunc("GET /v1/nodes/{name}/dirs", func(w http.ResponseWriter, r *http.Request) {
		calls = append(calls, r.URL.RequestURI())
		fmt.Fprint(w, `{"path":"/home/gpu","home":"/home/gpu","dirs":["src"]}`)
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()
	h := NewHub(HubOptions{Name: "Studio", Transport: http.DefaultTransport, Gateway: srv.URL, Agentd: srv.URL})
	defer h.Close()
	ctx := context.Background()
	d, err := h.ListDirs(ctx, "", "~/Projects")
	if err != nil || d.Path != "/home/hub/Projects" || strings.Join(d.Dirs, ",") != "app,lib" {
		t.Fatalf("the hub's folders: %+v %v", d, err)
	}
	if _, err := h.ListDirs(ctx, "Studio", ""); err != nil {
		t.Fatal(err)
	}
	d, err = h.ListDirs(ctx, "gpu box", "")
	if err != nil || d.Home != "/home/gpu" {
		t.Fatalf("a node's folders: %+v %v", d, err)
	}
	if got, want := strings.Join(calls, "\n"), "/v1/dirs?path=~%2FProjects\n/v1/dirs?path=\n/v1/nodes/gpu%20box/dirs?path="; got != want {
		t.Fatalf("asked\n%s\nwant\n%s", got, want)
	}

	old := httptest.NewServer(http.NewServeMux())
	defer old.Close()
	o := NewHub(HubOptions{Name: "Old", Transport: http.DefaultTransport, Gateway: old.URL, Agentd: old.URL})
	defer o.Close()
	if _, err := o.ListDirs(ctx, "", ""); !errors.Is(err, ErrOldHub) {
		t.Errorf("an older hub: %v", err)
	}
}

func TestMockListDirs(t *testing.T) {
	m := NewMock(false)
	ctx := context.Background()
	for dir, want := range map[string]string{"": "Desktop,Documents,Downloads,Projects", "~/Projects": "Paddock,platform,research,sandbox",
		"Projects/sandbox": "", "/Users/demo/Projects/Paddock": "app,cmd,docs,internal"} {
		d, err := m.ListDirs(ctx, "", dir)
		if err != nil || strings.Join(d.Dirs, ",") != want {
			t.Errorf("ListDirs(%q) = %+v %v, want %s", dir, d, err, want)
		}
	}
	if _, err := m.ListDirs(ctx, "", "/etc"); err == nil {
		t.Error("outside home: listed")
	}
	if _, err := m.ListDirs(ctx, "", "~/nope"); err == nil {
		t.Error("a missing folder: listed")
	}
	if _, err := m.ListDirs(ctx, "gpu-workstation", ""); err == nil || !strings.Contains(err.Error(), "offline") {
		t.Errorf("an offline node: %v", err)
	}
	if _, err := m.ListDirs(ctx, "build-server", "~/Projects"); err != nil {
		t.Errorf("a node: %v", err)
	}
	if d, err := m.ListDirs(ctx, "", "/Volumes/Extend1/Projects"); err != nil || d.UpPath() != "/Volumes/Extend1" || len(d.Places) != 4 {
		t.Errorf("the disk: %+v %v", d, err)
	}
	if d, err := m.ListDirs(ctx, "", "/Volumes/Extend1"); err != nil || d.UpPath() != "" {
		t.Errorf("a disk is a top: %+v %v", d, err)
	}
	if _, err := m.ListDirs(ctx, "", "~/Downloads"); err == nil || !strings.Contains(err.Error(), "has not allowed Paddock") {
		t.Errorf("a held folder: %v", err)
	}
}

// Up from a Hub before places: home is the top; with places, the Hub says.
func TestDirListUpPath(t *testing.T) {
	old := DirList{Path: "/home/a/x", Home: "/home/a"}
	if old.UpPath() != "/home/a/x/.." {
		t.Errorf("old hub: %q", old.UpPath())
	}
	if (&DirList{Path: "/home/a", Home: "/home/a"}).UpPath() != "" {
		t.Error("old hub at home")
	}
	if (&DirList{Path: "/Volumes/D", Home: "/home/a", Places: []DirPlace{{Kind: "home"}}}).UpPath() != "" {
		t.Error("new hub at a disk")
	}
}
