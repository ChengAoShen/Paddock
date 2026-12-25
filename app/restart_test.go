//go:build !ios && !android

package main

import (
	"strings"
	"testing"
	"time"

	"paddock/app/nui"
)

// fakeInstaller is the updater.
type fakeInstaller struct {
	installed func()
	version   string
	relaunch  int
}

func (f *fakeInstaller) OnInstalled(fn func()) { f.installed = fn }
func (f *fakeInstaller) Version() string       { return f.version }
func (f *fakeInstaller) Relaunch()             { f.relaunch++ }

// A version installed in the background is told to the interface; the
// restart into it says what it stops, and quitting does not ask twice.
func TestInstalledInTheBackground(t *testing.T) {
	t.Setenv("PADDOCK_LANG", "zh")
	f := &fakeInstaller{}
	oldUpdates, oldStops := updates, restartStops
	updates = f
	t.Cleanup(func() {
		updates, restartStops = oldUpdates, oldStops
		installedVersion.Store("")
		quitAsked.Store(false)
	})
	told := make(chan nui.Event, 1)
	defer nuiBackend{}.Subscribe(func(e nui.Event) { told <- e })()
	watchInstalls()
	b := nuiBackend{}
	if v := b.InstalledShellVersion(); v != "" {
		t.Fatalf("%q is installed before any was", v)
	}
	f.version = "0.0.28"
	f.installed()
	select {
	case e := <-told:
		if e.Kind != nui.EventSettings || b.InstalledShellVersion() != "0.0.28" {
			t.Errorf("told %v, installed %q", e.Kind, b.InstalledShellVersion())
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the interface was not told")
	}
	for _, c := range []struct {
		agents, devices int
		want            string
	}{{0, 0, ""}, {2, 0, "本机的 2 个 Agent 会先停下。对话都会保留。"}, {0, 1, "已连接的 1 台设备在重启好之前连不上 Hub。"},
		{1, 1, "本机的 1 个 Agent 会先停下，已连接的 1 台设备在重启好之前连不上 Hub。对话都会保留。"}} {
		restartStops = func() (int, int) { return c.agents, c.devices }
		if got := b.RestartStops(); got != c.want {
			t.Errorf("%d agents, %d devices: %q", c.agents, c.devices, got)
		}
	}
	t.Setenv("PADDOCK_LANG", "en")
	if got := restartText(2, 1); !strings.HasPrefix(got, "2 agents on this machine will stop for now, and 1 connected device will lose the Hub") {
		t.Errorf("en: %q", got)
	}
	if quitAsked.Load() || f.relaunch != 0 {
		t.Fatal("it restarted unasked")
	}
	b.RestartShell()
	if f.relaunch != 1 || !quitAsked.Load() {
		t.Errorf("relaunched %d times, asked %v", f.relaunch, quitAsked.Load())
	}
}
