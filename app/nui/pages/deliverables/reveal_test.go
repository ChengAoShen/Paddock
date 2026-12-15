package deliverables

import (
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"paddock/app/client/sample"
	"paddock/app/nui"
)

// revealing is a shell that shows files in its file manager.
type revealing struct {
	*nui.SourceBackend
	paths *[]string
}

func (r revealing) Reveal(path string) { *r.paths = append(*r.paths, path) }

// Show in Finder shows the file itself, selected, through the shell; not
// only the folder it is in.
func TestDeliverablesRevealsFile(t *testing.T) {
	zhApp(t, "/deliverables", 1440) // the language and the control row, put back after
	var got []string
	b := nui.NewSourceBackend(linkSample{sample.New(false)}, nui.Platform{OS: "darwin", Sample: true, ShellVersion: "test"})
	t.Cleanup(func() { b.Close() })
	a := nui.New(revealing{b, &got}, nui.Options{Start: "/deliverables", Sync: true})
	t.Cleanup(a.Close)
	a.SaveSettings(func(s *nui.Settings) { s.Language = "zh" })
	tt := ui.NewTester(a.View, 1440, 900)
	frames(tt)
	if err := tt.RightClick("设计笔记"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.ChooseMenuItem("在 Finder 中显示"); err != nil {
		t.Fatal(err)
	}
	frames(tt)
	if len(got) != 1 || !strings.HasSuffix(got[0], "docs/passkey-design.md") {
		t.Fatalf("revealed %q, want the design notes' file", got)
	}
}
