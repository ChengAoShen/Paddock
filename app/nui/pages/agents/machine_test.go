package agents

import (
	"testing"

	"paddock/app/client"
	"paddock/app/nui"
)

func TestShownMachine(t *testing.T) {
	app := &nui.App{}
	hub := client.Device{ID: "hub", Name: "Mac", Kind: "hub", This: true, Online: true}
	build := client.Device{ID: "build", Name: "build", Kind: "ssh", Online: true}
	gpu := client.Device{ID: "gpu", Name: "gpu", Kind: "node"}
	ms := []client.Device{build, gpu, hub}
	if d, _ := shownMachine(app, ms); d.ID != "hub" {
		t.Errorf("default = %s, want this machine", d.ID)
	}
	// This machine does not run agents: the Hub.
	remote := client.Device{ID: "far", Name: "far", Kind: "hub", Online: true}
	if d, _ := shownMachine(app, []client.Device{build, remote}); d.ID != "far" {
		t.Errorf("default = %s, want the Hub", d.ID)
	}
	machineChoiceOf(app).id = "build"
	if d, _ := shownMachine(app, ms); d.ID != "build" {
		t.Errorf("chosen = %s", d.ID)
	}
	// An offline machine cannot stay chosen.
	machineChoiceOf(app).id = "gpu"
	if d, _ := shownMachine(app, ms); d.ID != "hub" {
		t.Errorf("offline chosen = %s", d.ID)
	}
	if _, ok := shownMachine(app, nil); ok {
		t.Error("a machine from none")
	}
}

// Another machine's programs are the Hub's rows with its own state, and
// the programs only it has; nothing of a program is lost for the Hub.
func TestProgramsOn(t *testing.T) {
	w := &client.Workspace{Programs: []client.Program{
		{ID: "claude", Name: "Claude Code", Installed: true, Version: "2.0.41", Latest: "2.0.43", Install: "npm i"},
		{ID: "qwen", Name: "Qwen Code", Install: "npm q"},
	}}
	hub := client.Device{ID: "hub", Kind: "hub", Online: true}
	node := client.Device{ID: "n", Name: "build", Kind: "ssh", Online: true, Installs: []client.DeviceProgram{
		{ID: "claude", Installed: true, Version: "2.0.40"}, {ID: "qwen"}, {ID: "pi", Name: "Pi", Installed: true, Version: "1"}}}
	if got := programsOn(w, hub); len(got) != 2 || got[0].Version != "2.0.41" {
		t.Errorf("hub = %+v", got)
	}
	got := programsOn(w, node)
	if len(got) != 3 || got[0].Version != "2.0.40" || got[0].Latest != "2.0.43" || got[1].Installed || got[1].Install != "npm q" || got[2].ID != "pi" || got[2].Device != "build" {
		t.Errorf("node = %+v", got)
	}
	if o := alsoOn([]client.Device{hub, node}, node, "claude"); len(o) != 0 {
		t.Errorf("hub has no installs list yet it is listed: %+v", o)
	}
	hub.Installs = []client.DeviceProgram{{ID: "claude", Installed: true}}
	if o := alsoOn([]client.Device{hub, node}, node, "claude"); len(o) != 1 || o[0].ID != "hub" {
		t.Errorf("also on = %+v", o)
	}
}
