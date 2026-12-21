package session

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/client/sample"
	"paddock/app/nui"
)

// with is the sample with a session changed on the way out.
type with struct {
	*sample.Mock
	fn func(*client.SessionDetail)
}

func (w with) Session(ctx context.Context, id string) (*client.SessionDetail, error) {
	d, err := w.Mock.Session(ctx, id)
	if err == nil && w.fn != nil {
		w.fn(d)
	}
	return d, err
}

// newAppOn is newApp over a source of the test's.
func newAppOn(t *testing.T, mk func(*sample.Mock) client.Source, start string, phone bool) (*nui.App, *sample.Mock) {
	t.Helper()
	nui.SetLang("en")
	client.SetLanguage("en", true)
	nui.SyncReads = true

	m := sample.New(false)
	b := nui.NewSourceBackend(mk(m), nui.Platform{Sample: true, ShellVersion: "test", Phone: phone})
	t.Cleanup(func() { b.Close() })
	a := nui.New(b, nui.Options{Start: start, Sync: true})
	t.Cleanup(a.Close)
	// The tests read a conversation's work: its finished turns open
	// (the folding tests turn it back off).
	a.SaveSettings(func(s *nui.Settings) { s.TurnsOpen = true })
	return a, m
}

func idle(m *sample.Mock) client.Source {
	return with{m, func(d *client.SessionDetail) { d.Busy = false }}
}

// hover puts the pointer on some text.
func hover(t *testing.T, tt *ui.Tester, s string) {
	t.Helper()
	r, ok := tt.Find(s)
	if !ok {
		t.Fatalf("no %q in %q", s, tt.Texts())
	}
	tt.Move(r.X+r.W/2, r.Y+r.H/2)
	tt.Frame()
}

const (
	userMsg  = "From Lead: add BeginLogin/FinishLogin in internal/auth with discoverable credentials. Contract in docs/auth.md §4."
	replyMsg = "Handlers and the credential store are in. Lead asked for an expiry check in FinishLogin; editing passkey.go now."
)

