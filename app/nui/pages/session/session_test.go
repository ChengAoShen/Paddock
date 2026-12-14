package session

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
	"paddock/app/nui/nuitest"
)

// newApp is the App over the sample workspace (standing still), loading
// synchronously so that a Tester sees the data at once.
func newApp(t *testing.T, start string, phone bool) (*nui.App, *client.Mock) {
	t.Helper()
	nui.SetLang("en")
	client.SetLanguage("en", true)
	nui.SyncReads = true

	m := client.NewMock(false)
	b := nui.NewSourceBackend(m, nui.Platform{Sample: true, ShellVersion: "test", Phone: phone})
	t.Cleanup(func() { b.Close() })
	a := nui.New(b, nui.Options{Start: start, Sync: true})
	t.Cleanup(a.Close)
	a.SaveSettings(func(s *nui.Settings) { s.TurnsOpen = true }) // the tests read the work
	return a, m
}

func detail(t *testing.T, m *client.Mock, id string) *client.SessionDetail {
	t.Helper()
	d, err := m.Session(t.Context(), id)
	if err != nil {
		t.Fatal(err)
	}
	return d
}

func TestSessionShowsTheConversation(t *testing.T) {
	a, _ := newApp(t, "/session/a-lead", false)
	tt := ui.NewTester(a.View, 1440, 900)
	tt.Frame()
	for _, s := range []string{"Plan 2/6 · Review WebAuthn handlers",
		"Changes · 5", "Working for ", "Search \"challenge\" in internal/auth", "Sub-agent · Test runner"} {
		if !tt.HasText(s) {
			t.Errorf("no %q in %q", s, tt.Texts())
		}
	}
	// The agent's Markdown renders: its code spans show without backticks.
	if !tt.HasText("FinishLogin") {
		t.Errorf("no agent message: %q", tt.Texts())
	}
}

// The plan is a line over the composer, "Plan 2/6 · the item in
// progress"; a click opens its list and closes it again.
func TestPlanLine(t *testing.T) {
	a, _ := newApp(t, "/session/a-lead", false)
	tt := ui.NewTester(a.View, 1440, 900)
	tt.Frame()
	line := "Plan 2/6 · Review WebAuthn handlers"
	if tt.HasText("Map the current sign-in flow") {
		t.Fatal("the list shows before a click")
	}
	if err := tt.Click(line); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("Map the current sign-in flow") {
		t.Fatalf("the list did not open: %q", tt.Texts())
	}
	if err := tt.Click(line); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if tt.HasText("Map the current sign-in flow") {
		t.Error("the list did not close")
	}
	// A conversation with no plan has no line.
	b, _ := newApp(t, "/session/a-docs", false)
	bt := ui.NewTester(b.View, 1440, 900)
	bt.Frame()
	for _, s := range bt.Texts() {
		if strings.HasPrefix(s, "Plan ") {
			t.Errorf("a plan line with no plan: %q", s)
		}
	}
}

// The conversation that took over another's starts with a line that opens
// the earlier one.
func TestHandedOverLine(t *testing.T) {
	cur := client.Agent{ID: "new", Name: "Lead", Role: client.RoleLead, ProgramName: "Codex"}
	old := client.Agent{ID: "old", Name: "Lead", Role: client.RoleHistory, ParentID: "new", HandedTo: "new", ProgramName: "Claude Code"}
	got := handedFrom(&client.SessionDetail{Agent: cur}, &client.Workspace{Agents: []client.Agent{cur, old}})
	if len(got) != 1 || got[0].ID != "old" {
		t.Fatalf("handedFrom = %+v", got)
	}
	if got := handedFrom(&client.SessionDetail{Agent: old}, &client.Workspace{Agents: []client.Agent{cur, old}}); len(got) != 0 {
		t.Errorf("the history has a line too: %+v", got)
	}
}

// A conversation's sidebar opens its team's tree, the team's sub-agents,
// forks and advisors included; a conversation handed off is not a row.
func TestSidebarHasTheTeam(t *testing.T) {
	a, m := newApp(t, "/session/a-backend", false)
	tt := ui.NewTester(a.View, 1440, 900)
	tt.Frame()
	for _, s := range []string{"Passkey sign-in for the web app", "Test runner", "Backend", "Sign-in page", "Security review", "⑂ Solo baseline"} {
		if r, ok := navRow(tt, s); !ok {
			t.Errorf("no %q in the sidebar: %v %v", s, r, ok)
		}
	}
	nid, err := m.Handoff(t.Context(), "a-docs", client.HandoffInput{Agent: "claude"})
	if err != nil {
		t.Fatal(err)
	}
	a.Go("/session/" + nid)
	for range 3 {
		tt.Frame()
	}
	if tt.HasText("Earlier lead") {
		t.Errorf("the conversation handed off is a row: %q", tt.Texts())
	}
}

