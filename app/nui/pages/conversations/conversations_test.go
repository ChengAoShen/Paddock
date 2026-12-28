package conversations

import (
	"context"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/client/sample"
	"paddock/app/nui"
	"paddock/app/nui/nuitest"
	"paddock/internal/config/hometest"
)

func TestMain(m *testing.M) {
	nui.SyncReads = true
	os.Exit(hometest.Run(m))
}

func open(t *testing.T, src client.Source, path string) (*nui.App, *ui.Tester) {
	t.Helper()
	a, _ := nuitest.App(t, src, "en", path)
	return a, nuitest.Window(t, a.View, 1440, 1000)
}

func onPhone(t *testing.T, src client.Source, lang string) (*nui.App, *ui.Tester) {
	t.Helper()
	a, _ := nuitest.App(t, src, lang, "/sessions", nui.Platform{Sample: true, Phone: true, ShellVersion: "test"})
	return a, nuitest.Window(t, a.PhoneView("/sessions"), 402, 3000)
}

// row is a conversation's button in the page (not the sidebar's).
func row(t *testing.T, tt *ui.Tester, starts string) ui.AccessInfo {
	t.Helper()
	for _, x := range tt.AccessAll() {
		if x.Bounds.X > 200 && x.Role == ui.RoleButton && strings.HasPrefix(x.Name, starts) {
			return x
		}
	}
	t.Fatalf("no row %q in %q", starts, tt.Texts())
	return ui.AccessInfo{}
}

// A computer's page is the search and the list; what waits for the person
// is the reports page's and the board's, not said again here.
func TestList(t *testing.T) {
	a, tt := open(t, sample.New(false), "/sessions")
	if u := tt.Untracked(); len(u) != 0 {
		t.Errorf("read once: %v", u)
	}
	nuitest.Want(t, tt, "Not archived", "Archived", "Paddock", "Backend", "· 6 conversations under it")
	nuitest.Gone(t, tt, "Inbox", "Active")
	was := tt.Stats().Made
	a.Refresh()
	nuitest.Settle(tt)
	if n := tt.Stats().Made - was; n != 0 {
		t.Errorf("a read with nothing new made %d elements", n)
	}
	b := row(t, tt, "Claude Code Test runner").Bounds
	tt.ClickAt(ui.Point{X: b.X + b.W/3, Y: b.Y + b.H/2})
	nuitest.Settle(tt)
	if p := a.Router.Path(); !strings.HasPrefix(p, "/session/") {
		t.Errorf("a click went to %s", p)
	}
}

// The search and the dropdowns narrow the list; Clear filters shows all.
func TestFilters(t *testing.T) {
	a, tt := open(t, sample.New(false), "/sessions")
	all := client.RowsFromWorkspace(a.Workspace(), client.ConvFilter{}, "")
	count := func() string {
		for _, s := range tt.Texts() {
			if n, _, ok := strings.Cut(s, " conversation"); ok && len(n) < 4 {
				return s
			}
		}
		return ""
	}
	first := count()
	nuitest.Click(t, tt, "Machine")
	nuitest.Click(t, tt, "build-server")
	tt.Key(0, ui.KeyEscape)
	nuitest.Settle(tt)
	if f := stateOf(a).f.Peek(); f.device != "build-server" {
		t.Errorf("machine %+v", f)
	}
	if now := count(); now == first || len(all) == 0 {
		t.Errorf("one machine's: %q of %q", now, first)
	}
	nuitest.Click(t, tt, "Clear filters")
	if now := count(); now != first {
		t.Errorf("cleared: %q, was %q", now, first)
	}
	stateOf(a).q.Set("no such words anywhere")
	nuitest.Settle(tt)
	nuitest.Want(t, tt, "No conversations match")
	nuitest.Click(t, tt, "Clear filters")
	nuitest.Click(t, tt, "Archived")
	if f := stateOf(a).f.Peek(); f.arch != "only" {
		t.Errorf("archived: %+v", f)
	}
}