func TestMessageActionsOnHover(t *testing.T) {
	a, m := newAppOn(t, idle, "/session/a-backend", false)
	tt := ui.NewTester(a.View, 1440, 1000)
	tt.Frame()
	if tt.HasText("Edit & resend") {
		t.Fatal("actions shown with the pointer elsewhere")
	}
	// The pointer on the person's message: its time, and Copy, which puts
	// the text on the clipboard.
	hover(t, tt, userMsg)
	d := detail(t, m, "a-backend")
	user := d.Items[0]
	if !tt.HasText(nui.AgoText(user.Time)) {
		t.Errorf("no time on hover: %q", tt.Texts())
	}
	if err := tt.Click("Copy message"); err != nil {
		t.Fatal(err)
	}
	if got := tt.Clipboard(); got != user.Text {
		t.Errorf("copied %q", got)
	}
	// Edit & resend asks, goes back to before the message and puts its
	// text in the composer.
	hover(t, tt, userMsg)
	if err := tt.Click("Edit & resend"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("Edit and resend this message? Files and conversation go back to before it. The undone part is kept as a branch.") {
		t.Fatalf("no question: %q", tt.Texts())
	}
	n := len(detail(t, m, "a-backend").Items)
	if err := tt.Click("Edit & resend"); err != nil { // the dialog's button
		t.Fatal(err)
	}
	tt.Frame()
	tt.Frame()
	if got := pageStateOf(a).states["a-backend"].comp.text; got != user.Text {
		t.Errorf("draft %q, want %q", got, user.Text)
	}
	if after := detail(t, m, "a-backend").Items; len(after) >= n || after[0].Kind == "user" {
		t.Errorf("not rewound: %d items, was %d, first %+v", len(after), n, after[0])
	}
}

// rightClickBeside right-clicks a message's row next to its text (left, or
// right): on the text itself the list's selection menu opens (Copy, Select
// All), which a row's menu does not replace.
func rightClickBeside(tt *ui.Tester, text string, side float32) error {
	r, ok := tt.Find(text)
	if !ok {
		return fmt.Errorf("no %q", text)
	}
	x := r.X - 20
	if side > 0 {
		x = r.X + r.W + 20
	}
	tt.RightClickAt(x, r.Y+r.H/2)
	return nil
}

func TestMessageMenuByKind(t *testing.T) {
	a, _ := newAppOn(t, idle, "/session/a-backend", false)
	tt := ui.NewTester(a.View, 1440, 1000)
	tt.Frame()
	if err := rightClickBeside(tt, userMsg, -1); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	menu := strings.Join(tt.Menu(), "|")
	for _, s := range []string{"Copy", "Edit & resend", "Rewind to here", "Fork from here", "Split into lines"} {
		if !strings.Contains(menu, s) {
			t.Errorf("user message menu has no %q: %q", s, menu)
		}
	}
	tt.CloseMenu()
	tt.Frame()
	// A reply copies and forks; it has nothing to rewind or edit.
	// A reply is in the full width: its menu is the ⋯ of the line of
	// actions under it.
	hover(t, tt, replyMsg)
	r, _ := tt.Find(replyMsg)
	more := false
	for _, x := range tt.AccessAll() {
		if b := x.Bounds; x.Name == "More" && b.Y > r.Y+r.H && b.Y < r.Y+r.H+40 {
			tt.ClickAt(b.X+b.W/2, b.Y+b.H/2)
			more = true
			break
		}
	}
	if !more {
		t.Fatal("no ⋯ under the reply")
	}
	tt.Frame()
	menu = strings.Join(tt.Menu(), "|")
	if !strings.Contains(menu, "Copy") || !strings.Contains(menu, "Fork from here") || strings.Contains(menu, "Edit & resend") || strings.Contains(menu, "Rewind to here") {
		t.Errorf("reply menu: %q", menu)
	}
	if err := tt.ChooseMenuItem("Copy"); err != nil {
		t.Fatal(err)
	}
	if got := tt.Clipboard(); !strings.HasPrefix(got, replyMsg) {
		t.Errorf("copied %q", got)
	}
}

func TestRewindToHere(t *testing.T) {
	a, m := newAppOn(t, idle, "/session/a-backend", false)
	tt := ui.NewTester(a.View, 1440, 1000)
	tt.Frame()
	if err := rightClickBeside(tt, userMsg, -1); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.ChooseMenuItem("Rewind to here"); err != nil {
		t.Fatalf("%v; menu %q", err, tt.Menu())
	}
	tt.Frame()
	if !tt.HasText("Rewind to this message? Files go back too. The later part is kept as a branch.") {
		t.Fatalf("no question: %q", tt.Texts())
	}
	if err := tt.Click("Rewind to here"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if items := detail(t, m, "a-backend").Items; len(items) != 1 || items[0].Kind != "checkpoint" {
		t.Errorf("after the rewind: %+v", items)
	}
	if got := pageStateOf(a).states["a-backend"].comp.text; got != "" {
		t.Errorf("a plain rewind filled the draft: %q", got)
	}
}

func TestMessageMenuOnPhone(t *testing.T) {
	a, _ := newAppOn(t, idle, "/session/a-backend", true)
	tt := ui.NewTester(a.PhoneView("/session/a-backend"), 402, 874)
	tt.Frame()
	r, ok := tt.Find(userMsg)
	if !ok {
		t.Fatalf("no message: %q", tt.Texts())
	}
	tt.FingerDown(r.X+r.W/2, r.Y+r.H/2)
	tt.Advance(700 * time.Millisecond)
	tt.Frame()
	tt.FingerUp(r.X+r.W/2, r.Y+r.H/2)
	tt.Frame()
	tt.Frame()
	// A long press selects text, as in most apps: no menu of Paddock's.
	// The message's one action on a phone is Copy, under it.
	if tt.Menu() != nil || tt.HasText("Edit & resend") || tt.HasText("Fork from here") {
		t.Errorf("a long press opened a menu: %q %q", tt.Menu(), tt.Texts())
	}
	if !tt.HasText("Copy message") {
		t.Errorf("no Copy under the message: %q", tt.Texts())
	}
}

func TestMessageTimeNeedsHover(t *testing.T) {
	a, m := newAppOn(t, idle, "/session/a-backend", false)
	tt := ui.NewTester(a.View, 1440, 1000)
	tt.Frame()
	reply := detail(t, m, "a-backend").Items[4]
	if tt.HasText(nui.AgoText(reply.Time)) {
		t.Skip("the time of the reply is shown elsewhere")
	}
	hover(t, tt, replyMsg)
	if !tt.HasText(nui.AgoText(reply.Time)) {
		t.Errorf("no time on hover: %q", tt.Texts())
	}
}

// longDiff is a tool card's diff of n added lines.
func longDiff(n int) string {
	var sb strings.Builder
	sb.WriteString("--- a/big.txt\n+++ b/big.txt\n@@ -1,1 +1," + fmt.Sprint(n) + " @@\n")
	for i := 0; i < n; i++ {
		fmt.Fprintf(&sb, "+line number %d\n", i)
	}
	return sb.String()
}

func withTool(tc *client.ToolCall) func(m *sample.Mock) client.Source {
	return func(m *sample.Mock) client.Source {
		return with{m, func(d *client.SessionDetail) {
			d.Busy = false
			d.Items = append(d.Items, client.Item{ID: "big", Kind: "tool", Time: time.Now(), Tool: tc, Duration: 4.5})
		}}
	}
}

func TestShowAllDiffLines(t *testing.T) {
	tc := &client.ToolCall{ID: "big", Title: "Edit big.txt", Kind: "edit", Status: "completed", Locations: []string{"big.txt"}, Diff: longDiff(120)}
	a, _ := newAppOn(t, withTool(tc), "/session/a-backend", false)
	tt := ui.NewTester(a.View, 1440, 2000) // Copy is under the diff, and the strips over the composer take room
	tt.Frame()
	// The duration of the call is on its card.
	if !tt.HasText("5s") {
		t.Errorf("no duration: %q", tt.Texts())
	}
	if err := tt.Click("Edit big.txt"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("Show all 123 lines") || tt.HasText("+line number 100") {
		t.Fatalf("cut diff: %q", tt.Texts())
	}
	// Copy takes the whole diff, not the part shown.
	if err := tt.Click("Copy"); err != nil {
		t.Fatal(err)
	}
	if got := tt.Clipboard(); got != tc.Diff {
		t.Errorf("copied %d bytes, the diff is %d", len(got), len(tc.Diff))
	}
	pageStateOf(a).states["a-backend"].list.ScrollToEnd()
	tt.Frame()
	if err := tt.Click("Show all 123 lines"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	pageStateOf(a).states["a-backend"].list.ScrollToEnd()
	for i := 0; i < 5; i++ {
		tt.Frame()
	}
	if !tt.HasText("Show less") {
		t.Errorf("no way back: %q", tt.Texts())
	}
}

func TestHugeDiffOpensInChanges(t *testing.T) {
	tc := &client.ToolCall{ID: "big", Title: "Edit big.txt", Kind: "edit", Status: "completed", Locations: []string{"big.txt"}, Diff: longDiff(diffCap + 500)}
	a, _ := newAppOn(t, withTool(tc), "/session/a-backend", false)
	tt := ui.NewTester(a.View, 1440, 1000)
	tt.Frame()
	if err := tt.Click("Edit big.txt"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	pageStateOf(a).states["a-backend"].list.ScrollToEnd()
	tt.Frame()
	if err := tt.Click(fmt.Sprintf("Show all %d lines", diffCap+503)); err != nil {
		t.Fatal(err)
	}
	pageStateOf(a).states["a-backend"].list.ScrollToEnd()
	for i := 0; i < 8; i++ {
		tt.Frame()
	}
	if !tt.HasText("Open in Changes") || !tt.HasText("… 503 more lines") {
		t.Fatalf("no cap: %q", tt.Texts())
	}
	if err := tt.Click("Open in Changes"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	tt.Frame()
	if !pageStateOf(a).side || pageStateOf(a).states["a-backend"].chg.file != "big.txt" {
		t.Errorf("Changes not opened: side %v, file %q", pageStateOf(a).side, pageStateOf(a).states["a-backend"].chg.file)
	}
}

func TestToolOutputCopy(t *testing.T) {
	a, _ := newAppOn(t, idle, "/session/a-backend", false)
	tt := ui.NewTester(a.View, 1440, 1000)
	tt.Frame()
	if err := tt.Click("Run go test ./internal/auth/..."); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	// Copy on the input, Copy on the output.
	n := 0
	for _, s := range tt.Texts() {
		if s == "Copy" {
			n++
		}
	}
	if n < 2 {
		t.Fatalf("%d Copy buttons in %q", n, tt.Texts())
	}
}

func TestToolPathOpensItsDiffInChanges(t *testing.T) {
	a, _ := newAppOn(t, idle, "/session/a-backend", false)
	tt := ui.NewTester(a.View, 1440, 1000)
	tt.Frame()
	if err := tt.Click("Edit internal/auth/handlers.go"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("Show in Changes"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	tt.Frame()
	if !pageStateOf(a).side {
		t.Fatal("the Changes panel did not open")
	}
	if !tt.HasText("Changed files") || !tt.HasText("@@ -84,6 +84,10 @@") {
		t.Errorf("no diff of the file in Changes: %q", tt.Texts())
	}
}

func TestChangedFileShowsItsDiff(t *testing.T) {
	a, _ := newAppOn(t, idle, "/session/a-backend", false)
	tt := ui.NewTester(a.View, 1440, 1000)
	tt.Frame()
	if err := tt.Click("Changes · 3"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if tt.HasText("@@ -84,6 +84,10 @@") {
		t.Fatal("a diff before a click")
	}
	if err := tt.Click("internal/auth/handlers.go"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	tt.Frame()
	if !tt.HasText("@@ -84,6 +84,10 @@") {
		t.Fatalf("no diff of the file: %q", tt.Texts())
	}
	// And it folds again.
	if err := tt.Click("internal/auth/handlers.go"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if tt.HasText("@@ -84,6 +84,10 @@") {
		t.Error("diff did not close")
	}
}

func TestChangedFileOnPhone(t *testing.T) {
	a, _ := newAppOn(t, idle, "/session/a-backend", true)
	tt := ui.NewTester(a.PhoneView("/session/a-backend"), 402, 874)
	tt.Frame()
	if err := tt.Click("Changes"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("internal/auth/handlers.go"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	tt.Frame()
	if !tt.HasText("@@ -84,6 +84,10 @@") {
		t.Fatalf("no diff of the file: %q", tt.Texts())
	}
}

func TestPatchOf(t *testing.T) {
	git := "diff --git a/x/a.go b/x/a.go\nindex 1..2 100644\n--- a/x/a.go\n+++ b/x/a.go\n@@ -1 +1 @@\n-old\n+new\ndiff --git a/b.go b/b.go\nnew file mode 100644\n--- /dev/null\n+++ b/b.go\n@@ -0,0 +1 @@\n+b\n"
	if got := patchOf(git, "x/a.go"); !strings.Contains(got, "+new") || strings.Contains(got, "b.go") {
		t.Errorf("git: %q", got)
	}
	if got := patchOf(git, "/work/b.go"); got == "" || !strings.Contains(got, "+b") || strings.Contains(got, "+new") {
		t.Errorf("git, absolute: %q", got)
	}
	bare := "--- a/p.go\n+++ b/p.go\n@@ -1 +1 @@\n-1\n+2\n--- a/q.go\n+++ b/q.go\n@@ -1 +1 @@\n-3\n+4\n"
	if got := patchOf(bare, "q.go"); !strings.Contains(got, "+4") || strings.Contains(got, "+2") {
		t.Errorf("bare: %q", got)
	}
	if got := patchOf(bare, "none.go"); got != "" {
		t.Errorf("a file not in it: %q", got)
	}
}

func TestThoughtAndPlanAreMarkdown(t *testing.T) {
	plan := &client.ToolCall{ID: "plan", Title: "Ready to code?", Kind: "switch_mode", Status: "completed", Output: "## The plan\n\n- first **bold** step\n- second step"}
	a, _ := newAppOn(t, withTool(plan), "/session/a-backend", false)
	tt := ui.NewTester(a.View, 1440, 1000)
	tt.Frame()
	if err := tt.Click("Ready to code?"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("first") || tt.HasText("## The plan") || tt.HasText("**bold**") {
		t.Errorf("the plan is not Markdown: %q", tt.Texts())
	}
	a, _ = newAppOn(t, func(m *sample.Mock) client.Source {
		return with{m, func(d *client.SessionDetail) {
			for i := range d.Items {
				if d.Items[i].Kind == "thought" {
					d.Items[i].Text = "Need a **relying party** config and `sessions.Create`."
				}
			}
		}}
	}, "/session/a-backend", false)
	tt = ui.NewTester(a.View, 1440, 1000)
	tt.Frame()
	if err := tt.Click("Thinking · 9s"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("sessions.Create") || tt.HasText("**relying party**") || tt.HasText("`sessions.Create`") {
		t.Errorf("the thought is not Markdown: %q", tt.Texts())
	}
}

// windowed is the sample with its older items read on demand: the session
// opens at its last few items.
type windowed struct {
	*sample.Mock
	keep  int
	older []client.Item
}

func (w *windowed) Session(ctx context.Context, id string) (*client.SessionDetail, error) {
	d, err := w.Mock.Session(ctx, id)
	if err != nil {
		return nil, err
	}
	w.older = nil
	for i := 0; i < 250; i++ {
		w.older = append(w.older, client.Item{ID: fmt.Sprintf("old%03d", i), Kind: "agent", Text: fmt.Sprintf("Earlier reply %d", i)})
	}
	w.older[17].Text = "Earlier reply about zebra crossings"
	d.Items = append([]client.Item{{ID: client.OlderItemID, Kind: "notice", Text: "250 earlier"}}, d.Items...)
	d.Busy = false
	return d, nil
}

func (w *windowed) Older(ctx context.Context, id, before string, limit int) ([]client.Item, error) {
	// Before the first item of the window, or before one of those read.
	end := len(w.older)
	for i, it := range w.older {
		if it.ID == before {
			end = i
		}
	}
	return w.older[max(end-limit, 0):end], nil
}

func openFindBar(t *testing.T, tt *ui.Tester) {
	t.Helper()
	tt.Key(ui.Cmd, ui.KeyF)
	tt.Frame()
	tt.Frame()
	if !tt.HasText("Find in conversation") {
		if _, ok := tt.Find("Find in conversation"); !ok {
			t.Fatalf("no find bar: %q", tt.Texts())
		}
	}
}

func TestFindInConversation(t *testing.T) {
	a, m := newAppOn(t, idle, "/session/a-lead", false)
	tt := ui.NewTester(a.View, 1440, 1000)
	tt.Frame()
	openFindBar(t, tt)
	// What the folded tool card holds is searched too: the match counts,
	// and is opened when it is the one shown.
	if tt.HasText("passkey_test.go:14") {
		t.Fatal("the card is open already")
	}
	tt.Type("challenge")
	tt.Frame()
	tt.Frame()
	want := 0
	for _, it := range detail(t, m, "a-lead").Items {
		if strings.Contains(strings.ToLower(itemText(&it)), "challenge") {
			want++
		}
	}
	if want < 2 {
		t.Fatalf("the sample has %d items with it", want)
	}
	if !tt.HasText(fmt.Sprintf("%d of %d", want, want)) {
		t.Fatalf("no count of %d: %q", want, tt.Texts())
	}
	// Enter goes on, around; Shift+Enter back.
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if !tt.HasText(fmt.Sprintf("1 of %d", want)) {
		t.Errorf("Enter did not wrap: %q", tt.Texts())
	}
	tt.Key(ui.Shift, ui.KeyEnter)
	tt.Frame()
	if !tt.HasText(fmt.Sprintf("%d of %d", want, want)) {
		t.Errorf("Shift+Enter did not go back: %q", tt.Texts())
	}
	// The search tool card is among them, and opens when navigated to.
	for i := 0; i < want && !tt.HasText("passkey_test.go:14"); i++ {
		tt.Key(ui.Shift, ui.KeyEnter)
		tt.Frame()
		tt.Frame()
	}
	if !tt.HasText("passkey_test.go:14") {
		t.Errorf("the folded card was not opened: %q", tt.Texts())
	}
	// No match.
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("zzzzqqq")
	tt.Frame()
	if !tt.HasText("No matches") {
		t.Errorf("no word for no matches: %q", tt.Texts())
	}
	// Escape closes it.
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if pageStateOf(a).states["a-lead"].find.open || tt.HasText("No matches") {
		t.Error("Escape did not close the find bar")
	}
}

func TestFindReadsOlderItems(t *testing.T) {
	a, _ := newAppOn(t, func(m *sample.Mock) client.Source { return &windowed{Mock: m} }, "/session/a-backend", false)
	tt := ui.NewTester(a.View, 1440, 1000)
	tt.Frame()
	if tt.HasText("zebra") {
		t.Fatal("the old item is in the window")
	}
	openFindBar(t, tt)
	tt.Type("zebra")
	for i := 0; i < 6; i++ {
		tt.Frame()
	}
	if !tt.HasText("1 of 1") {
		t.Fatalf("not found in the older items: %q", tt.Texts())
	}
	if !tt.HasText("Earlier reply about zebra crossings") {
		t.Errorf("the match is not shown: %q", tt.Texts())
	}
	if n := len(pageStateOf(a).states["a-backend"].earlier); n < 100 {
		t.Errorf("read only %d older items", n)
	}
}

func TestEscapeStopsTheTurn(t *testing.T) {
	a, m := newAppOn(t, func(m *sample.Mock) client.Source { return m }, "/session/a-backend", false)
	tt := ui.NewTester(a.View, 1440, 1000)
	tt.Frame()
	status := func() client.Status {
		d := detail(t, m, "a-backend")
		return d.Agent.Status
	}
	running := status()
	if !d0(t, m).Busy {
		t.Fatal("the sample session is not busy")
	}
	// The find bar has Escape first.
	openFindBar(t, tt)
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if status() != running || pageStateOf(a).states["a-backend"].find.open {
		t.Fatalf("Escape in the find bar: %s, open %v", status(), pageStateOf(a).states["a-backend"].find.open)
	}
	// A slash menu has it too.
	if err := tt.Click("Send a message"); err != nil {
		t.Fatal(err)
	}
	tt.Type("/re")
	tt.Frame()
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if status() != running {
		t.Fatal("Escape in the slash menu stopped the turn")
	}
	st := pageStateOf(a).states["a-backend"]
	st.viewer.Show("data:image/png;base64,")
	tt.Frame()
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if status() != running || st.viewer.Open {
		t.Fatalf("Escape in the image dialog: status %s, image %q", status(), st.viewer.Ref)
	}
	// And the side panel.
	if err := tt.Click("Changes · 3"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !pageStateOf(a).side {
		t.Fatal("the side panel did not open")
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if status() != running || pageStateOf(a).side {
		t.Fatalf("Escape in the side panel: status %s, open %v", status(), pageStateOf(a).side)
	}
	// Nothing else wants it now.
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if status() != client.StatusIdle {
		t.Errorf("Escape did not stop the turn: %s", status())
	}
}

// Android's Back arrives as Escape: on a phone it goes back and leaves the
// agent working.
func TestEscapeDoesNotStopTheTurnOnAPhone(t *testing.T) {
	a, m := newAppOn(t, func(m *sample.Mock) client.Source { return m }, "/session/a-backend", false)
	tt := ui.NewTester(a.PhoneView("/session/a-backend"), 402, 874)
	tt.Frame()
	if !d0(t, m).Busy {
		t.Fatal("the sample session is not busy")
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if d := d0(t, m); !d.Busy {
		t.Errorf("Escape on a phone stopped the turn: %s", d.Agent.Status)
	}
}

func d0(t *testing.T, m *sample.Mock) *client.SessionDetail { return detail(t, m, "a-backend") }

func TestStopBesideSendWhileTyping(t *testing.T) {
	a, m := newAppOn(t, func(m *sample.Mock) client.Source { return m }, "/session/a-backend", false)
	tt := ui.NewTester(a.View, 1440, 1000)
	tt.Frame()
	if err := tt.Click("Send a message"); err != nil {
		t.Fatal(err)
	}
	tt.Type("one more thing")
	tt.Frame()
	if _, ok := tt.Find("Queue"); !ok { // Send, as it goes while the agent works
		t.Fatal("no Send")
	}
	if err := tt.Click("Stop"); err != nil {
		t.Fatalf("no Stop with a draft: %v", err)
	}
	tt.Frame()
	if d := detail(t, m, "a-backend"); d.Agent.Status != client.StatusIdle {
		t.Errorf("Stop did not stop: %s", d.Agent.Status)
	}
	if got := pageStateOf(a).states["a-backend"].comp.text; got != "one more thing" {
		t.Errorf("the draft was lost: %q", got)
	}
}
