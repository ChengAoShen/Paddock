package team

import (
	"net/http"
	"os"
	"path/filepath"
	"testing"

	"paddock/internal/store"
)

// A file a tool wrote is recorded as "auto"; presenting it afterwards
// with the same content marks that version presented instead of doing
// nothing.
func TestPresentAfterWrite(t *testing.T) {
	e := newEnv(t)
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "report.md"), []byte("# Report"), 0o644)
	e.put(t, store.Session{ID: "s1", Dir: dir})
	row := e.row(t, "s1")
	e.h.detectDeliverables(row, store.Block{Paths: []string{"report.md"}}, nil)
	ds, _ := e.h.db.Deliverables("", "s1")
	if len(ds) != 1 || ds[0].Versions[0].Source != "auto" || ds[0].Versions[0].PresentedBy != "" {
		t.Fatalf("after write %+v", ds)
	}
	if _, err := e.h.present(row, "report.md", "", "Report", "present"); err != nil {
		t.Fatal(err)
	}
	ds, _ = e.h.db.Deliverables("", "s1")
	v := ds[0].Versions[0]
	if len(ds) != 1 || ds[0].Latest != 1 || v.Source != "present" || v.PresentedBy != "s1" || v.Presented.IsZero() || ds[0].Title != "Report" {
		t.Fatalf("after present %+v", ds)
	}
	// Writing it again unchanged does not turn it back into "auto".
	e.h.detectDeliverables(row, store.Block{Paths: []string{"report.md"}}, nil)
	ds, _ = e.h.db.Deliverables("", "s1")
	if ds[0].Versions[0].Source != "present" || ds[0].Latest != 1 {
		t.Errorf("after rewrite %+v", ds[0].Versions)
	}
}

// Files in dependency, hidden, cache and build folders are not picked up
// by themselves; presenting one still works.
func TestDetectSkipsNoise(t *testing.T) {
	e := newEnv(t)
	dir := filepath.Join(t.TempDir(), "work")
	paths := []string{"node_modules/pkg/README.md", ".cache/tmp.md", "dist/index.html", "build/a.html", "target/doc.html",
		".venv/x.md", "__pycache__/a.svg", ".git/x.md", "sub/.hidden/y.png", ".notes.md", "docs/guide.md", "out/chart.png"}
	for _, p := range paths {
		full := filepath.Join(dir, p)
		os.MkdirAll(filepath.Dir(full), 0o755)
		os.WriteFile(full, []byte(p), 0o644)
	}
	e.put(t, store.Session{ID: "s1", Dir: dir})
	row := e.row(t, "s1")
	e.h.detectDeliverables(row, store.Block{Paths: paths}, nil)
	ds, _ := e.h.db.Deliverables("", "s1")
	got := map[string]bool{}
	real, _ := filepath.EvalSymlinks(dir)
	for _, d := range ds {
		r, _ := filepath.Rel(real, d.Path)
		got[filepath.ToSlash(r)] = true
	}
	if len(got) != 2 || !got["docs/guide.md"] || !got["out/chart.png"] {
		t.Errorf("recorded %v", got)
	}
	if _, err := e.h.present(row, "dist/index.html", "", "", "present"); err != nil {
		t.Fatal(err)
	}
	if ds, _ = e.h.db.Deliverables("", "s1"); len(ds) != 3 {
		t.Errorf("present of a build file: %d", len(ds))
	}
	// A session folder that is itself under a dot folder is not noise.
	if noise("/u/.paddock/worktrees/w", "/u/.paddock/worktrees/w/out/a.png") {
		t.Error("worktree under a dot folder")
	}
}

// Over the API: the list shows presented ones apart from the rest, marks
// a file that is gone, and PATCH renames and removes without touching
// the file.
func TestDeliverablesAPI(t *testing.T) {
	e := newEnv(t)
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "report.md"), []byte("# Report"), 0o644)
	os.WriteFile(filepath.Join(dir, "gone.md"), []byte("# Gone"), 0o644)
	os.WriteFile(filepath.Join(dir, "notes.md"), []byte("notes"), 0o644)
	e.put(t, store.Session{ID: "s1", Dir: dir})
	row := e.row(t, "s1")
	for _, p := range []string{"report.md", "gone.md"} {
		if _, err := e.h.present(row, p, "", "", "present"); err != nil {
			t.Fatal(err)
		}
	}
	e.h.detectDeliverables(row, store.Block{Paths: []string{"notes.md"}}, nil)
	os.Remove(filepath.Join(dir, "gone.md"))

	var list []store.Deliverable
	e.get(t, "/v1/deliverables?show=presented", &list)
	if len(list) != 2 {
		t.Fatalf("presented %+v", list)
	}
	byName := map[string]store.Deliverable{}
	for _, d := range list {
		byName[d.Name()] = d
	}
	if !byName["gone.md"].Missing || byName["report.md"].Missing || byName["report.md"].Type != "doc" {
		t.Errorf("missing marks %+v", list)
	}
	e.get(t, "/v1/deliverables?show=other", &list)
	if len(list) != 1 || list[0].Name() != "notes.md" || list[0].Presented {
		t.Errorf("other %+v", list)
	}
	e.get(t, "/v1/deliverables?q=REP", &list)
	if len(list) != 1 || list[0].Name() != "report.md" {
		t.Errorf("q %+v", list)
	}
	if res, err := http.Get(e.api.URL + "/v1/deliverables?sort=size"); err != nil || res.StatusCode != 400 {
		t.Errorf("unknown sort: %v %v", res.StatusCode, err)
	}

	id := byName["report.md"].ID
	var got store.Deliverable
	e.patch(t, "/v1/deliverables/"+id, map[string]any{"label": "Weekly report"}, &got)
	if got.Name() != "Weekly report" {
		t.Errorf("rename %+v", got)
	}
	e.patch(t, "/v1/deliverables/"+id, map[string]any{"hidden": true}, &got)
	e.get(t, "/v1/deliverables?show=presented", &list)
	if len(list) != 1 || list[0].ID == id {
		t.Errorf("after remove %+v", list)
	}
	e.get(t, "/v1/deliverables?hidden=1&show=presented", &list)
	if len(list) != 2 {
		t.Errorf("hidden=1 %+v", list)
	}
	if b, err := os.ReadFile(filepath.Join(dir, "report.md")); err != nil || string(b) != "# Report" {
		t.Errorf("file touched: %q %v", b, err)
	}
	if code := e.patchStatus(t, "/v1/deliverables/d_nope", map[string]any{"hidden": true}); code != 404 {
		t.Errorf("unknown id: %d", code)
	}
}