// A right-click on a conversation's row opens the menu its "⋯" opens.
func TestRowMenu(t *testing.T) {
	_, tt := open(t, sample.New(false), "/sessions")
	b := row(t, tt, "Claude Code Test runner").Bounds
	tt.RightClickAt(ui.Point{X: b.X + b.W/3, Y: b.Y + b.H/2})
	nuitest.Settle(tt)
	nuitest.Want(t, tt, "Rename…", "Export…")
}

// A phone has the Secretary Bot above the project tree; the filters are a
// sheet, which a refresh leaves open, and a line says they are on.
func TestPhone(t *testing.T) {
	a, tt := onPhone(t, sample.New(false), "en")
	nuitest.Want(t, tt, "Secretary Bot", "Research", "Passkey sign-in for the web app", "Round 2")
	nuitest.Gone(t, tt, "Needs you", "Import external conversations") // the Board's, a computer's
	nuitest.Click(t, tt, "Filters", "Status", "Done")
	a.Refresh()
	nuitest.Settle(tt)
	nuitest.Want(t, tt, "Not archived", "Any time")
	nuitest.Click(t, tt, "Close")
	nuitest.Want(t, tt, "Only Done")
	nuitest.Gone(t, tt, "Secretary Bot")
	nuitest.Click(t, tt, "Clear filters")
	nuitest.Want(t, tt, "Secretary Bot")
	if f := stateOf(a).f.Peek(); f != (filters{}) {
		t.Errorf("cleared: %+v", f)
	}
}

// Every row and button of the page is a finger high and inside the narrowest
// phone, the tree's and a search's.
func TestPhoneTargets(t *testing.T) {
	m := sample.New(false)
	a, _ := nuitest.App(t, m, "zh", "/sessions", nui.Platform{Sample: true, Phone: true, NoSampleChip: true, ShellVersion: "test"})
	tt := nuitest.Window(t, a.PhoneView("/sessions"), 360, 1400)
	check := func(what string) {
		n := 0
		for _, e := range tt.AccessAll() {
			if e.Role != ui.RoleButton || e.Bounds.H == 0 || e.Bounds.Y+e.Bounds.H >= 1400 { // cut at the window
				continue
			}
			n++
			if b := e.Bounds; b.H < nui.PhoneTap || b.X < 0 || b.X+b.W > 360 {
				t.Errorf("%s: %q is %v", what, e.Name, b)
			}
		}
		if n < 5 {
			t.Errorf("%s: %d buttons", what, n)
		}
	}
	check("tree")
	stateOf(a).f.Set(filters{arch: "all"})
	nuitest.Settle(tt)
	check("list")
}

// The conversations stand under their projects, each named once by its
// head; a press on it folds its own and leaves the others, searched or not.
func TestByProject(t *testing.T) {
	a, tt := open(t, sample.New(false), "/sessions")
	count := map[string]int{}
	for _, r := range client.RowsFromWorkspace(a.Workspace(), client.ConvFilter{}, "") {
		count[r.ProjectName]++
	}
	if len(count) < 2 {
		t.Fatal("the sample has one project")
	}
	es := entries(a.Workspace(), client.RowsFromWorkspace(a.Workspace(), client.ConvFilter{}, ""), nil)
	seen := map[string]bool{}
	for _, e := range es {
		if e.head == "" {
			continue
		}
		if seen[e.head] || e.n != count[e.head] {
			t.Errorf("%s: %d of %d, seen %v", e.head, e.n, count[e.head], seen[e.head])
		}
		seen[e.head] = true
	}
	first := es[0].head
	b := row(t, tt, first).Bounds
	was := row(t, tt, es[1].row.ProgramName).Bounds.Y
	tt.ClickAt(ui.Point{X: b.X + 60, Y: b.Y + b.H/2})
	nuitest.Settle(tt)
	if !stateOf(a).folded.Peek()[es[0].group] {
		t.Fatalf("%s did not fold", first)
	}
	next := ""
	for _, e := range es[1:] {
		if e.head != "" {
			next = e.head
			break
		}
	}
	if y := row(t, tt, next).Bounds.Y; y > was+20 {
		t.Errorf("%s is at %v, the folded rows' room is still there (%v)", next, y, was)
	}
	stateOf(a).f.Set(filters{arch: "all"})
	nuitest.Settle(tt)
	row(t, tt, next)
}

