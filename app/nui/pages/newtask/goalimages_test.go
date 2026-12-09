package newtask_test

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
	"paddock/app/nui/nuitest"
)

// A picture dropped on a goal's text goes with the goal (it was dropped:
// the goal was set with its words only).
func TestStartGoalCarriesImages(t *testing.T) {
	nui.SetLang("en")
	client.Language, client.EnglishRoles = "en", true
	mock := client.NewMock(false)
	src := &recordTasks{Mock: mock}
	b := nui.NewSourceBackend(src, nui.Platform{Sample: true, ShellVersion: "test"})
	t.Cleanup(func() { b.Close() })
	a := nui.New(b, nui.Options{Start: "/new", Sync: true})
	t.Cleanup(a.Close)
	tt := ui.NewTester(a.View, 1440, 2400)
	frames(tt, 3)
	if err := tt.Click("Work toward a goal"); err != nil {
		t.Fatal(err)
	}
	frames(tt, 2)
	r, ok := tt.Find("What should be true when it is done?")
	if !ok {
		t.Fatalf("no goal text: %q", tt.Texts())
	}
	typeInto(t, tt, "What should be true when it is done?", "The page looks like this")
	pic := filepath.Join(t.TempDir(), "shot.png")
	nuitest.SavePNG(t, pic, tt.Image())
	if !tt.DropFiles(r.X+4, r.Y+4, pic) {
		t.Fatal("the drop was not taken")
	}
	frames(tt, 2)
	if err := tt.Click("Start"); err != nil {
		t.Fatal(err)
	}
	frames(tt, 3)
	p := a.Router.Path()
	if !strings.HasPrefix(p, "/session/") {
		t.Fatalf("went to %q after Start", p)
	}
	if n := mock.GoalImageCount(strings.TrimPrefix(p, "/session/")); n != 1 {
		t.Errorf("the goal was set with %d pictures, want 1", n)
	}
}