func TestSendWithEnter(t *testing.T) {
	a, m := newApp(t, "/session/a-backend", false)
	tt := ui.NewTester(a.View, 1440, 900)
	tt.Frame()
	if err := tt.Click("Send a message"); err != nil {
		t.Fatal(err)
	}
	tt.Type("Use a 5 minute window")
	tt.Key(ui.Shift, ui.KeyEnter) // a new line, not a send
	tt.Type("please")
	tt.Frame()
	n := len(detail(t, m, "a-backend").Items)
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	d := detail(t, m, "a-backend")
	if len(d.Items) != n+1 || d.Items[n].Text != "Use a 5 minute window\nplease" {
		t.Fatalf("not sent: %d items, last %+v", len(d.Items), d.Items[len(d.Items)-1])
	}
	if st := pageStateOf(a).states["a-backend"]; st.comp.text != "" {
		t.Errorf("draft kept after sending: %q", st.comp.text)
	}
	tt.Frame()
	if !tt.HasText("please") {
		t.Errorf("sent message not shown: %q", tt.Texts())
	}
}

func TestSlashMenu(t *testing.T) {
	a, _ := newApp(t, "/session/a-backend", false)
	tt := ui.NewTester(a.View, 1440, 900)
	tt.Frame()
	if err := tt.Click("Send a message"); err != nil {
		t.Fatal(err)
	}
	tt.Type("/re")
	tt.Frame()
	if !tt.HasText("/review") {
		t.Fatalf("no slash menu: %q", tt.Texts())
	}
	tt.Key(0, ui.KeyTab)
	tt.Frame()
	if got := pageStateOf(a).states["a-backend"].comp.text; got != "/review " {
		t.Errorf("Tab chose %q", got)
	}
}

func pngBytes() []byte {
	img := image.NewRGBA(image.Rect(0, 0, 8, 6))
	for i := range img.Pix {
		img.Pix[i] = 200
	}
	img.Set(1, 1, color.RGBA{255, 0, 0, 255})
	var b bytes.Buffer
	_ = png.Encode(&b, img)
	return b.Bytes()
}

func TestDropFilesOverMessages(t *testing.T) {
	a, _ := newApp(t, "/session/a-backend", false)
	tt := ui.NewTester(a.View, 1440, 900)
	tt.Frame()
	message, ok := tt.Find("Edit internal/auth/passkey.go")
	if !ok {
		t.Fatalf("no message in the conversation: %q", tt.Texts())
	}
	path := filepath.Join(t.TempDir(), "from-finder.txt")
	if err := os.WriteFile(path, []byte("attach this"), 0o644); err != nil {
		t.Fatal(err)
	}
	if !tt.DropFiles(message.X+message.W/2, message.Y+message.H/2, path) {
		t.Fatal("the conversation took no files")
	}
	if got := pageStateOf(a).states["a-backend"].comp.ats.List; len(got) != 1 || got[0].Name != "from-finder.txt" {
		t.Fatalf("composer attachments: %+v", got)
	}
}

