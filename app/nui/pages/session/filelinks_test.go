package session

import (
	"slices"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	_ "paddock/app/nui/pages/deliverables"
)

func TestPagePath(t *testing.T) {
	for link, want := range map[string]string{
		"/session/a-lead":       "/session/a-lead",
		"#/deliverables/d-shot": "/deliverables/d-shot",
		"/Users/me/out.mp4":     "",
		"/tmp/x.txt":            "",
		"//cdn.example.com/a":   "",
		"https://example.com":   "",
	} {
		got, ok := pagePath(link)
		if got != want || ok != (want != "") {
			t.Errorf("%s: %q %v, want %q", link, got, ok, want)
		}
	}
}

func TestLinkedFile(t *testing.T) {
	for link, want := range map[string]string{
		"/Users/me/out.mp4":          "/Users/me/out.mp4",
		"file:///Users/me/a%20b.mp4": "/Users/me/a b.mp4",
		"~/clips/demo.mov":           "~/clips/demo.mov",
		"out/demo.mp4":               "/work/out/demo.mp4",
		"internal/pool/poll.go:12":   "/work/internal/pool/poll.go:12",
		"https://example.com/a.mp4":  "",
		"mailto:me@example.com":      "",
		"#section":                   "",
	} {
		if got := linkedFile("/work", link); got != want {
			t.Errorf("%s: %q, want %q", link, got, want)
		}
	}
}

// An absolute path of a file never lands on a page that is not there: on
// this machine it offers Finder; elsewhere its path to copy.
func TestAbsolutePathNeverNoSuchPage(t *testing.T) {
	a, _ := newApp(t, "/session/a-lead", false)
	tt := ui.NewTester(a.View, 1440, 900)
	tt.Frame()
	st := pageStateOf(a).states["a-lead"]
	for _, link := range []string{"/Users/me/project/notes.txt", "file:///tmp/paddock-none.bin", "/var/log/x.log"} {
		st.md.OnLink(link)
		tt.Frame()
		if got := a.Router.Path(); got != "/session/a-lead" {
			t.Fatalf("%s went to %q", link, got)
		}
		if !a.Toasting() {
			t.Errorf("%s: nothing said", link)
		}
		for _, s := range tt.Texts() {
			if strings.Contains(s, "No such page") {
				t.Fatalf("%s: the missing page shows", link)
			}
		}
	}
	if len(tt.OpenedURLs()) != 0 {
		t.Errorf("opened %v", tt.OpenedURLs())
	}
	// A page of the app still opens.
	st.md.OnLink("/deliverables/d-shot")
	tt.Frame()
	if got := a.Router.Path(); got != "/deliverables/d-shot" {
		t.Errorf("a page link went to %q", got)
	}
}

// A path that names an MP4 deliverable opens it in the viewer.
func TestMP4PathOpensVideoViewer(t *testing.T) {
	a, _ := newApp(t, "/session/a-frontend", false)
	tt := ui.NewTester(a.View, 1440, 900)
	tt.Frame()
	w := a.Workspace()
	w.Deliverables = append(slices.Clone(w.Deliverables), client.Deliverable{ID: "d-demo", TaskID: "t-passkey", SessionID: "a-frontend",
		Agent: "Frontend", Title: "demo.mp4", Kind: "video", Path: "out/demo.mp4", Mime: "video/mp4", Version: 1, Size: 50 << 20, Presented: true})
	st := pageStateOf(a).states["a-frontend"]
	st.md.OnLink("/Users/me/passkey/out/demo.mp4")
	tt.Frame()
	if got := a.Router.Path(); got != "/deliverables/d-demo" {
		t.Fatalf("the MP4 path went to %q", got)
	}
	tt.Frame()
	found := false
	for _, s := range tt.Texts() {
		if strings.Contains(s, "Plays in the system's player") {
			found = true
		}
		if strings.Contains(s, "No such page") {
			t.Fatal("the missing page shows")
		}
	}
	if !found {
		t.Errorf("no video viewer: %q", tt.Texts())
	}
}

// A path no page answers shows so, with a way back.
func TestNoSuchPage(t *testing.T) {
	a, _ := newApp(t, "/session/a-lead", false)
	tt := ui.NewTester(a.View, 1440, 900)
	tt.Frame()
	a.Go("/Users/me/x.mp4")
	tt.Frame()
	if err := tt.Click("Back"); err != nil {
		t.Fatalf("no way back: %v %q", err, tt.Texts())
	}
	tt.Frame()
	if got := a.Router.Path(); got != "/session/a-lead" {
		t.Errorf("back to %q", got)
	}
}
