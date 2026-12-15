package deliverables

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/client/sample"
	"paddock/app/nui"
)

const testPatch = "--- a/sample.go\n+++ b/sample.go\n@@ -7,2 +9,2 @@\n-old\n+new\n context\n"

type reviewSample struct {
	*sample.Mock
	prompts []string
	options client.PublishOptions
}

func (s *reviewSample) Prompt(ctx context.Context, id string, in client.PromptInput) error {
	s.prompts = append(s.prompts, id+" "+in.Text)
	return nil
}
func (s *reviewSample) Publish(ctx context.Context, id string, opts client.PublishOptions) (*client.Publication, error) {
	s.options = opts
	return s.Mock.Publish(ctx, id, opts)
}
func (s *reviewSample) File(ctx context.Context, ref string) (string, []byte, error) {
	if ref == "dlv:d-review" {
		return "text/plain", []byte(testPatch), nil
	}
	return s.Mock.File(ctx, ref)
}
func (s *reviewSample) Workspace(ctx context.Context) (*client.Workspace, error) {
	w, err := s.Mock.Workspace(ctx)
	if err != nil {
		return nil, err
	}
	for i := range w.Deliverables {
		if w.Deliverables[i].ID == "d-notes" {
			w.Deliverables[i].Kind = "diff"
			w.Deliverables[i].ID = "d-review"
		}
	}
	return w, nil
}

func domain4App(t *testing.T, path string, source client.Source) (*nui.App, *ui.Tester, func()) {
	t.Helper()
	nui.SetLang("en")
	client.SetLanguage("en", true)
	nui.SyncReads = true
	t.Cleanup(func() { nui.SyncReads = false })
	b := nui.NewSourceBackend(source, nui.Platform{Sample: true, ShellVersion: "test"})
	t.Cleanup(func() { b.Close() })
	a := nui.New(b, nui.Options{Start: path, Sync: true})
	t.Cleanup(a.Close)
	a.SaveSettings(func(s *nui.Settings) { s.Language = "en" })
	updates := make(chan func(), 256)
	a.Attach(func(f func()) { updates <- f })
	tt := ui.NewTester(a.View, 1440, 900)
	refresh := func() {
		for range 4 {
			for len(updates) > 0 {
				(<-updates)()
			}
			tt.Frame()
		}
	}
	refresh()
	return a, tt, refresh
}

func domainClick(t *testing.T, tt *ui.Tester, label string) {
	t.Helper()
	if err := tt.Click(label); err != nil {
		t.Fatalf("%v; text %q", err, tt.Texts())
	}
	frames(tt)
}

func TestDiffAnnotationsBatch(t *testing.T) {
	source := &reviewSample{Mock: sample.New(false)}
	_, tt, refresh := domain4App(t, "/deliverables/d-review", source)
	refresh()
	domainClick(t, tt, "Annotate lines")
	note := func(line, text string) {
		domainClick(t, tt, line)
		tt.Type(text)
		frames(tt)
		domainClick(t, tt, "Save")
	}
	note("-7 old", "first")
	note("+9 new", "keep")
	note(" 10 context", "remove me")
	note("-7 old", " edited")
	domainClick(t, tt, " 10 context")
	domainClick(t, tt, "Delete")
	if !tt.HasText("2 annotations") {
		t.Fatal(tt.Texts())
	}
	domainClick(t, tt, "Send all to agent")
	refresh()
	if len(source.prompts) != 1 {
		t.Fatalf("prompts %q", source.prompts)
	}
	message := source.prompts[0]
	for _, part := range []string{"a-lead", "sample.go", "old line 7", "new line 9", "> old", "edited", "> new", "keep"} {
		if !strings.Contains(message, part) {
			t.Errorf("missing %q in %q", part, message)
		}
	}
	if strings.Contains(message, "remove me") || tt.HasText("2 annotations") {
		t.Fatal(message, tt.Texts())
	}
}

func moreMenu(t *testing.T, tt *ui.Tester, path ...string) {
	t.Helper()
	header, ok := tt.Find("Close")
	if !ok {
		t.Fatal("viewer header missing")
	}
	tt.ClickAt(header.X-20, header.Y+header.H/2)
	frames(tt)
	if err := tt.ChooseMenuItem(path...); err != nil {
		t.Fatalf("%v; menu %q", err, tt.Menu())
	}
	frames(tt)
}

func TestDeliverableShareLink(t *testing.T) {
	source := &reviewSample{Mock: sample.New(false)}
	a, tt, refresh := domain4App(t, "/deliverables/d-review", source)
	moreMenu(t, tt, "Share link…")
	refresh()
	domainClick(t, tt, "Optional passcode")
	tt.Type("test passcode")
	domainClick(t, tt, "Create link")
	refresh()
	if source.options.TTLSeconds == nil || *source.options.TTLSeconds != 604800 || source.options.Passcode != "test passcode" {
		t.Fatal(source.options)
	}
	if !tt.HasText("Copy link") || tt.HasText("test passcode") {
		t.Fatalf("missing link or retained passcode: %q", tt.Texts())
	}
	domainClick(t, tt, "Copy link")
	if url := tt.Clipboard(); url == "" || !tt.HasText(url) {
		t.Fatalf("clipboard %q: %q", url, tt.Texts())
	}
	domainClick(t, tt, "Revoke")
	refresh()
	if tt.HasText("Copy link") {
		t.Fatal("share still visible")
	}
	tt.Key(0, ui.KeyEscape)
	frames(tt)
	if tt.HasText("Create link") {
		t.Fatal("Escape did not close share dialog")
	}
	_ = a
}

func TestDeliverableAssignEvent(t *testing.T) {
	source := sample.New(false)
	event, err := source.CreateDeadline(context.Background(), client.Deadline{Title: "Launch review event"})
	if err != nil {
		t.Fatal(err)
	}
	a, tt, refresh := domain4App(t, "/deliverables/d-notes", source)
	moreMenu(t, tt, "Assign to event", event.Title)
	refresh()
	if !slices.Contains(tt.Texts(), event.Title) {
		t.Fatalf("missing event tag in %q", tt.Texts())
	}
	for _, d := range a.Workspace().Deliverables {
		if d.ID == "d-notes" && d.EventID != event.ID {
			t.Fatalf("event ID %q", d.EventID)
		}
	}
}
