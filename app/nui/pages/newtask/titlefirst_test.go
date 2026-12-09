package newtask

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
	"paddock/app/nui/nuitest"
)

// The task's title leads the page, in the Project step; the last step is
// named for what it is ("What the agent does") and its box is the Prompt.
// NEWTASK_SHOTS=<dir> saves the picture.
func TestTitleLeadsAndPromptIsNamed(t *testing.T) {
	client.SetLanguage("zh", false)
	nui.SetLang("zh")
	t.Cleanup(func() { nui.SetLang("en"); client.SetLanguage("en", true) })
	b := nui.NewSourceBackend(client.NewMock(false), nui.Platform{Sample: true, ShellVersion: "test"})
	t.Cleanup(func() { b.Close() })
	a := nui.New(b, nui.Options{Start: "/new", Sync: true})
	t.Cleanup(a.Close)
	a.SaveSettings(func(st *nui.Settings) { st.Language = "zh" })
	tt := ui.NewTester(a.View, 1440, 2600)
	tt.Frame()
	tt.Frame()
	y := func(name string, role ui.Role) float32 {
		t.Helper()
		for _, e := range tt.AccessAll() {
			if e.Name == name && (role == 0 || e.Role == role) && e.Bounds.W > 0 {
				return e.Bounds.Y
			}
		}
		t.Fatalf("no %q: %q", name, tt.Texts())
		return 0
	}
	title := y("标题（可选）", 0)
	if wf := y("工作流", 0); title > wf {
		t.Errorf("the title (y %v) comes after the workflow (y %v)", title, wf)
	}
	what, prompt := y("Agent 做什么", 0), y("提示词", 0)
	if prompt < what {
		t.Errorf("提示词 (y %v) is not under its step Agent 做什么 (y %v)", prompt, what)
	}
	n := 0
	for _, s := range tt.Texts() {
		if s == "标题（可选）" {
			n++
		}
	}
	if n > 2 { // its label and the field's name
		t.Errorf("the title shows %d times", n)
	}
	if dir := os.Getenv("NEWTASK_SHOTS"); dir != "" {
		nuitest.SavePNG(t, filepath.Join(dir, "new-title-first-zh-1440.png"), tt.Image())
	}
}
