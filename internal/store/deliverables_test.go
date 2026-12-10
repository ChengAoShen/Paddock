package store

import (
	"errors"
	"strings"
	"testing"
)

// The list shows what agents presented apart from the rest; filters by
// project, program and type; finds by name; sorts.
func TestListDeliverables(t *testing.T) {
	s := open(t)
	pr, err := s.ProjectFor("/r/web")
	if err != nil {
		t.Fatal(err)
	}
	s.PutSession(Session{ID: "a", Agent: "claude", Repo: "/r/web"})
	s.PutSession(Session{ID: "b", Agent: "codex", Device: "studio"})
	add := func(sess, path, title, kind, src string) {
		if _, _, err := s.AddDeliverable(Deliverable{Team: "t", Session: sess, Path: path, Title: title, Kind: kind}, Version{Hash: path, Source: src}); err != nil {
			t.Fatal(err)
		}
	}
	add("a", "/w/report.md", "Zeta report", "markdown", "present")
	add("a", "/w/data.csv", "", "file", "present")
	add("b", "/w/shot.png", "Alpha shot", "image", "auto")
	add("b", "/w/main.go", "", "file", "auto")
	names := func(f DeliverableFilter) string {
		t.Helper()
		ds, err := s.ListDeliverables(f)
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, d := range ds {
			out = append(out, d.Name())
		}
		return strings.Join(out, ",")
	}
	for _, c := range []struct {
		f    DeliverableFilter
		want string
	}{
		{DeliverableFilter{Show: "presented"}, "data.csv,Zeta report"},
		{DeliverableFilter{Show: "other"}, "main.go,Alpha shot"},
		{DeliverableFilter{Project: pr.ID}, "data.csv,Zeta report"},
		{DeliverableFilter{Agent: "codex"}, "main.go,Alpha shot"},
		{DeliverableFilter{Type: "data"}, "data.csv"},
		{DeliverableFilter{Type: "code"}, "main.go"},
		{DeliverableFilter{Query: "ZETA"}, "Zeta report"},
		{DeliverableFilter{Sort: "name"}, "Alpha shot,data.csv,main.go,Zeta report"},
		{DeliverableFilter{Sort: "type"}, "main.go,data.csv,Zeta report,Alpha shot"},
	} {
		if got := names(c.f); got != c.want {
			t.Errorf("%+v: %q, want %q", c.f, got, c.want)
		}
	}
	if ds, _ := s.ListDeliverables(DeliverableFilter{Session: "b"}); len(ds) != 2 || ds[0].Device != "studio" || ds[0].Presented {
		t.Errorf("b: %+v", ds)
	}
	if ds, _ := s.ListDeliverables(DeliverableFilter{Session: "a"}); ds[0].Project != pr.ID || !ds[0].Presented {
		t.Errorf("a: %+v", ds[0])
	}
	if _, err := s.ListDeliverables(DeliverableFilter{Sort: "size"}); err == nil {
		t.Error("unknown sort taken")
	}
}

// Renaming keeps the agent's title and the file; a removed one leaves the
// list until put back, or presented again with new content.
func TestEditDeliverable(t *testing.T) {
	s := open(t)
	d, _, _ := s.AddDeliverable(Deliverable{Team: "t", Path: "/w/r.md", Title: "Report"}, Version{Hash: "1", Source: "present"})
	name := "My report"
	got, err := s.EditDeliverable(d.ID, DeliverableEdit{Label: &name})
	if err != nil || got.Name() != "My report" || got.Title != "Report" || got.Path != "/w/r.md" {
		t.Fatalf("rename %+v %v", got, err)
	}
	// The agent presenting it again with a new title keeps the given name.
	got, _, _ = s.AddDeliverable(Deliverable{Team: "t", Path: "/w/r.md", Title: "Report v2"}, Version{Hash: "1", Source: "present"})
	if got.Name() != "My report" {
		t.Errorf("after present: %q", got.Name())
	}
	yes, no := true, false
	if _, err := s.EditDeliverable(d.ID, DeliverableEdit{Hidden: &yes}); err != nil {
		t.Fatal(err)
	}
	if ds, _ := s.ListDeliverables(DeliverableFilter{}); len(ds) != 0 {
		t.Errorf("hidden listed: %+v", ds)
	}
	if ds, _ := s.ListDeliverables(DeliverableFilter{Hidden: true}); len(ds) != 1 || !ds[0].Hidden {
		t.Errorf("asked for hidden: %+v", ds)
	}
	s.EditDeliverable(d.ID, DeliverableEdit{Hidden: &no})
	if ds, _ := s.ListDeliverables(DeliverableFilter{}); len(ds) != 1 {
		t.Errorf("put back: %+v", ds)
	}
	s.EditDeliverable(d.ID, DeliverableEdit{Hidden: &yes})
	s.AddDeliverable(Deliverable{Team: "t", Path: "/w/r.md"}, Version{Hash: "auto2", Source: "auto"})
	if ds, _ := s.ListDeliverables(DeliverableFilter{}); len(ds) != 0 {
		t.Error("a tool's write brought it back")
	}
	s.AddDeliverable(Deliverable{Team: "t", Path: "/w/r.md"}, Version{Hash: "3", Source: "present"})
	if ds, _ := s.ListDeliverables(DeliverableFilter{}); len(ds) != 1 {
		t.Error("presented anew: still hidden")
	}
	empty := ""
	if got, _ := s.EditDeliverable(d.ID, DeliverableEdit{Label: &empty}); got.Name() != "Report v2" {
		t.Errorf("label cleared: %q", got.Name())
	}
	if _, err := s.EditDeliverable("d_nope", DeliverableEdit{Label: &name}); !errors.Is(err, ErrNotFound) {
		t.Errorf("unknown: %v", err)
	}
}

