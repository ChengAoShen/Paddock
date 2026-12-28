package session

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"paddock/app/client/sample"
	"paddock/app/nui"
	"paddock/app/nui/nuitest"
)

func phoneConvo(t *testing.T) *ui.Tester {
	t.Helper()
	was := nui.SyncReads
	nui.SyncReads = true
	t.Cleanup(func() { nui.SyncReads = was })
	a, _ := nuitest.App(t, sample.New(false), "en", "/session/a-retry", nui.Platform{OS: "ios", Phone: true, Sample: true, ShellVersion: "test"})
	tt := nuitest.Window(t, a.PhoneView("/session/a-retry"), 402, 874)
	tt.SetInsets(0, 0, 300, 0) // the keyboard
	nuitest.Settle(tt)
	nuitest.Click(t, tt, "Send a message")
	return tt
}

// A finger moving down a long draft scrolls it back to its start, and
// selects nothing (it selected, and the start was out of reach).
func TestPhoneDraftScrollsByFinger(t *testing.T) {
	tt := phoneConvo(t)
	var lines []string
	for i := range 40 {
		lines = append(lines, fmt.Sprintf("line %d", i))
	}
	tt.Type(strings.Join(lines, "\n"))
	nuitest.Settle(tt)
	r, ok := tt.Find("Send a message")
	if !ok {
		t.Fatal("no input")
	}
	before := tt.Image()
	drag := func(from, by float32) {
		p := ui.Point{X: r.X + 100, Y: r.Y + from}
		tt.FingerDown(p)
		for i := range 10 {
			tt.Advance(16 * time.Millisecond)
			tt.FingerMove(ui.Point{X: p.X, Y: p.Y + by*float32(i+1)/10})
		}
		tt.FingerUp(ui.Point{X: p.X, Y: p.Y + by})
		tt.Advance(time.Second)
	}
	drag(40, 120)
	if menu, _ := tt.EditMenu(); len(menu) > 0 {
		t.Errorf("the drag selected: %v", menu)
	}
	if slices.Equal(before.Pix, tt.Image().Pix) {
		t.Error("the draft did not move")
	}
	for range 12 {
		drag(40, 140)
	}
}

// "+" with the keyboard up and nothing written: its menu takes the keyboard
// away, and stays open when that is gone.
func TestPhoneAttachMenuStays(t *testing.T) {
	tt := phoneConvo(t)
	nuitest.Click(t, tt, "Attach")
	tt.SetInsets(0, 0, 34, 0)
	nuitest.Settle(tt)
	tt.Advance(time.Second)
	nuitest.Want(t, tt, "Camera", "Photos", "Files")
}
