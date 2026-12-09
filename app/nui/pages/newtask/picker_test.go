package newtask_test

import (
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
)

// openPicker is the new-project page with the folder picker open, in lang,
// at w×h.
func openPicker(t *testing.T, lang string, w, h int) (*ui.Tester, *recordTasks) {
	t.Helper()
	nui.SetLang(lang)
	nui.SyncReads = true
	t.Cleanup(func() { nui.SyncReads = false; nui.SetLang("en") })
	client.Language, client.EnglishRoles = "en", true
	src := &recordTasks{Mock: client.NewMock(false)}
	b := nui.NewSourceBackend(src, nui.Platform{Sample: true, ShellVersion: "test"})
	t.Cleanup(func() { b.Close() })
	a := nui.New(b, nui.Options{Start: "/new", Sync: true})
	t.Cleanup(a.Close)
	a.SaveSettings(func(s *nui.Settings) { s.Language = lang })
	tt := ui.NewTester(a.View, w, h)
	frames(tt, 3)
	if err := tt.Click(nui.T("New project…")); err != nil {
		t.Fatalf("no New project…: %q", tt.Texts())
	}
	frames(tt, 2)
	if err := tt.Click(nui.T("Browse…")); err != nil {
		t.Fatalf("no Browse…: %q", tt.Texts())
	}
	frames(tt, 2)
	return tt, src
}

// A folder the machine has not let Paddock read (macOS holds Downloads
// while it asks at that machine) says so in one line; the folder shown
// before stays, and the picker goes on: another folder, a disk, a recent
// project.
func TestFolderPickerRefused(t *testing.T) {
	tt, src := openPicker(t, "en", 1440, 2400)
	for _, s := range []string{"Home", "Disks", "Extend1", "Recent projects", "Paddock", "Downloads"} {
		if !tt.HasText(s) {
			t.Fatalf("no %q in the picker: %q", s, tt.Texts())
		}
	}
	if err := tt.Click("Downloads"); err != nil {
		t.Fatal(err)
	}
	frames(tt, 2)
	refused := "Studio Mac has not let Paddock open this folder: allow it on that machine (System Settings › Privacy & Security › Files and Folders), or pick another."
	if !tt.HasText(refused) || !tt.HasText("/Users/demo") || !tt.HasText("Projects") {
		t.Fatalf("no refusal line over home: %q", tt.Texts())
	}
	if err := tt.Click("Extend1"); err != nil {
		t.Fatal(err)
	}
	frames(tt, 2)
	if tt.HasText(refused) || !tt.HasText("/Volumes/Extend1") || !tt.HasText("render-farm") && !tt.HasText("Archive") {
		t.Fatalf("the disk: %q", tt.Texts())
	}
	if err := tt.Click("Projects"); err != nil {
		t.Fatal(err)
	}
	frames(tt, 2)
	if !tt.HasText("/Volumes/Extend1/Projects") || !tt.HasText("render-farm") {
		t.Fatalf("in the disk's Projects: %q", tt.Texts())
	}
	if err := tt.Click("Use this folder"); err != nil {
		t.Fatal(err)
	}
	frames(tt, 2)
	if tt.HasText("Folders on Studio Mac") {
		t.Fatal("the picker stays open")
	}
	typeInto(t, tt, "What should the agent do? You can leave it empty", "Look around")
	if err := tt.Click("Start"); err != nil {
		t.Fatal(err)
	}
	frames(tt, 2)
	if len(src.made) != 1 || src.made[0].ProjectPath != "/Volumes/Extend1/Projects" {
		t.Fatalf("started with %+v, want the disk's folder", src.made)
	}

	// Opened on a typed folder it cannot list: the line, and home under it;
	// the typed path is still what the project starts in.
	tt, src = openPicker(t, "en", 1440, 2400)
	if err := tt.Click("Cancel"); err != nil {
		t.Fatal(err)
	}
	frames(tt, 2)
	typeInto(t, tt, "~/Projects/my-app", "~/Downloads/held")
	if err := tt.Click("Browse…"); err != nil {
		t.Fatal(err)
	}
	frames(tt, 2)
	if !tt.HasText("Studio Mac has no such folder.") || !tt.HasText("Documents") {
		t.Fatalf("home after a typed folder it cannot list: %q", tt.Texts())
	}
	if err := tt.Click("Cancel"); err != nil {
		t.Fatal(err)
	}
	frames(tt, 2)
	typeInto(t, tt, "What should the agent do? You can leave it empty", "Look around")
	if err := tt.Click("Start"); err != nil {
		t.Fatal(err)
	}
	frames(tt, 2)
	if len(src.made) != 1 || src.made[0].ProjectPath != "~/Downloads/held" {
		t.Fatalf("started with %+v, want the typed path", src.made)
	}
}

// Pictures of the picker for a look: NUI_SHOTS=<dir> go test
// ./nui/pages/newtask -run TestFolderPickerShots.
func TestFolderPickerShots(t *testing.T) {
	dir := os.Getenv("NUI_SHOTS")
	if dir == "" {
		t.Skip("NUI_SHOTS not set")
	}
	for _, v := range []struct {
		name string
		w, h int
	}{{"wide", 1440, 900}, {"narrow", 520, 900}} {
		tt, _ := openPicker(t, "zh", v.w, v.h)
		tt.SetScale(2)
		if err := tt.Click("Downloads"); err != nil {
			t.Fatal(err)
		}
		frames(tt, 3)
		f, err := os.Create(filepath.Join(dir, "picker-refused-zh-"+v.name+".png"))
		if err != nil {
			t.Fatal(err)
		}
		if err := png.Encode(f, tt.Image()); err != nil {
			t.Fatal(err)
		}
		f.Close()
	}
}
