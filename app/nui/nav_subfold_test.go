package nui_test

import (
	"context"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/client/sample"
	"paddock/app/nui"
)

// subSample is the sample with three "Explore" sub-agents the lead's
// program spawned (the sample's one and two more).
type subSample struct{ *sample.Mock }

func (s subSample) Workspace(ctx context.Context) (*client.Workspace, error) {
	w, err := s.Mock.Workspace(ctx)
	if w == nil {
		return w, err
	}
	for i := range w.Agents {
		if w.Agents[i].ID == "a-explore" {
			for j := 2; j <= 3; j++ {
				x := w.Agents[i]
				x.ID = "a-explore-" + strconv.Itoa(j)
				w.Agents = append(w.Agents, x)
			}
			break
		}
	}
	return w, err
}

func subApp(t *testing.T, m *sample.Mock, start string) (*nui.App, *ui.Tester) {
	t.Helper()
	client.SetLanguage("en", true)
	nui.SetLang("en")
	b := nui.NewSourceBackend(subSample{m}, nui.Platform{Sample: true, ShellVersion: "test"})
	a := nui.New(b, nui.Options{Start: start, Sync: true})
	t.Cleanup(func() { a.Close(); b.Close() })
	tt := tester(t, a.View, 1440, 900)
	for range 4 {
		tt.Frame()
	}
	return a, tt
}

// Same-named sub-agents a member's program spawned fold into one
// "Explore ×3" row; clicking it opens the member's conversation with the
// most pressing one's beside it (its own, read-only).
func TestSidebarFoldsProgramSubagents(t *testing.T) {
	a, tt := subApp(t, sample.New(false), "/session/a-lead")
	if !tt.HasText("Explore ×3") {
		t.Fatalf("no folded row: %q", tt.Texts())
	}
	for _, s := range tt.Texts() {
		if s == "Explore" {
			t.Fatalf("a single Explore row is shown beside the fold: %q", tt.Texts())
		}
	}
	if !tt.HasText("Test runner") {
		t.Fatalf("a lone sub-agent lost its row: %q", tt.Texts())
	}
	if err := tt.Click("Explore ×3"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	// Without the session page (nui.OpenSubAgent) its parent's, asked to
	// show the sub-agent's card.
	if p, sub := a.Router.Path(), a.SubSeek("a-lead"); p != "/session/a-lead" || !strings.HasPrefix(sub, "a-explore") {
		t.Fatalf("the fold opened %q at %q, not one of its sub-agents", p, sub)
	}
}

// The Secretary Bot is the tree's first row, above the projects, and
// opens its conversation; it is not also a row under a project.
func TestSidebarSecretaryRow(t *testing.T) {
	m := sample.New(false)
	m.SetSecretary(true)
	a, tt := subApp(t, m, "/quotas") // a page that does not name it
	texts := tt.Texts()
	head := slices.Index(texts, "Projects")
	if head < 0 {
		t.Fatalf("no Projects head: %q", texts)
	}
	// One row: its label, its mark's and its name; a team row would add
	// as many again.
	if n := strings.Count(strings.Join(texts[head:], "\n")+"\n", "Secretary Bot\n"); n == 0 || n > 3 {
		t.Fatalf("Secretary Bot in the tree %d times: %q", n, texts[head:])
	}
	sec, _ := tt.Find("Secretary Bot")
	proj, _ := tt.Find("Projects")
	paddock, ok := tt.Find("Paddock")
	if sec.Y < proj.Y || !ok || paddock.Y < sec.Y {
		t.Fatalf("the secretary row is not first in the tree: head %v, it %v, first project %v", proj, sec, paddock)
	}
	if err := tt.Click("Secretary Bot"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if p := a.Router.Path(); p != "/session/"+sample.MockSecretaryID {
		t.Fatalf("the secretary row opened %q", p)
	}
}
