package devices

import (
	"sync/atomic"
	"testing"

	"paddock/app/client/sample"
	"paddock/app/nui"
	"paddock/app/nui/nuitest"
)

type diskBackend struct {
	*nui.SourceBackend
	needs  bool
	opened atomic.Int32
}

func (b *diskBackend) NeedsDiskAccess() bool { return b.needs }
func (b *diskBackend) OpenDiskAccess() error { b.opened.Add(1); return nil }

// A Mac without Full Disk Access is advised to give it, with the way
// there; one that has is told nothing.
func TestDiskAccessAdvice(t *testing.T) {
	const title = "Allow Full Disk Access for remote use"
	for _, needs := range []bool{true, false} {
		nuitest.SetLang(t, "en")
		b := &diskBackend{SourceBackend: nui.NewSourceBackend(sample.New(false), nui.Platform{OS: "darwin", ShellVersion: "test"}), needs: needs}
		a := nui.New(b, nui.Options{Start: "/devices?area=phones", Sync: true})
		t.Cleanup(func() { a.Close(); b.Close() })
		tt := nuitest.Window(t, a.View, 1440, 1400)
		if !needs {
			nuitest.Gone(t, tt, title)
			continue
		}
		nuitest.Want(t, tt, title)
		nuitest.Click(t, tt, "Open System Settings")
		if b.opened.Load() != 1 {
			t.Error("the button opened nothing")
		}
	}
}
