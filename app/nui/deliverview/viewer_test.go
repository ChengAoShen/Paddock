package deliverview_test

import (
	"context"
	"os"
	"strings"
	"testing"

	s "github.com/egoist/mygo/style"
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

// The viewer of one deliverable, with its menu on a line under it.
func init() {
	nui.Register(nui.PageDef{Head: "view", Title: "View", OwnStage: true, View: func(p *nui.Page) {
		ui.Column().Style(s.Grow(1), s.MinHeight(0)).Children(func() {
			deliverview.Viewer(p, p.Rest, func() { p.Go("/home") }, nil)
		})
		nui.ContextMenu(ui.Text("ITS MENU"), func(m *nui.Menu) {
			for _, d := range p.Workspace().Deliverables {
				if d.ID == p.Rest {
					deliverview.Menu(p, d)(m)
				}
			}
		})
	}})
}

type prompts struct {
	*sample.Mock
	sent []string
}

const patch = "--- a/main.go\n+++ b/main.go\n@@ -1,2 +1,2 @@\n package main\n-var a = 1\n+var a = 2\n"

func (m *prompts) Workspace(ctx context.Context) (*client.Workspace, error) {
	w, err := m.Mock.Workspace(ctx)
	if w == nil {
		return w, err
	}
	cp := *w
	cp.Deliverables = append([]client.Deliverable{{ID: "d-diff", SessionID: "a-lead", Title: "fix.diff", Kind: "diff", Path: "fix.diff", Size: int64(len(patch)), Version: 1, Presented: true}}, w.Deliverables...)
	return &cp, err
}

func (m *prompts) File(ctx context.Context, ref string) (string, []byte, error) {
	if ref == "dlv:d-diff" {
		return "text/x-diff", []byte(patch), nil
	}
	return m.Mock.File(ctx, ref)
}

func (m *prompts) Prompt(ctx context.Context, id string, in client.PromptInput) error {
	m.sent = append(m.sent, in.Text)
	return nil
}

func ids(t *testing.T) map[string]client.Deliverable {
	w, err := sample.New(false).Workspace(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]client.Deliverable{}
	for _, d := range w.Deliverables {
		if _, ok := out[d.Kind]; !ok {
			out[d.Kind] = d
		}
	}
	return out
}

// Every kind of the sample shows, its head naming it, and a workspace read
// again with nothing new makes nothing anew.
func TestEveryKind(t *testing.T) {
	for kind, d := range ids(t) {
		t.Run(kind, func(t *testing.T) {
			a, _ := nuitest.App(t, sample.New(false), "en", "/view/"+d.ID)
			tt := nuitest.Window(t, a.View, 1200, 900)
			nuitest.Want(t, tt, deliverview.Title(d), "More", "Close")
			nuitest.Gone(t, tt, "Loading…")
			nuitest.Shot(t, tt, os.Getenv("NUI_SHOTS"), "view-"+kind)
			was := tt.Stats().Made
			a.Refresh()
			nuitest.Settle(tt)
			if n := tt.Stats().Made - was; n != 0 {
				t.Errorf("a read with nothing new made %d elements", n)
			}
		})
	}
}

// A picture wider than the viewer shows whole in its own proportions, no
// empty bands above and under it.
func TestWidePicture(t *testing.T) {
	d := ids(t)["image"]
	src := sample.New(false)
	_, b, err := src.File(t.Context(), client.DeliverableRef(d))
	if err != nil {
		t.Fatal(err)
	}
	img, _, err := nui.DecodePicture(b, 0)
	if err != nil {
		t.Fatal(err)
	}
	w, h := ui.ImageSize(img)
	a, _ := nuitest.App(t, src, "en", "/view/"+d.ID)
	tt := nuitest.Window(t, a.View, 700, 900)
	r, ok := tt.AccessByRole(ui.RoleButton, "Open larger")
	if !ok || r.UnclippedBounds.W >= w {
		t.Fatalf("the picture %v is not scaled down in %+v", w, r.UnclippedBounds)
	}
	if got, want := r.UnclippedBounds.H, r.UnclippedBounds.W*h/w; got-want > 3 || want-got > 3 {
		t.Errorf("%v high, want %v", got, want)
	}
}

// Renaming, sharing and removing go through the menu.
func TestMenuActions(t *testing.T) {
	d := ids(t)["markdown"]
	src := sample.New(false)
	a, _ := nuitest.App(t, src, "en", "/view/"+d.ID)
	tt := nuitest.Window(t, a.View, 1200, 900)
	menu := func(item string) {
		t.Helper()
		if err := tt.RightClick("ITS MENU"); err != nil {
			t.Fatal(err)
		}
		nuitest.Settle(tt)
		nuitest.Click(t, tt, item)
	}
	menu("Rename…")
	tt.Command("selectAll")
	tt.Type("Release notes")
	nuitest.Click(t, tt, "Rename")
	nuitest.Want(t, tt, "Release notes")
	menu("Share link…")
	nuitest.Want(t, tt, "Link expiry", "Optional passcode")
	nuitest.Click(t, tt, "Create link")
	nuitest.Want(t, tt, "Active share links", "Revoke")
	nuitest.Click(t, tt, "Revoke")
	nuitest.Gone(t, tt, "Active share links")
	tt.Key(0, ui.KeyEscape)
	nuitest.Settle(tt)
	menu("Remove from list")
	nuitest.Want(t, tt, "Undo")
}

// Notes on a diff's lines are sent to its agent as one message.
func TestAnnotations(t *testing.T) {
	src := &prompts{Mock: sample.New(false)}
	a, _ := nuitest.App(t, src, "en", "/view/d-diff")
	tt := nuitest.Window(t, a.View, 1200, 900)
	nuitest.Click(t, tt, "Annotate lines")
	line := ""
	for _, x := range tt.AccessAll() {
		if x.Role == ui.RoleButton && strings.HasPrefix(x.Name, "+") {
			line = x.Name
			break
		}
	}
	nuitest.Click(t, tt, line)
	tt.Type("Why this one?")
	tt.Frame()
	nuitest.Click(t, tt, "Save")
	nuitest.Want(t, tt, "1 annotations", "Why this one?")
	nuitest.Click(t, tt, "Send all to agent")
	if len(src.sent) != 1 || !strings.Contains(src.sent[0], "Why this one?") {
		t.Fatalf("sent %q", src.sent)
	}
	nuitest.Gone(t, tt, "1 annotations")
}

// more is the sample with a binary file whose kind says code, and a video;
// it counts the video's reads.
type more struct {
	*sample.Mock
	reads int
}

func (m *more) Workspace(ctx context.Context) (*client.Workspace, error) {
	w, err := m.Mock.Workspace(ctx)
	if w == nil {
		return w, err
	}
	cp := *w
	cp.Deliverables = append([]client.Deliverable{
		{ID: "d-bin", SessionID: "a-lead", Title: "data.bin", Kind: "code", Path: "out/data.bin", Size: 16, Version: 1, Presented: true},
		{ID: "d-vid", SessionID: "a-lead", Title: "demo.mp4", Kind: "video", Path: "out/demo.mp4", Mime: "video/mp4", Size: 64 << 20, Version: 1, Presented: true},
	}, w.Deliverables...)
	return &cp, err
}

func (m *more) File(ctx context.Context, ref string) (string, []byte, error) {
	switch ref {
	case "dlv:d-bin":
		return "application/octet-stream", []byte{0, 0, 0, 0x20, 'f', 't', 'y', 'p', 0xff, 0xfe, 0, 1, 2, 3, 4, 5}, nil
	case "dlv:d-vid":
		m.reads++
		return "video/mp4", make([]byte, 16), nil
	}
	return m.Mock.File(ctx, ref)
}

// A file that is not text is never drawn as text; a video is played by the
// system where there is no web view, and not read whole.
func TestNotText(t *testing.T) {
	src := &more{Mock: sample.New(false)}
	a, _ := nuitest.App(t, src, "en", "/view/d-bin")
	tt := nuitest.Window(t, a.View, 1200, 900)
	nuitest.Want(t, tt, "This file can't be previewed")
	nuitest.Gone(t, tt, "ftyp")
	for _, phone := range []bool{false, true} {
		a, _ := nuitest.App(t, src, "en", "/view/d-vid", nui.Platform{Sample: true, Phone: phone, ShellVersion: "test"})
		view, w := a.View, float32(1200)
		if phone {
			view, w = a.PhoneView("/view/d-vid"), 402
		}
		nuitest.Want(t, nuitest.Window(t, view, w, 900), "Plays in the system's player")
	}
	if src.reads != 0 {
		t.Errorf("the video was read whole %d times", src.reads)
	}
}

// revealing is a shell that shows files in its file manager.
type revealing struct {
	*nui.SourceBackend
	paths *[]string
}

func (r revealing) Reveal(path string) { *r.paths = append(*r.paths, path) }

// Show in Finder shows the file itself, selected, not only its folder.
func TestReveal(t *testing.T) {
	nuitest.SetLang(t, "en")
	var got []string
	b := nui.NewSourceBackend(sample.New(false), nui.Platform{OS: "darwin", Sample: true, ShellVersion: "test"})
	t.Cleanup(func() { b.Close() })
	a := nui.New(revealing{b, &got}, nui.Options{Start: "/view/d-notes", Sync: true})
	t.Cleanup(a.Close)
	tt := nuitest.Window(t, a.View, 1200, 900)
	if err := tt.RightClick("ITS MENU"); err != nil {
		t.Fatal(err)
	}
	nuitest.Settle(tt)
	nuitest.Click(t, tt, "Show in Finder")
	if len(got) != 1 || !strings.HasSuffix(got[0], "docs/passkey-design.md") {
		t.Fatalf("revealed %q, want the design notes' file", got)
	}
}

// The menu gives it to an event of the plan, whose tag its card shows.
func TestAssignEvent(t *testing.T) {
	src := sample.New(false)
	event, err := src.CreateDeadline(t.Context(), client.Deadline{Title: "Launch review event"})
	if err != nil {
		t.Fatal(err)
	}
	a, _ := nuitest.App(t, src, "en", "/view/d-notes")
	tt := nuitest.Window(t, a.View, 1200, 900)
	if err := tt.RightClick("ITS MENU"); err != nil {
		t.Fatal(err)
	}
	nuitest.Settle(tt)
	nuitest.Click(t, tt, "Assign to event", event.Title)
	for _, d := range a.Workspace().Deliverables {
		if d.ID == "d-notes" && d.EventID != event.ID {
			t.Errorf("event %q", d.EventID)
		}
	}
}

// One written several times has a choice of versions in its head.
func TestVersions(t *testing.T) {
	a, _ := nuitest.App(t, sample.New(false), "en", "/view/d-shot")
	tt := nuitest.Window(t, a.View, 1200, 900)
	nuitest.Want(t, tt, "v2 · latest")
	if ref := client.DeliverableRef(client.Deliverable{ID: "x", Version: 1, Latest: 2}); !strings.Contains(ref, "@1") {
		t.Errorf("an older one's ref %q", ref)
	}
}
