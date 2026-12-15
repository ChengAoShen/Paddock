package sample

import (
	"context"
	"testing"

	"paddock/app/client"
)

// The sample has more than one machine that runs agents, each with what
// it has installed; installing changes that machine only.
func TestMockMachines(t *testing.T) {
	m := New(false)
	defer m.Close()
	ctx := context.Background()
	w, err := m.Workspace(ctx)
	if err != nil {
		t.Fatal(err)
	}
	by := map[string]client.Device{}
	for _, d := range w.Devices {
		by[d.ID] = d
	}
	find := func(d client.Device, id string) client.DeviceProgram {
		for _, x := range d.Installs {
			if x.ID == id {
				return x
			}
		}
		return client.DeviceProgram{}
	}
	if x := find(by["studio"], "claude"); !x.Installed || x.Version == "" {
		t.Fatalf("the Hub's claude %+v", x)
	}
	if x := find(by["build"], "codex"); !x.Installed || x.Version != "0.61.2" {
		t.Fatalf("the build server's codex %+v", x)
	}
	if x := find(by["build"], "qwen"); x.ID != "qwen" || x.Installed {
		t.Fatalf("the build server's qwen %+v", x)
	}
	if len(by["gpu"].Installs) != 0 {
		t.Fatalf("the offline machine's programs are unknown: %+v", by["gpu"].Installs)
	}
	if _, err := m.InstallAgentOn(ctx, "gpu", "qwen"); err == nil {
		t.Fatal("installing on an offline machine must fail")
	}
	j, err := m.InstallAgentOn(ctx, "build", "qwen")
	if err != nil || !j.Running {
		t.Fatalf("install %+v %v", j, err)
	}
	if j, err = m.AgentInstallStatusOn(ctx, "build", "qwen"); err != nil || !j.OK {
		t.Fatalf("status %+v %v", j, err)
	}
	w, _ = m.Workspace(ctx)
	for _, d := range w.Devices {
		switch x := find(d, "qwen"); d.ID {
		case "build":
			if !x.Installed {
				t.Errorf("not installed on the build server: %+v", d.Installs)
			}
		case "studio":
			if x.Installed {
				t.Error("installed on the Hub too")
			}
		}
	}
}