func TestPasteAndDropFiles(t *testing.T) {
	a, m := newApp(t, "/session/a-backend", false)
	tt := ui.NewTester(a.View, 1440, 900)
	tt.Frame()
	dir := t.TempDir()
	notes := filepath.Join(dir, "notes.txt")
	if err := os.WriteFile(notes, []byte(strings.Repeat("x", 2048)), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("Send a message"); err != nil {
		t.Fatal(err)
	}
	// A file copied in Finder pastes as a chip with its size.
	fd, err := transfer.FileData(notes)
	if err != nil {
		t.Fatal(err)
	}
	tt.SetClipboardData(fd)
	tt.Key(ui.Cmd, ui.KeyV)
	tt.Frame()
	if !tt.HasText("notes.txt") || !tt.HasText("2 KB") {
		t.Fatalf("no file chip after paste: %q", tt.Texts())
	}
	// An image on the clipboard pastes as a thumbnail.
	tt.SetClipboardData(transfer.New(transfer.NewItem(transfer.Bytes(transfer.PNG, pngBytes()))))
	tt.Key(ui.Cmd, ui.KeyV)
	tt.Frame()
	st := pageStateOf(a).states["a-backend"]
	if len(st.comp.ats.List) != 2 || !st.comp.ats.List[1].Image() || st.comp.ats.List[1].Bmp == nil {
		t.Fatalf("image not attached: %+v", st.comp.ats.List)
	}
	// A file dropped on the composer attaches too; one over 32 MB does not.
	big := filepath.Join(dir, "big.bin")
	f, _ := os.Create(big)
	_ = f.Truncate(nui.MaxFile + 1)
	f.Close()
	r, ok := tt.Find("Send a message")
	if !ok {
		t.Fatal("no composer")
	}
	other := filepath.Join(dir, "spec.md")
	_ = os.WriteFile(other, []byte("# spec"), 0o644)
	if !tt.DropFiles(r.X+20, r.Y+10, other, big) {
		t.Fatal("the composer took no files")
	}
	tt.Frame()
	if len(st.comp.ats.List) != 3 || st.comp.ats.List[2].Name != "spec.md" {
		t.Fatalf("drop: %+v", st.comp.ats.List)
	}
	// The thumbnail's remove button (the first) takes the image off.
	if err := tt.Click("Remove"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if len(st.comp.ats.List) != 2 || st.comp.ats.List[0].Image() || st.comp.ats.List[1].Image() {
		t.Fatalf("remove: %+v", st.comp.ats.List)
	}
	tt.SetClipboardData(transfer.New(transfer.NewItem(transfer.Bytes(transfer.PNG, pngBytes()))))
	if err := tt.Click("Send a message"); err != nil {
		t.Fatal(err)
	}
	tt.Key(ui.Cmd, ui.KeyV)
	// They go with the message: the image as an image, the rest as files.
	if err := tt.Click("Send a message"); err != nil {
		t.Fatal(err)
	}
	tt.Type("see attached")
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	d := detail(t, m, "a-backend")
	last := d.Items[len(d.Items)-1]
	if last.Text != "see attached" || len(last.Images) != 1 || len(last.Files) != 2 || last.Files[1] != "spec.md" {
		t.Fatalf("sent %+v", last)
	}
}

func TestFolding(t *testing.T) {
	a, _ := newApp(t, "/session/a-backend", false)
	tt := ui.NewTester(a.View, 1440, 900)
	tt.Frame()
	body := "Need a relying party config"
	if tt.HasText(body) {
		t.Fatal("thought open before a click")
	}
	if err := tt.Click("Thinking · 9s"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText(body) {
		t.Fatalf("thought did not open: %q", tt.Texts())
	}
	// A tool card opens to its output.
	if tt.HasText("paddock/web/internal/auth") {
		t.Fatal("tool card open before a click")
	}
	if err := tt.Click("Run go test ./internal/auth/..."); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("ok  \tpaddock/web/internal/auth\t0.412s") {
		t.Errorf("tool card did not open: %q", tt.Texts())
	}
	// And closes again.
	if err := tt.Click("Thinking · 9s"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if tt.HasText(body) {
		t.Error("thought did not close")
	}
}

// A running tool shows the end of its output without being opened.
func TestRunningToolShowsOutput(t *testing.T) {
	a, _ := newApp(t, "/session/a-lead", false)
	tt := ui.NewTester(a.View, 1440, 900)
	tt.Frame()
	if !tt.HasText("# paddock/web/internal/auth\ninternal/auth/passkey.go:88:2: unreachable code") {
		t.Errorf("no output under the running tool: %q", tt.Texts())
	}
	if got := tail("a\nb\nc\n", 2); got != "b\nc" {
		t.Errorf("tail = %q", got)
	}
	if got := tail("a", 2); got != "a" {
		t.Errorf("tail = %q", got)
	}
}

// What happened around the conversation reads as quiet lines of it.
func TestNoteLines(t *testing.T) {
	a, _ := newApp(t, "/session/a-lead", false)
	tt := ui.NewTester(a.View, 1440, 1500)
	tt.Frame()
	for _, s := range []string{"Context compacted · 452k → 38k tokens", "Retrying the request · attempt 2 of 10 · in 4s · overloaded"} {
		if !tt.HasText(s) {
			t.Errorf("no %q in %q", s, tt.Texts())
		}
	}
	for n, want := range map[*client.Note]string{
		{Kind: "compaction", Running: true}:                                            "Compacting context…",
		{Kind: "compaction", Before: 1200}:                                             "Context compacted · from 1.2k tokens",
		{Kind: "mode", Title: "edit"}:                                                  "Mode: Auto-allow edits",
		{Kind: "mode", Title: "full-access"}:                                           "Mode: full-access",
		{Kind: "model", Title: "Opus"}:                                                 "Model: Opus",
		{Kind: "title", Title: "Passkeys"}:                                             "Title: Passkeys",
		{Kind: "notice", Title: "Rate limit reached"}:                                  "Rate limit reached",
		{Kind: "notice", Title: "Heads up", Detail: "disk low"}:                        "Heads up · disk low",
		{Kind: "model_refused", Agent: "Codex", Title: "gpt-9", Detail: "GPT-6.2 Sol"}: "Codex could not switch to gpt-9 and stays on GPT-6.2 Sol",
		{Kind: "model_refused", Agent: "Goose", Title: "claude-opus-5-5"}:              "Goose could not switch to claude-opus-5-5 and stays on its own default model",
	} {
		if got := noteText(n); got != want {
			t.Errorf("noteText(%+v) = %q, want %q", *n, got, want)
		}
	}
	nui.SetLang("zh")
	defer nui.SetLang("en")
	if got := noteText(&client.Note{Kind: "model_refused", Agent: "Codex", Title: "gpt-9"}); got != "Codex 无法切换到 gpt-9，仍在用 它自己的默认模型" {
		t.Errorf("zh: %q", got)
	}
	// Claude Code's own model words in the page's language, not its English.
	if got := noteText(&client.Note{Kind: "model_refused", Agent: "Claude Code", Title: "fake-1", Detail: "Default (recommended)"}); got != "Claude Code 无法切换到 fake-1，仍在用 默认（推荐）" {
		t.Errorf("zh: %q", got)
	}
	if got := noteText(&client.Note{Kind: "model", Title: "Default (recommended)"}); got != "模型：默认（推荐）" {
		t.Errorf("zh: %q", got)
	}
}

// The header's tooltip tells the tokens (the cached part of the input
// too), the cost and the turns.
func TestUsageTip(t *testing.T) {
	nui.SetLang("en")
	a := client.Agent{TokensIn: 1300, TokensOut: 50, TokensCached: 1200, TokensCacheWrite: 60, CostUSD: .25, Turns: 3}
	if got, want := usageTip(a), "1.3k Input (92% from cache · 60 written) · 50 Output · $0.25 · 3 turns"; got != want {
		t.Errorf("usageTip = %q, want %q", got, want)
	}
	a.TokensCached, a.TokensCacheWrite = 0, 0
	if got, want := usageTip(a), "1.3k Input · 50 Output · $0.25 · 3 turns"; got != want {
		t.Errorf("usageTip = %q, want %q", got, want)
	}
}

// The context meter's tooltip adds where Paddock compacts when the agent
// has no threshold of its own; the sample's OpenCode is such a session.
func TestContextTipAutoCompact(t *testing.T) {
	nui.SetLang("en")
	a := client.Agent{ContextUsed: 168000, ContextSize: 200000}
	if got, want := contextTip(a), "168k of 200k tokens of context used"; got != want {
		t.Errorf("contextTip = %q, want %q", got, want)
	}
	a.AutoCompact = &client.AutoCompact{At: .8, Command: "compact"}
	if got, want := contextTip(a), "168k of 200k tokens of context used\nCompacts at 80%"; got != want {
		t.Errorf("contextTip = %q, want %q", got, want)
	}
	a.AutoCompact = &client.AutoCompact{Tokens: 150000, Command: "compact"}
	if got := contextTip(a); !strings.HasSuffix(got, "Compacts at 75%") {
		t.Errorf("contextTip for a token threshold = %q", got)
	}
	_, m := newApp(t, "/session/a-review", false)
	if d := detail(t, m, "a-review"); d.Agent.AutoCompact == nil || !strings.Contains(contextTip(d.Agent), "Compacts at") {
		t.Errorf("the sample's OpenCode session: %+v", d.Agent.AutoCompact)
	}
	if d := detail(t, m, "a-lead"); strings.Contains(contextTip(d.Agent), "Compacts at") {
		t.Error("Claude's native threshold is shown as Paddock's")
	}
	n := &client.Note{Kind: "compaction", Running: true, Percent: 82}
	if got, want := noteText(n), "Compacting at 82% of the context"; got != want {
		t.Errorf("noteText = %q, want %q", got, want)
	}
	n.Running = false
	if got := noteText(n); got != "Context compacted" {
		t.Errorf("noteText = %q", got)
	}
}

// An image of a tool's result shows under its card; a click opens it larger.
func TestAgentImages(t *testing.T) {
	a, m := newApp(t, "/session/a-frontend", false)
	if d := detail(t, m, "a-frontend"); len(d.Items[2].Tool.Images) != 1 {
		t.Fatalf("the sample has no tool image: %+v", d.Items[2].Tool)
	}
	tt := ui.NewTester(a.View, 1440, 1500)
	tt.Frame()
	if err := tt.Click("Image"); err != nil {
		t.Fatalf("no image under the tool card: %v", err)
	}
	tt.Frame()
	if st := pageStateOf(a).states["a-frontend"]; st.viewer.Ref != "att:mock-design" {
		t.Fatalf("the image did not open: %q", st.viewer.Ref)
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if st := pageStateOf(a).states["a-frontend"]; st.viewer.Open {
		t.Errorf("the image did not close: %q", st.viewer.Ref)
	}
}

func TestPhoneLayout(t *testing.T) {
	a, _ := newApp(t, "/session/a-backend", true)
	tt := ui.NewTester(a.PhoneView("/session/a-backend"), 402, 874)
	tt.Frame()
	for _, s := range []string{"Back", "Chat", "Changes", "Add photos", "Attach files"} {
		if !tt.HasText(s) {
			if _, ok := tt.Find(s); !ok {
				t.Errorf("no %q on the phone: %q", s, tt.Texts())
			}
		}
	}
	// Enter breaks the line on a phone; the button sends.
	if err := tt.Click("Send a message"); err != nil {
		t.Fatal(err)
	}
	tt.Type("one")
	tt.Key(0, ui.KeyEnter)
	tt.Type("two")
	tt.Frame()
	if got := pageStateOf(a).states["a-backend"].comp.text; got != "one\ntwo" {
		t.Errorf("phone draft %q", got)
	}
	if err := tt.Click("Changes"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("Checkpoints") {
		t.Errorf("no changes tab: %q", tt.Texts())
	}
}

func TestSplitPanel(t *testing.T) {
	a, _ := newApp(t, "/session/a-lead", false)
	tt := ui.NewTester(a.View, 1440, 900)
	tt.Frame()
	if err := tt.Click("More"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.ChooseMenuItem("Split into lines…"); err != nil {
		t.Fatalf("%v; menu %q", err, tt.Menu())
	}
	tt.Frame()
	tt.Frame()
	if !tt.HasText("This conversation becomes") || !tt.HasText("Their lead") {
		t.Fatalf("no split panel: %q", tt.Texts())
	}
	sp := pageStateOf(a).states["a-lead"].split
	if sp == nil || len(sp.cards) == 0 {
		t.Fatalf("no lines suggested: %+v", sp)
	}
	n := len(sp.cards)
	first := sp.cards[0].Name
	if err := tt.Click("Merge with the next line"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if len(sp.cards) != n-1 || sp.cards[0].Name != first || !strings.Contains(sp.cards[0].Goal, "\n") {
		t.Errorf("merge: %d lines, first %q", len(sp.cards), sp.cards[0].Goal)
	}
	// Escape closes it.
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if pageStateOf(a).states["a-lead"].split != nil {
		t.Error("Escape left the split panel open")
	}
}

// TestShots renders the session page to PNGs for comparing with the web:
// NUI_SHOTS=<dir> go test ./nui/pages/session -run TestShots.
func TestShots(t *testing.T) {
	dir := os.Getenv("NUI_SHOTS")
	if dir == "" {
		t.Skip("NUI_SHOTS not set")
	}
	for _, tc := range []struct {
		name, path string
		dark       bool
		phone      bool
		w, h       int
		do         func(a *nui.App, tt *ui.Tester)
	}{
		{"session-lead-light", "/session/a-lead", false, false, 1440, 900, nil},
		{"session-lead-dark", "/session/a-lead", true, false, 1440, 900, nil},
		{"session-backend-light", "/session/a-backend", false, false, 1440, 900, nil},
		{"session-backend-open-light", "/session/a-backend", false, false, 1440, 900, func(a *nui.App, tt *ui.Tester) {
			_ = tt.Click("Thinking · 9s")
			_ = tt.Click("Edit internal/auth/handlers.go")
		}},
		{"session-changes-light", "/session/a-lead", false, false, 1440, 900, func(a *nui.App, tt *ui.Tester) { _ = tt.Click("Changes · 5") }},
		{"session-narrow-light", "/session/a-lead", false, false, 1100, 800, nil},
		{"session-split-light", "/session/a-lead", false, false, 1440, 900, func(a *nui.App, tt *ui.Tester) {
			_ = tt.Click("More")
			tt.Frame()
			_ = tt.ChooseMenuItem("Split into lines…")
			tt.Frame()
		}},
		{"session-composer-light", "/session/a-backend", false, false, 1440, 900, func(a *nui.App, tt *ui.Tester) {
			_ = tt.Click("Send a message")
			tt.Type("/")
			st := pageStateOf(a).states["a-backend"]
			st.comp.ats.Add(nui.NewAttachment("shot.png", pngBytes()))
			st.comp.ats.Add(nui.NewAttachment("requirements.pdf", bytes.Repeat([]byte("x"), 300000)))
		}},
		{"session-phone-dark", "/session/a-backend", true, true, 402, 874, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a, _ := newApp(t, tc.path, tc.phone)
			view := a.View
			if tc.phone {
				view = a.PhoneView(tc.path)
			}
			tt := ui.NewTesterWith(view, tc.w, tc.h, ui.TesterOptions{Dark: tc.dark})
			tt.SetScale(2)
			tt.Frame()
			if tc.do != nil {
				tc.do(a, tt)
			}
			tt.Frame()
			tt.Frame()
			nuitest.SavePNG(t, filepath.Join(dir, "native-"+tc.name+".png"), tt.Image())
		})
	}
}

// long is the sample with a conversation of n items.
type long struct {
	*client.Mock
	n int
}

func (l long) Session(ctx context.Context, id string) (*client.SessionDetail, error) {
	d, err := l.Mock.Session(ctx, id)
	if err != nil {
		return nil, err
	}
	d.Items = nil
	for i := 0; i < l.n; i++ {
		it := client.Item{ID: fmt.Sprintf("x%d", i), Kind: "agent", Text: fmt.Sprintf("Reply %d with `code` and **bold** text, long enough to wrap a line or two in the conversation's column.", i)}
		switch i % 4 {
		case 1:
			it = client.Item{ID: it.ID, Kind: "user", Text: fmt.Sprintf("Message %d", i)}
		case 2:
			it = client.Item{ID: it.ID, Kind: "tool", Tool: &client.ToolCall{Title: fmt.Sprintf("Read file%d.go", i), Kind: "read", Status: "completed"}}
		}
		d.Items = append(d.Items, it)
	}
	return d, nil
}

// A conversation of thousands of items builds only the rows in view.
func TestLongConversation(t *testing.T) {
	nui.SetLang("en")
	client.SetLanguage("en", true)
	nui.SyncReads = true

	b := nui.NewSourceBackend(long{client.NewMock(false), 3000}, nui.Platform{Sample: true})
	t.Cleanup(func() { b.Close() })
	a := nui.New(b, nui.Options{Start: "/session/a-backend", Sync: true})
	tt := ui.NewTester(a.View, 1440, 900)
	tt.Frame()
	if !tt.HasText("Reply 2996 with") && !tt.HasText("Message 2997") {
		t.Fatalf("the end not shown: %q", tt.Texts())
	}
	if tt.HasText("Message 1") {
		t.Error("the start built too")
	}
	start := time.Now()
	for i := 0; i < 20; i++ {
		tt.Wheel(1100, 400, 0, -300)
		tt.Frame()
	}
	// The time is checked on a developer's machine; CI runners draw on the
	// CPU (software rendering), where a frame's time says nothing about the app.
	if d := time.Since(start) / 20; d > 100*time.Millisecond && os.Getenv("GITHUB_ACTIONS") == "" {
		t.Errorf("a frame scrolling takes %v", d)
	}
}

func TestMentionAt(t *testing.T) {
	for _, tc := range []struct {
		text  string
		caret int
		start int
		word  string
	}{
		{"ask @Back", 9, 4, "Back"},
		{"@", 1, 0, ""},
		{"mail me@x.com", 13, -1, ""},
		{"no mention", 10, -1, ""},
		{"@前端 please", 3, 0, "前端"},
	} {
		s, w := mentionAt(tc.text, tc.caret)
		if s != tc.start || w != tc.word {
			t.Errorf("mentionAt(%q, %d) = %d %q", tc.text, tc.caret, s, w)
		}
	}
}

// TestRewindToAMessage: a user message's menu offers "Rewind to here"; after
// the confirmation the conversation ends before that message. An agent's
// message does not offer it.
func TestRewindToAMessage(t *testing.T) {
	a, m := newApp(t, "/session/a-lead", false)
	tt := ui.NewTester(a.View, 1440, 900)
	tt.Frame()
	if err := m.Prompt(t.Context(), "a-lead", client.PromptInput{Text: "Please rewind me"}); err != nil {
		t.Fatal(err)
	}
	// The sample agent answers a moment later; wait so the page is still.
	for i := 0; i < 200 && detail(t, m, "a-lead").Busy; i++ {
		time.Sleep(10 * time.Millisecond)
	}
	tt.Frame()
	tt.Frame()
	var user, reply client.Item
	for _, it := range detail(t, m, "a-lead").Items {
		if it.Kind == "user" && tt.HasText(it.Text) {
			user = it
		}
		if it.Kind == "agent" && tt.HasText(strings.SplitN(it.Text, "\n", 2)[0]) {
			reply = it
		}
	}
	if user.ID == "" || reply.ID == "" {
		t.Fatalf("no visible user or agent message: %q", tt.Texts())
	}
	if err := tt.RightClick(strings.SplitN(reply.Text, "\n", 2)[0]); err == nil && strings.Contains(strings.Join(tt.Menu(), "|"), "Rewind to here") {
		t.Errorf("an agent message offers rewind: %q", tt.Menu())
	}
	tt.CloseMenu()
	// Right-click beside the text (on the bubble), not on the selectable text.
	r, ok := tt.Find(user.Text)
	if !ok {
		t.Fatalf("no %q", user.Text)
	}
	tt.RightClickAt(r.X-4, r.Y+r.H/2)
	if !strings.Contains(strings.Join(tt.Menu(), "|"), "Rewind to here") {
		t.Fatalf("no Rewind to here in %q", tt.Menu())
	}
	if err := tt.ChooseMenuItem("Rewind to here"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("Rewind to this message? Files go back too. The later part is kept as a branch.") {
		t.Fatalf("no confirmation: %q", tt.Texts())
	}
	if err := tt.Click("Rewind to here"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	for _, it := range detail(t, m, "a-lead").Items {
		if it.Text == user.Text || it.Text == reply.Text {
			t.Errorf("%q is still there after the rewind", it.Text)
		}
	}
}

func TestMentionAFile(t *testing.T) {
	a, m := newApp(t, "/session/a-backend", false)
	tt := ui.NewTester(a.View, 1440, 900)
	tt.Frame()
	if err := tt.Click("Send a message"); err != nil {
		t.Fatal(err)
	}
	tt.Type("look at @auth/lo")
	tt.Frame()
	tt.Frame()
	if !tt.HasText("@internal/auth/login.go") || !tt.HasText("@internal/auth/login_test.go") || tt.HasText("@README.md") {
		t.Fatalf("no file menu: %q", tt.Texts())
	}
	tt.Key(0, ui.KeyTab)
	tt.Frame()
	if got := pageStateOf(a).states["a-backend"].comp.text; got != "look at @internal/auth/login.go " {
		t.Fatalf("Tab chose %q", got)
	}
	tt.Type("and @README")
	tt.Frame()
	tt.Frame()
	tt.Key(0, ui.KeyTab)
	tt.Frame()
	// Dropping the first mention from the text drops its path.
	cp := &pageStateOf(a).states["a-backend"].comp
	cp.text = strings.Replace(cp.text, "@internal/auth/login.go", "login.go", 1)
	n := len(detail(t, m, "a-backend").Items)
	send(&nui.Page{App: a}, pageStateOf(a).states["a-backend"], detail(t, m, "a-backend"))
	d := detail(t, m, "a-backend")
	if len(d.Items) != n+1 {
		t.Fatalf("not sent: %d items", len(d.Items))
	}
	if got := d.Items[n]; len(got.Files) != 1 || got.Files[0] != "README.md" || !strings.Contains(got.Text, "@README.md") {
		t.Errorf("sent %+v", got)
	}
}

func TestMentionATeammateSends(t *testing.T) {
	a, m := newApp(t, "/session/a-backend", false)
	tt := ui.NewTester(a.View, 1440, 900)
	tt.Frame()
	if err := tt.Click("Send a message"); err != nil {
		t.Fatal(err)
	}
	ws, _ := m.Workspace(t.Context())
	before := len(ws.Messages)
	n := len(detail(t, m, "a-backend").Items)
	fe := nameOf(t, m, "a-backend", "a-frontend")
	tt.Type("@" + fe + " use the new token ")
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	ws, _ = m.Workspace(t.Context())
	if len(ws.Messages) != before+1 {
		t.Fatalf("no team message: %d (before %d) text %q items %d", len(ws.Messages), before, pageStateOf(a).states["a-backend"].comp.text, len(detail(t, m, "a-backend").Items)-n)
	}
	if got := ws.Messages[before]; got.To != "a-frontend" || got.Text != "use the new token" {
		t.Errorf("sent %+v", got)
	}
	if len(detail(t, m, "a-backend").Items) != n {
		t.Error("the session was prompted too")
	}
	if !tt.HasText("Sent to " + fe) {
		t.Errorf("no toast: %q", tt.Texts())
	}
	// A mention in the middle is plain text for this session.
	tt.Type("ask @" + fe + " later")
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	ws, _ = m.Workspace(t.Context())
	if len(ws.Messages) != before+1 || len(detail(t, m, "a-backend").Items) != n+1 {
		t.Error("a mid-message mention was routed")
	}
}

func TestTeamTarget(t *testing.T) {
	d := &client.SessionDetail{Agent: client.Agent{ID: "me", TaskID: "t"}, Team: []client.Agent{
		{ID: "me", TaskID: "t", Name: "Me"},
		{ID: "fe", TaskID: "t", Name: "Frontend", Role: client.RoleWorker},
		{ID: "fe2", TaskID: "t", Name: "Front end", Role: client.RoleWorker},
		{ID: "sub", TaskID: "t", Name: "Sub", Role: client.RoleSubagent},
		{ID: "other", TaskID: "u", Name: "Other"},
	}}
	for _, tc := range []struct{ text, to, rest string }{
		{"@frontend do it", "fe", "do it"},
		{"@Frontend\nline", "fe", "line"},
		{"@Frontend", "", ""},
		{"@front do it", "", ""},
		{"@Front end do it", "fe2", "do it"},
		{"hi @Frontend", "", ""},
		{"@Me hi", "", ""},
		{"@Sub hi", "", ""},
		{"@Other hi", "", ""},
		{"@README.md read", "", ""},
	} {
		a, rest, ok := teamTarget(d, tc.text)
		if a.ID != tc.to || rest != tc.rest || ok != (tc.to != "") {
			t.Errorf("teamTarget(%q) = %q %q %v", tc.text, a.ID, rest, ok)
		}
	}
}

// TestContextUse: the header shows how full the context is; hidden when the
// size is unknown; only the percentage on a phone.
func TestContextUse(t *testing.T) {
	a, _ := newApp(t, "/session/a-lead", false)
	tt := ui.NewTester(a.View, 1440, 900)
	tt.Frame()
	if !tt.HasText("Context 62%") {
		t.Errorf("no context use: %q", tt.Texts())
	}
	a, _ = newApp(t, "/session/a-backend", true)
	tt = ui.NewTester(a.PhoneView("/session/a-backend"), 402, 874)
	tt.Frame()
	if !tt.HasText("93%") || tt.HasText("Context 93%") {
		t.Errorf("phone context use: %q", tt.Texts())
	}
	a, _ = newApp(t, "/session/a-explore", false)
	tt = ui.NewTester(a.View, 1440, 900)
	tt.Frame()
	for _, s := range tt.Texts() {
		if strings.HasPrefix(s, "Context ") {
			t.Errorf("context use of an unknown size: %q", s)
		}
	}
}

// nameOf is a teammate's name in a session's team.
func nameOf(t *testing.T, m *client.Mock, session, id string) string {
	t.Helper()
	for _, a := range detail(t, m, session).Team {
		if a.ID == id {
			return nui.RoleName(a)
		}
	}
	t.Fatalf("no %s in the team of %s", id, session)
	return ""
}