// In a project a conversation stands under its parent, or the one it was
// forked from, a step in; one whose parent is not in the list (a search)
// stands by itself, none is lost, and a folded one hides all under it.
func TestNested(t *testing.T) {
	rows := []client.ConversationRow{{ID: "leaf", ParentID: "mid"}, {ID: "alone"}, {ID: "fork", Origin: "root"}, {ID: "mid", ParentID: "root", Origin: "delegate"},
		{ID: "root"}, {ID: "stray", ParentID: "elsewhere"}, {ID: "x", ParentID: "y"}, {ID: "y", ParentID: "x"}}
	show := func(folded map[string]bool) string {
		out := ""
		for _, e := range entries(&client.Workspace{}, rows, folded)[1:] {
			out += fmt.Sprintf("%s%d ", e.row.ID, e.depth)
		}
		return out
	}
	if got := show(nil); !strings.HasPrefix(got, "root0 fork1 mid1 leaf2 alone0 stray0 ") || !strings.Contains(got, "x") || !strings.Contains(got, "y") {
		t.Errorf("tree %q", got)
	}
	if got := show(map[string]bool{"root": true}); !strings.HasPrefix(got, "root0 alone0 stray0 ") {
		t.Errorf("folded %q", got)
	}
}

// A row says the agent's name as the sidebar has it, then what it is about:
// not twice, and not for one that stands under its parent.
func TestRowNameAndTitle(t *testing.T) {
	nuitest.SetLang(t, "zh")
	r := client.ConversationRow{Name: "主控", Role: client.RoleLead, Title: "Fix add", ProjectName: "web", Origin: "team"}
	for _, c := range []struct {
		e           entry
		name, about string
	}{
		{entry{row: r}, "负责人", "Fix add"},
		{entry{row: r, name: "负责人 2"}, "负责人 2", "Fix add"},
		{entry{row: r, depth: 1}, "负责人", ""},
		{entry{row: client.ConversationRow{Name: "Forev", Title: "Forev"}}, "Forev", ""},
		{entry{row: client.ConversationRow{Name: "Lead", Title: "web", ProjectName: "web"}}, "负责人", ""},
	} {
		if name, about := c.e.title(); name != c.name || about != c.about {
			t.Errorf("%+v: %q, %q", c.e, name, about)
		}
	}
}

// An origin that names how a conversation began, not the one it was forked
// from, is no place: a real list read "分叉自 handoff".
func TestWhere(t *testing.T) {
	nuitest.SetLang(t, "en")
	w := &client.Workspace{Agents: []client.Agent{{ID: "a1", Name: "Boss", TaskID: "t1"}, {ID: "a2", Name: "calc", ParentID: "a1", Origin: "delegate"}},
		Tasks: []client.Task{{ID: "t1", Title: "walk team"}}}
	if got := where(client.ConversationRow{ID: "a2", ParentID: "a1", Origin: "delegate"}, w); got != "Under Boss" {
		t.Errorf("delegate: %q", got)
	}
	if got := where(client.ConversationRow{ID: "a3", Origin: "a1"}, w); got != "Forked from Boss" {
		t.Errorf("fork: %q", got)
	}
}

// ── The import ──────────────────────────────────────────────

// remoteHub is the sample workspace as a remote Hub's.
type remoteHub struct{ *sample.Mock }

func (remoteHub) Kind() string { return "hub" }

// The import sheet says whose histories it lists: a remote Hub's are its
// machine's, not this computer's.
func TestImportSaysWhichMachine(t *testing.T) {
	const line = "Conversations found on Studio Mac"
	_, tt := open(t, sample.New(false), "/sessions?import=1")
	nuitest.Want(t, tt, "Select all")
	nuitest.Gone(t, tt, line)
	_, tt = open(t, remoteHub{sample.New(false)}, "/sessions?import=1")
	nuitest.Want(t, tt, line)
}

// noHistories is a machine whose agents have no conversations of their own.
type noHistories struct{ *sample.Mock }

