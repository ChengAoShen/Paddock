package sample

import (
	"context"
	"slices"
	"testing"

	"paddock/app/client"
)

func projectNames(w *client.Workspace) []string {
	var out []string
	for _, p := range w.Projects {
		n := p.Name
		if p.Gone {
			n += " (gone)"
		}
		if p.Away {
			n += " (away)"
		}
		out = append(out, n)
	}
	slices.Sort(out)
	return out
}

// The sample keeps the same rule: a project whose conversations are all
// archived leaves the list; a project marked gone says so.
func TestMockProjectsFollowArchive(t *testing.T) {
	m := New(false)
	ctx := context.Background()
	w, _ := m.Workspace(ctx)
	if len(w.Projects) < 2 {
		t.Fatalf("sample projects %v", projectNames(w))
	}
	p := w.Projects[0]
	n := len(w.Projects)
	if err := client.RemoveProject(ctx, m, p.ID); err != nil {
		t.Fatal(err)
	}
	w, _ = m.Workspace(ctx)
	if len(w.Projects) != n-1 || slices.ContainsFunc(w.Projects, func(x client.Project) bool { return x.ID == p.ID }) {
		t.Fatalf("after remove: %v", projectNames(w))
	}
	rows, err := m.List(ctx, client.ConvFilter{Archived: "only"}, "")
	if err != nil || len(rows) == 0 {
		t.Fatalf("archived rows %d, %v: the archive must keep them", len(rows), err)
	}
	m.SetProjectFolder(w.Projects[0].ID, "gone")
	w, _ = m.Workspace(ctx)
	if !w.Projects[0].Gone {
		t.Fatal("gone mark lost")
	}
}
