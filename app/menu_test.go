package main

import (
	"runtime"
	"testing"

	"github.com/egoist/mygo"
)

// The ☰'s drawn menu (Windows and Linux) has the system menu's items:
// labels without their &-mnemonics, shortcuts as those systems write
// them, no hidden items and no empty group lines.
func TestDrawnMenu(t *testing.T) {
	ran := ""
	items := []*mygo.MenuItem{
		{Label: "文件(&F)", Submenu: []*mygo.MenuItem{
			{Label: "新建…", Accelerator: "CmdOrCtrl+N", Click: func(*mygo.MenuItem, *mygo.Window) { ran = "new" }},
			mygo.Separator(),
			{Label: "Hidden", Hidden: true, Click: func(*mygo.MenuItem, *mygo.Window) {}},
			mygo.Separator(),
			{Role: mygo.RoleQuit, Label: "退出"},
		}},
		{Label: "&Help", Submenu: []*mygo.MenuItem{{Label: "Overview", Accelerator: "Alt+CmdOrCtrl+1", Click: func(*mygo.MenuItem, *mygo.Window) {}}, mygo.Separator(), {Role: mygo.RoleAbout, Label: "About"}}},
	}
	got := drawnMenu(&desktopShell{}, items)
	if len(got) != 2 || got[0].Label != "文件" || got[1].Label != "Help" {
		t.Fatalf("menus %+v", got)
	}
	file := got[0].Sub
	if len(file) != 3 || file[0].Keys != "Ctrl+N" || !file[1].Sep || file[2].Label != "退出" {
		t.Fatalf("File %+v", file)
	}
	if want := map[bool]string{true: "Ctrl+Q", false: ""}[runtime.GOOS == "linux"]; file[2].Keys != want {
		t.Errorf("Exit's keys %q, want %q", file[2].Keys, want)
	}
	if help := got[1].Sub; len(help) != 1 || help[0].Keys != "Ctrl+Alt+1" {
		t.Fatalf("Help %+v", help)
	}
	file[0].Run()
	if ran != "new" {
		t.Fatal("New… did not run")
	}
}
