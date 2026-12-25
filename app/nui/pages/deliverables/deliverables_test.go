package deliverables

import (
	"context"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/client/sample"
	"paddock/app/nui"
	"paddock/app/nui/deliverview"
	"paddock/app/nui/nuitest"
	"paddock/internal/config/hometest"
)

func TestMain(m *testing.M) {
	nui.SyncReads = true
	os.Exit(hometest.Run(m))
}

// linkSample adds a presented link and a tool's screenshot to the sample.
type linkSample struct{ *sample.Mock }

func (s linkSample) Workspace(ctx context.Context) (*client.Workspace, error) {
	w, err := s.Mock.Workspace(ctx)
	if w == nil {
		return w, err
	}
	cp := *w
	cp.Deliverables = append([]client.Deliverable{
		{ID: "d-link", TaskID: "t-passkey", SessionID: "a-lead", Agent: "Lead", Icon: "claudecode", Title: "Staging site", Kind: "url", Path: "https://staging.example.com", Version: 1, Created: time.Now().Add(-3 * time.Minute), Presented: true},
		{ID: "d-tool", TaskID: "t-passkey", SessionID: "a-lead", Agent: "Lead", Icon: "claudecode", Title: "Screenshot", Kind: "image", Path: "tool://a-lead/x/0", Version: 1, Created: time.Now().Add(-4 * time.Minute)},
	}, w.Deliverables...)
	return &cp, err
}

func open(t *testing.T, path string) (*nui.App, *ui.Tester) {
	t.Helper()
	a, _ := nuitest.App(t, linkSample{sample.New(false)}, "en", path)
	return a, nuitest.Window(t, a.View, 1440, 900)
}

func onPhone(t *testing.T, path string) (*nui.App, *ui.Tester) {
	t.Helper()
	a, _ := nuitest.App(t, linkSample{sample.New(false)}, "en", path, nui.Platform{Sample: true, Phone: true, ShellVersion: "test"})
	return a, nuitest.Window(t, a.PhoneView(path), 402, 1600)
}

// titles are the cards' as they show, by the workspace's own titles.
func titles(a *nui.App, tt *ui.Tester) []string {
	var out []string
	for _, d := range a.Workspace().Deliverables {
		if _, ok := tt.AccessByRole(ui.RoleButton, deliverview.Title(d)); ok {
			out = append(out, d.ID)
		}
	}
	slices.Sort(out)
	return out
}

// want are the deliverables that fit.
func want(a *nui.App, fits func(d client.Deliverable) bool) []string {
	var out []string
	for _, d := range a.Workspace().Deliverables {
		if client.ShownDeliverable(d, false) && fits(d) {
			out = append(out, d.ID)
		}
	}
	slices.Sort(out)
	return out
}

// By default only what agents presented shows; "Other files" adds what
// tools wrote; a file that is gone says so on its card. What the page is
// for is its title's tip.
func TestDefault(t *testing.T) {
	a, tt := open(t, "/deliverables")
	if u := tt.Untracked(); len(u) != 0 {
		t.Errorf("read once: %v", u)
	}
	if got, all := titles(a, tt), want(a, func(client.Deliverable) bool { return true }); !slices.Equal(got, all) || len(all) == 0 {
		t.Errorf("shows %v, want %v", got, all)
	}
	nuitest.Want(t, tt, "File gone")
	nuitest.Gone(t, tt, "Screenshot", "webauthn-notes.txt")
	head, _ := tt.AccessByRole(ui.RoleHeading, "Deliverables")
	for _, e := range tt.AccessAll() { // the page's, under the top bar's
		if e.Name == "Deliverables" && e.Bounds.X > 240 && e.Bounds.Y > 60 {
			head = e
			break
		}
	}
	nuitest.TipBesideRect(t, tt, head.Bounds, "Screenshots, documents and pages the agents shared")
	nuitest.Click(t, tt, "Other files")
	nuitest.Want(t, tt, "Screenshot", "webauthn-notes.txt")
	was := tt.Stats().Made
	a.Refresh()
	nuitest.Settle(tt)
	if n := tt.Stats().Made - was; n != 0 {
		t.Errorf("a read with nothing new made %d elements", n)
	}
}

// In Chinese the cards' kinds, the Hub's own titles and the ages are
// Chinese.
func TestChinese(t *testing.T) {
	a, _ := nuitest.App(t, linkSample{sample.New(false)}, "zh", "/deliverables")
	tt := nuitest.Window(t, a.View, 1440, 900)
	nuitest.Click(t, tt, "其他文件")
	nuitest.Want(t, tt, "图片", "文档", "网址", "截图", "3 分钟前", "3 个版本")
	nuitest.Gone(t, tt, "Agent 分享的截图、文档和页面", "Screenshot")
}

