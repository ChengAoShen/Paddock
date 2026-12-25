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
	"paddock/app/client/sample"
	"paddock/app/nui"
	"paddock/app/nui/nuitest"
)

func TestSessionShowsTheConversation(t *testing.T) {
	a, _ := newApp(t, "/session/a-lead", false)
	tt := window(t, a.View, 1440, 900)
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
	// A running tool shows the end of its output without being opened.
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

// The plan is a line over the composer, "Plan 2/6 · the item in
// progress"; a click opens its list and closes it again.
func TestPlanLine(t *testing.T) {
	a, _ := newApp(t, "/session/a-lead", false)
	tt := window(t, a.View, 1440, 900)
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
	bt := window(t, b.View, 1440, 900)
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
	got := handedFrom(cur, &client.Workspace{Agents: []client.Agent{cur, old}})
	if len(got) != 1 || got[0].ID != "old" {
		t.Fatalf("handedFrom = %+v", got)
	}
	if got := handedFrom(old, &client.Workspace{Agents: []client.Agent{cur, old}}); len(got) != 0 {
		t.Errorf("the history has a line too: %+v", got)
	}
}

// A conversation's sidebar opens its team's tree, the team's sub-agents,
// forks and advisors included; a conversation handed off is not a row.
func TestSidebarHasTheTeam(t *testing.T) {
	a, m := newApp(t, "/session/a-backend", false)
	tt := window(t, a.View, 1440, 900)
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
	tt := window(t, a.View, 1440, 900)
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
	if st := pageStateOf(a).states["a-backend"]; st.comp.text.Peek() != "" {
		t.Errorf("draft kept after sending: %q", st.comp.text.Peek())
	}
	tt.Frame()
	if !tt.HasText("please") {
		t.Errorf("sent message not shown: %q", tt.Texts())
	}
}

func TestSlashMenu(t *testing.T) {
	a, _ := newApp(t, "/session/a-backend", false)
	tt := window(t, a.View, 1440, 900)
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
	if got := pageStateOf(a).states["a-backend"].comp.text.Peek(); got != "/review " {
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
	tt := window(t, a.View, 1440, 900)
	tt.Frame()
	message, ok := tt.Find("Edit internal/auth/passkey.go")
	if !ok {
		t.Fatalf("no message in the conversation: %q", tt.Texts())
	}
	path := filepath.Join(t.TempDir(), "from-finder.txt")
	if err := os.WriteFile(path, []byte("attach this"), 0o644); err != nil {
		t.Fatal(err)
	}
	if !tt.DropFiles(ui.Point{X: message.X + message.W/2, Y: message.Y + message.H/2}, path) {
		t.Fatal("the conversation took no files")
	}
	if got := pageStateOf(a).states["a-backend"].comp.ats.List.Peek(); len(got) != 1 || got[0].Name != "from-finder.txt" {
		t.Fatalf("composer attachments: %+v", got)
	}
}

func TestPasteAndDropFiles(t *testing.T) {
	a, m := newApp(t, "/session/a-backend", false)
	tt := window(t, a.View, 1440, 900)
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
	if len(st.comp.ats.List.Peek()) != 2 || !st.comp.ats.List.Peek()[1].Image() || st.comp.ats.List.Peek()[1].Bmp == nil {
		t.Fatalf("image not attached: %+v", st.comp.ats.List.Peek())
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
	if !tt.DropFiles(ui.Point{X: r.X + 20, Y: r.Y + 10}, other, big) {
		t.Fatal("the composer took no files")
	}
	tt.Frame()
	if len(st.comp.ats.List.Peek()) != 3 || st.comp.ats.List.Peek()[2].Name != "spec.md" {
		t.Fatalf("drop: %+v", st.comp.ats.List.Peek())
	}
	// The thumbnail's remove button (the first) takes the image off.
	if err := tt.Click("Remove"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if len(st.comp.ats.List.Peek()) != 2 || st.comp.ats.List.Peek()[0].Image() || st.comp.ats.List.Peek()[1].Image() {
		t.Fatalf("remove: %+v", st.comp.ats.List.Peek())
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
	tt := window(t, a.View, 1440, 900)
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

// What happened around the conversation reads as quiet lines of it.
func TestNoteLines(t *testing.T) {
	a, _ := newApp(t, "/session/a-lead", false)
	tt := window(t, a.View, 1440, 1500)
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
	if got := noteText(&client.Note{Kind: "model_refused", Agent: "Codex", Title: "gpt-9"}); got != "Codex 没能切换到 gpt-9，仍在用 它自己的默认模型" {
		t.Errorf("zh: %q", got)
	}
	// Claude Code's own model words in the page's language, not its English.
	if got := noteText(&client.Note{Kind: "model_refused", Agent: "Claude Code", Title: "fake-1", Detail: "Default (recommended)"}); got != "Claude Code 没能切换到 fake-1，仍在用 默认（推荐）" {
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
	tt := window(t, a.View, 1440, 1500)
	tt.Frame()
	if err := tt.Click("Image"); err != nil {
		t.Fatalf("no image under the tool card: %v", err)
	}
	tt.Frame()
	if st := pageStateOf(a).states["a-frontend"]; st.viewer.Ref() != "att:mock-design" {
		t.Fatalf("the image did not open: %q", st.viewer.Ref())
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if st := pageStateOf(a).states["a-frontend"]; st.viewer.IsOpen() {
		t.Errorf("the image did not close: %q", st.viewer.Ref())
	}
}

func TestPhoneLayout(t *testing.T) {
	a, _ := newApp(t, "/session/a-backend", true)
	tt := window(t, a.PhoneView("/session/a-backend"), 402, 874)
	tt.Frame()
	for _, s := range []string{"Back", "More", "Changes 3", "Attach"} {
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
	if got := pageStateOf(a).states["a-backend"].comp.text.Peek(); got != "one\ntwo" {
		t.Errorf("phone draft %q", got)
	}
	if err := tt.Click("Changes 3"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("Checkpoints") {
		t.Errorf("no changes: %q", tt.Texts())
	}
}

// A phone attaches by one "+": its sheet has Camera, Photos and Files, and
// no picture or paperclip buttons are left. Camera takes a photo, Photos
// opens the library; a video attached says the agents cannot watch it.
func TestPhoneAttachMenu(t *testing.T) {
	picked, captured := make(chan bool, 1), make(chan bool, 1)
	pick, capture := nui.PickFiles, nui.CapturePhoto
	t.Cleanup(func() { nui.PickFiles, nui.CapturePhoto = pick, capture })
	nui.PickFiles = func(images bool) ([]string, error) { picked <- images; return nil, nil }
	nui.CapturePhoto = func() (string, error) { captured <- true; return "", nil }

	a, _ := newApp(t, "/session/a-backend", true)
	tt := window(t, a.PhoneView("/session/a-backend"), 402, 874)
	tt.Frame()
	for _, s := range []string{"Add photos", "Attach files", "Attach images or files"} {
		if _, ok := tt.Find(s); ok {
			t.Errorf("%q is still on the phone", s)
		}
	}
	open := func() {
		t.Helper()
		if err := tt.Click("Attach"); err != nil {
			t.Fatal(err)
		}
		for range 3 {
			tt.Frame()
		}
	}
	open()
	for _, s := range []string{"Camera", "Photos", "Files"} {
		r, ok := tt.Find(s)
		if !ok {
			t.Fatalf("no %q in the attach menu: %q", s, tt.Texts())
		}
		if r.Y < 874-260 {
			t.Errorf("%q is at y=%v, not in a sheet at the bottom", s, r.Y)
		}
	}
	wait := func(ch chan bool, what string) bool {
		t.Helper()
		select {
		case v := <-ch:
			return v
		case <-time.After(5 * time.Second):
			t.Fatalf("%s was not asked for", what)
			return false
		}
	}
	if err := tt.Click("Camera"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	wait(captured, "the camera")
	open()
	if err := tt.Click("Photos"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !wait(picked, "the photo library") {
		t.Error("Photos opened the files, not the photo library")
	}

	ats := stateOf(a, "a-backend").comp.ats
	ats.Add(nui.NewAttachment("IMG_0001.MOV", []byte("\x00\x00\x00\x14ftypqt  ")))
	tt.Frame()
	if ats.List.Peek()[0].Image() {
		t.Error("a video was attached as an image")
	}
	if !tt.HasText("Video: sent as a file; agents can't watch it") {
		t.Errorf("no line under the video: %q", tt.Texts())
	}
}

func TestSplitPanel(t *testing.T) {
	a, _ := newApp(t, "/session/a-lead", false)
	tt := win(t, a, 1440, 900)
	menu(t, tt, "More", "More", "Split into lines…")
	nuitest.Want(t, tt, "This conversation becomes", "Their lead")
	// A line's place, "1/3": how many there are.
	lines := func() int {
		for n := range 9 {
			if has(tt, fmt.Sprintf("1/%d", n)) {
				return n
			}
		}
		return 0
	}
	n := lines()
	if n < 2 {
		t.Fatalf("%d lines suggested: %q", n, tt.Texts())
	}
	nuitest.Click(t, tt, "Merge with the next line")
	if lines() != n-1 {
		t.Errorf("merge: %d lines of %d", lines(), n)
	}
	// Escape closes it.
	tt.Key(0, ui.KeyEscape)
	nuitest.Settle(tt)
	if tt.HasText("This conversation becomes") {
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
		w, h       float32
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
			menu(t, tt, "More", "More", "Split into lines…")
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
			tt := window(t, view, tc.w, tc.h, ui.TesterOptions{Dark: tc.dark})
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
	*sample.Mock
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
	a, _ := newAppOn(t, func(m *sample.Mock) client.Source { return long{m, 3000} }, "/session/a-backend", false)
	tt := window(t, a.View, 1440, 900)
	tt.Frame()
	if !tt.HasText("Reply 2996 with") && !tt.HasText("Message 2997") {
		t.Fatalf("the end not shown: %q", tt.Texts())
	}
	if tt.HasText("Message 1") {
		t.Error("the start built too")
	}
	start := time.Now()
	for i := 0; i < 20; i++ {
		tt.Scroll(ui.Point{X: 1100, Y: 400}, 0, -300)
		tt.Frame()
	}
	// The time is checked on a developer's machine; CI runners draw on the
	// CPU (software rendering), and the race detector slows every memory
	// access, where a frame's time says nothing about the app.
	if d := time.Since(start) / 20; d > 100*time.Millisecond && os.Getenv("GITHUB_ACTIONS") == "" && !raceDetector {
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

func TestMentionAFile(t *testing.T) {
	a, m := newApp(t, "/session/a-backend", false)
	tt := window(t, a.View, 1440, 900)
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
	if got := pageStateOf(a).states["a-backend"].comp.text.Peek(); got != "look at @internal/auth/login.go " {
		t.Fatalf("Tab chose %q", got)
	}
	tt.Type("and @README")
	tt.Frame()
	tt.Frame()
	tt.Key(0, ui.KeyTab)
	tt.Frame()
	// Dropping the first mention from the text drops its path.
	cp := stateOf(a, "a-backend").comp
	cp.text.Set(strings.Replace(cp.text.Peek(), "@internal/auth/login.go", "login.go", 1))
	n := len(detail(t, m, "a-backend").Items)
	tt.Key(0, ui.KeyEnter)
	nuitest.Settle(tt)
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
	tt := window(t, a.View, 1440, 900)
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
		t.Fatalf("no team message: %d (before %d) text %q items %d", len(ws.Messages), before, pageStateOf(a).states["a-backend"].comp.text.Peek(), len(detail(t, m, "a-backend").Items)-n)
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
// size is unknown; on a phone only once it is nearly full.
func TestContextUse(t *testing.T) {
	a, _ := newApp(t, "/session/a-lead", false)
	tt := window(t, a.View, 1440, 900)
	tt.Frame()
	if !tt.HasText("Context 62%") {
		t.Errorf("no context use: %q", tt.Texts())
	}
	a, _ = newApp(t, "/session/a-backend", true)
	tt = window(t, a.PhoneView("/session/a-backend"), 402, 874)
	tt.Frame()
	if !tt.HasText("Context 93%") {
		t.Errorf("phone context use: %q", tt.Texts())
	}
	a, _ = newApp(t, "/session/a-lead", true)
	tt = window(t, a.PhoneView("/session/a-lead"), 402, 874)
	tt.Frame()
	if tt.HasText("Context 62%") {
		t.Errorf("a phone says a context with room: %q", tt.Texts())
	}
	a, _ = newApp(t, "/session/a-explore", false)
	tt = window(t, a.View, 1440, 900)
	tt.Frame()
	for _, s := range tt.Texts() {
		if strings.HasPrefix(s, "Context ") {
			t.Errorf("context use of an unknown size: %q", s)
		}
	}
}

// nameOf is a teammate's name in a session's team.
func nameOf(t *testing.T, m *sample.Mock, session, id string) string {
	t.Helper()
	for _, a := range detail(t, m, session).Team {
		if a.ID == id {
			return nui.RoleName(a)
		}
	}
	t.Fatalf("no %s in the team of %s", id, session)
	return ""
}