func (noHistories) Importable(context.Context) ([]client.ImportCandidate, error) { return nil, nil }

// With nothing to import the sheet says so, and does not open again.
func TestImportNothing(t *testing.T) {
	a, tt := open(t, noHistories{sample.New(false)}, "/sessions?import=1")
	nuitest.Want(t, tt, "Nothing new to import")
	if a.Router.Query("import") != "" {
		t.Error("it would open again")
	}
}

// manyHistories is a machine with 120 conversations to import, whose
// import stops in the third batch.
type manyHistories struct {
	*sample.Mock
	batches int
}

func (m *manyHistories) Importable(context.Context) ([]client.ImportCandidate, error) {
	out := make([]client.ImportCandidate, 120)
	for i := range out {
		out[i] = client.ImportCandidate{ID: fmt.Sprintf("claude:%03d", i), Program: "claude", ProgramName: "Claude Code", Icon: "claude",
			Path: fmt.Sprintf("/h/%03d.jsonl", i), Dir: "/work/p", Title: fmt.Sprintf("Question number %03d", i), Size: 2048, Updated: time.Now()}
	}
	return out, nil
}

func (m *manyHistories) ImportBatched(ctx context.Context, ids []string, progress client.ImportProgress) ([]string, error) {
	var got []string
	for i := 0; i < len(ids); i += client.ImportBatchSize {
		m.batches++
		if m.batches == 3 {
			return got, &client.ImportStopped{Done: len(got), Total: len(ids), Imported: len(got), Err: errors.New("Client.Timeout exceeded")}
		}
		for _, id := range ids[i:min(i+client.ImportBatchSize, len(ids))] {
			got = append(got, "s-"+id)
		}
		progress(len(got), len(ids))
	}
	return got, nil
}

// An import of 120 that stops after 20 says so at the top of the dialog,
// above the long list, with how far it got; the 20 stay imported.
func TestImportStoppedHalfwayShowsAtTop(t *testing.T) {
	_, tt := open(t, &manyHistories{Mock: sample.New(false)}, "/sessions?import=1")
	nuitest.Click(t, tt, "Select all", "Import 120")
	i := slices.IndexFunc(tt.Texts(), func(s string) bool { return strings.HasPrefix(s, "Imported 20 of 120 before it stopped") })
	if i < 0 {
		t.Fatalf("no 'stopped' line: %q", tt.Texts()[:40])
	}
	first, ok := tt.Find("Question number 000")
	for _, line := range []string{tt.Texts()[i], "It took too long to answer. Check the network and try again."} {
		if at, found := tt.Find(line); !ok || !found || at.Y >= first.Y {
			t.Errorf("%q is not above the list (y=%v, first row y=%v)", line, at.Y, first.Y)
		}
	}
	// What the two batches imported stays imported: the page tells so.
	nuitest.Want(t, tt, "Imported 20 conversations.")
}

// The page's states in Chinese, on a computer and a phone; pictures with
// NUI_SHOTS=<dir>.
func TestConversationsShots(t *testing.T) {
	for _, x := range []struct {
		name, path string
		w, h       float32
		click      []string
	}{
		{"conv", "/sessions", 1440, 1300, nil}, {"conv-1000", "/sessions", 1000, 900, nil}, {"conv-520", "/sessions", 520, 900, nil},
		{"conv-import", "/sessions?import=1", 1440, 1000, nil}, {"conv-phone", "/sessions", 402, 1700, nil},
		{"conv-phone-flat", "/sessions", 402, 1700, []string{"Filters"}},
	} {
		t.Run(x.name, func(t *testing.T) {
			phone := x.w == 402
			a, _ := nuitest.App(t, sample.New(false), "zh", x.path, nui.Platform{Sample: true, Phone: phone, ShellVersion: "test"})
			view := a.View
			if phone {
				view = a.PhoneView(x.path)
			}
			tt := nuitest.Window(t, view, x.w, x.h)
			for _, c := range x.click {
				nuitest.Click(t, tt, nui.T(c))
			}
			nuitest.Shot(t, tt, os.Getenv("NUI_SHOTS"), x.name)
		})
	}
}