// The row's filters: type, project, conversation, name; sort by name.
func TestFilters(t *testing.T) {
	a, tt := open(t, "/deliverables")
	st := stateOf(a)
	check := func(what string, fits func(d client.Deliverable) bool) {
		t.Helper()
		nuitest.Settle(tt)
		if got, w := titles(a, tt), want(a, fits); !slices.Equal(got, w) {
			t.Errorf("%s: %v, want %v", what, got, w)
		}
	}
	for _, x := range types[:5] {
		nuitest.Click(t, tt, "Type", x.label)
		check(x.id, func(d client.Deliverable) bool { return client.DeliverableType(d) == x.id })
	}
	st.typeF.Set("all")
	st.convF.Set("a-lead")
	check("the lead's", func(d client.Deliverable) bool { return d.SessionID == "a-lead" })
	st.convF.Set("all")
	st.query.Set("staging")
	check("the search", func(d client.Deliverable) bool { return d.ID == "d-link" })
	st.query.Set("")
	st.projectF.Set("infra")
	nuitest.Settle(tt)
	nuitest.Want(t, tt, "Nothing matches these filters")
	st.projectF.Set("all")
	st.sortBy.Set("name")
	nuitest.Settle(tt)
	var names []string
	for _, d := range st.shown(a.Workspace()) {
		names = append(names, strings.ToLower(deliverview.Title(d)))
	}
	if !slices.IsSorted(names) {
		t.Errorf("by name: %q", names)
	}
}

// Opened from a conversation (?session=) the page shows its deliverables;
// a phone says whose, and a × shows all again. A phone finds by name too.
func TestFromConversation(t *testing.T) {
	of := func(d client.Deliverable) bool { return d.SessionID == "a-backend" }
	a, tt := open(t, "/deliverables?session=a-backend")
	if got, w := titles(a, tt), want(a, of); !slices.Equal(got, w) || len(w) == 0 {
		t.Errorf("from a-backend: %v, want %v", got, w)
	}
	a, tt = onPhone(t, "/deliverables?session=a-backend")
	nuitest.Want(t, tt, "Only Backend")
	nuitest.Gone(t, tt, "Screenshots, documents and pages the agents shared")
	nuitest.Click(t, tt, "Show all conversations")
	if got, all := titles(a, tt), want(a, func(client.Deliverable) bool { return true }); !slices.Equal(got, all) {
		t.Errorf("after the ×: %v, want %v", got, all)
	}
	nuitest.Gone(t, tt, "Only Backend")
	nuitest.Click(t, tt, "Search by name")
	tt.Type("staging")
	nuitest.Settle(tt)
	if got := titles(a, tt); !slices.Equal(got, []string{"d-link"}) {
		t.Errorf("found %v", got)
	}
}

// Opened from a board card's count (?task=) the page lists that task's
// deliverables, as many as the card counts, whatever filter was left set.
func TestFromBoardTask(t *testing.T) {
	a, tt := open(t, "/deliverables")
	stateOf(a).typeF.Set("image") // left over from an earlier visit
	a.Go("/deliverables?task=t-passkey")
	nuitest.Settle(tt)
	w := a.Workspace()
	i := slices.IndexFunc(w.Tasks, func(x client.Task) bool { return x.ID == "t-passkey" })
	got := titles(a, tt)
	if !slices.Equal(got, want(a, func(d client.Deliverable) bool { return d.TaskID == "t-passkey" })) {
		t.Errorf("shows %v", got)
	}
	if n := client.Summarize(w, w.Tasks[i], time.Now()).Deliverables; len(got) != n || n == 0 {
		t.Errorf("page shows %d, the board card counts %d", len(got), n)
	}
	nuitest.Want(t, tt, w.Tasks[i].Title)
	nuitest.Click(t, tt, "Show all tasks")
	if stateOf(a).taskF.Peek() != "" || a.Router.Query("task") != "" {
		t.Error("the chip's × did not clear the task filter")
	}
}

// Right-click and "⋯" give one menu; Finder only for a file here. Remove
// hides the card, and Undo in the toast brings it back.
func TestMenu(t *testing.T) {
	a, tt := open(t, "/deliverables")
	menu := func(id string) []string {
		t.Helper()
		for _, d := range a.Workspace().Deliverables {
			if d.ID == id {
				if err := tt.RightClick(deliverview.Title(d)); err != nil {
					t.Fatal(err)
				}
			}
		}
		nuitest.Settle(tt)
		return tt.Texts()
	}
	has := func(m []string, s string) bool {
		return slices.ContainsFunc(m, func(x string) bool { return strings.HasPrefix(x, s) })
	}
	m := menu("d-notes")
	for _, s := range []string{"Open", "Copy path", "Rename…", "Remove from list"} {
		if !has(m, s) {
			t.Errorf("the menu has no %q: %q", s, m)
		}
	}
	nuitest.Click(t, tt, "Remove from list")
	if slices.Contains(titles(a, tt), "d-notes") {
		t.Error("still listed")
	}
	nuitest.Click(t, tt, "Undo")
	if !slices.Contains(titles(a, tt), "d-notes") {
		t.Error("Undo did not bring it back")
	}
	if m := menu("d-link"); !has(m, "Copy link") {
		t.Errorf("a link has no copy link: %q", m)
	}
}

