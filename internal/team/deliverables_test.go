package team

import (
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