func TestListDeliverablesExcludesTurnDiffs(t *testing.T) {
	s := open(t)
	for _, tc := range []struct {
		path, url, kind, source string
	}{
		{url: "diff://s", kind: "diff", source: "auto"},
		{path: "/w/fix.patch", kind: "file", source: "present"},
		{path: "/w/fix.diff", kind: "diff", source: "message"},
		{url: "https://example.test/fix.diff", kind: "url", source: "publish"},
	} {
		d := Deliverable{Team: "t", Session: "s", Path: tc.path, URL: tc.url, Kind: tc.kind}
		if _, _, err := s.AddDeliverable(d, Version{Hash: "content", Source: tc.source}); err != nil {
			t.Fatal(err)
		}
	}
	for _, f := range []DeliverableFilter{{Team: "t"}, {Session: "s", Hidden: true}, {Show: "presented"}, {Show: "other"}} {
		ds, err := s.ListDeliverables(f)
		if err != nil {
			t.Fatal(err)
		}
		want := 3
		if f.Show == "other" {
			want = 0
		}
		if len(ds) != want {
			t.Errorf("%+v: got %+v, want %d deliverables", f, ds, want)
		}
		for _, d := range ds {
			if d.URL == "diff://s" {
				t.Errorf("%+v: listed legacy turn diff", f)
			}
		}
	}
}

func TestTypeOf(t *testing.T) {
	for _, c := range []struct{ path, url, kind, want string }{
		{"/a/x.md", "", "markdown", "doc"}, {"/a/x.pdf", "", "pdf", "doc"}, {"/a/notes.txt", "", "file", "doc"},
		{"/a/x.patch", "", "file", "code"}, {"", "diff://s", "diff", "code"}, {"/a/main.go", "", "file", "code"},
		{"/a/x.png", "", "image", "image"}, {"", "tool://s/c/0", "image", "image"},
		{"/a/t.csv", "", "file", "data"}, {"/a/t.xlsx", "", "file", "data"},
		{"/a/p.html", "", "html", "web"}, {"", "https://x.dev", "url", "web"},
		{"/a/blob.bin", "", "file", "other"}, {"/a/Dockerfile", "", "file", "code"},
	} {
		if got := TypeOf(Deliverable{Path: c.path, URL: c.url, Kind: c.kind}); got != c.want {
			t.Errorf("%s%s: %s, want %s", c.path, c.url, got, c.want)
		}
	}
}

// Delivering unchanged content again upgrades its source when it is
// presented (and records who and when); a lesser source never downgrades.
func TestDeliverableUpgrade(t *testing.T) {
	s := open(t)
	d := Deliverable{Team: "t", Session: "a", Path: "/w/r.md", Kind: "markdown"}
	if _, added, _ := s.AddDeliverable(d, Version{Hash: "h", Source: "auto"}); !added {
		t.Fatal("first")
	}
	got, changed, err := s.AddDeliverable(d, Version{Hash: "h", Source: "message", PresentedBy: "a"})
	if err != nil || !changed || got.Latest != 1 || got.Versions[0].Source != "message" || got.Versions[0].Presented.IsZero() {
		t.Fatalf("message %+v %v %v", got, changed, err)
	}
	got, changed, _ = s.AddDeliverable(d, Version{Hash: "h", Source: "present", PresentedBy: "a"})
	if !changed || got.Latest != 1 || got.Versions[0].Source != "present" || got.Versions[0].PresentedBy != "a" {
		t.Fatalf("present %+v", got)
	}
	for _, src := range []string{"auto", "message", "present"} {
		if got, changed, _ = s.AddDeliverable(d, Version{Hash: "h", Source: src}); changed || got.Versions[0].Source != "present" {
			t.Errorf("%s again: changed %v, %+v", src, changed, got.Versions[0])
		}
	}
}

// The list leaves out the deliverables of archived conversations and of
// those in the bin, unless that conversation is asked for.
func TestDeliverablesHiddenConversations(t *testing.T) {
	s := open(t)
	for _, id := range []string{"live", "old", "gone"} {
		if err := s.PutSession(Session{ID: id, Agent: "claude"}); err != nil {
			t.Fatal(err)
		}
		s.AddDeliverable(Deliverable{Team: "t", Session: id, Path: "/w/" + id + ".md"}, Version{Hash: id})
	}
	s.AddDeliverable(Deliverable{Team: "t", Path: "/w/nobody.md"}, Version{Hash: "n"})
	if err := s.SetArchived([]string{"old"}, true); err != nil {
		t.Fatal(err)
	}
	if err := s.SoftDelete([]string{"gone"}); err != nil {
		t.Fatal(err)
	}
	list, _ := s.Deliverables("t", "")
	if len(list) != 2 {
		t.Errorf("list %+v", list)
	}
	for _, d := range list {
		if d.Session == "old" || d.Session == "gone" {
			t.Errorf("listed %s", d.Session)
		}
	}
	if one, _ := s.Deliverables("", "old"); len(one) != 1 {
		t.Errorf("asked for the archived one: %d", len(one))
	}
}