// A card opens beside the list, which narrows; ✕ closes it. A phone shows
// it on the whole page.
func TestOpen(t *testing.T) {
	a, tt := open(t, "/deliverables")
	var notes string
	for _, d := range a.Workspace().Deliverables {
		if d.ID == "d-notes" {
			notes = deliverview.Title(d)
		}
	}
	nuitest.Click(t, tt, notes)
	if p := a.Router.Path(); p != "/deliverables/d-notes" {
		t.Fatalf("at %s", p)
	}
	nuitest.Want(t, tt, "Close", "Other files")
	nuitest.Click(t, tt, "Close")
	if p := a.Router.Path(); p != "/deliverables" {
		t.Errorf("closed at %s", p)
	}
	_, tt = onPhone(t, "/deliverables/d-notes")
	nuitest.Want(t, tt, notes)
	nuitest.Gone(t, tt, "Other files")
}

// The large view pages through the images the filters show, and only those.
func TestViewerSetFollowsFilter(t *testing.T) {
	a, tt := open(t, "/deliverables")
	st := stateOf(a)
	set := func() (out []string) {
		for _, x := range deliverview.ImageSet(&nui.Page{App: a}, a.Workspace(), st.shown(a.Workspace())) {
			out = append(out, x.Ref)
		}
		return out
	}
	if all := set(); !slices.Contains(all, "dlv:d-shot") || !slices.Contains(all, "dlv:d-pricing") {
		t.Fatalf("set %v lacks the presented images", all)
	}
	st.convF.Set("a-frontend")
	if got := set(); !slices.Contains(got, "dlv:d-shot") || slices.Contains(got, "dlv:d-pricing") {
		t.Errorf("a-frontend's: %v", got)
	}
	deliverview.ImageViewer(a).Show("dlv:d-shot")
	nuitest.Settle(tt)
	if !deliverview.ImageViewer(a).IsOpen() {
		t.Fatalf("the viewer did not open: %q", tt.Texts())
	}
}

// The count of a board's card is the default page's.
func TestCountMatchesDefaultPage(t *testing.T) {
	a, _ := nuitest.App(t, sample.New(false), "en", "/deliverables")
	task := client.Task{ID: "task"}
	w := &client.Workspace{Deliverables: []client.Deliverable{
		{ID: "document", TaskID: task.ID, Kind: "markdown", Presented: true},
		{ID: "patch", TaskID: task.ID, Kind: "diff", Presented: true},
		{ID: "removed", TaskID: task.ID, Kind: "markdown", Presented: true, Hidden: true},
		{ID: "tool-file", TaskID: task.ID, Kind: "image"},
		{ID: "unrelated", TaskID: "other", Kind: "markdown", Presented: true},
	}}
	n := 0
	for _, d := range stateOf(a).shown(w) {
		if d.TaskID == task.ID {
			n++
		}
	}
	if got := client.Summarize(w, task, time.Now()).Deliverables; got != n || n != 2 {
		t.Errorf("summary counts %d deliverables, page shows %d", got, n)
	}
}

// The page's states in Chinese, on a computer and a phone; pictures with
// NUI_SHOTS=<dir>.
func TestDeliverablesShots(t *testing.T) {
	for _, x := range []struct {
		name, path string
		w, h       float32
	}{
		{"deliv", "/deliverables", 1440, 1000}, {"deliv-1000", "/deliverables", 1000, 900}, {"deliv-open", "/deliverables/d-notes", 1440, 1000},
		{"deliv-phone", "/deliverables", 402, 1500}, {"deliv-phone-conv", "/deliverables?session=a-backend", 402, 874},
	} {
		t.Run(x.name, func(t *testing.T) {
			phone := x.w == 402
			a, _ := nuitest.App(t, sample.New(false), "zh", x.path, nui.Platform{Sample: true, Phone: phone, ShellVersion: "test"})
			view := a.View
			if phone {
				view = a.PhoneView(x.path)
			}
			nuitest.Shot(t, nuitest.Window(t, view, x.w, x.h), os.Getenv("NUI_SHOTS"), x.name)
		})
	}
}
