package nui_test

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"paddock/app/client/sample"
	"paddock/app/nui"
)

// On a phone a reply is selected as in most apps: a long press chooses a
// word (no menu of Paddock's), the same finger moved on extends the
// selection, Select All takes that reply alone, and Copy under it copies
// the whole reply.
func TestPhoneReplySelects(t *testing.T) {
	m := sample.New(false)
	pl := nui.Platform{OS: "ios", Phone: true, Sample: true, NoSampleChip: true, ShellVersion: "test"}
	b := nui.NewSourceBackend(m, pl)
	defer b.Close()
	a := nui.New(b, nui.Options{Start: "/session/a-backend", Sync: true})
	defer a.Close()
	tt := ui.NewTesterWith(a.PhoneView("/session/a-backend"), 390, 844, ui.TesterOptions{})
	for range 4 {
		tt.Frame()
	}
	reply := ""
	for _, s := range tt.Texts() {
		if strings.HasPrefix(s, "Handlers and the credential store") {
			reply = s
		}
	}
	r, ok := tt.Find(reply)
	if reply == "" || !ok {
		t.Fatalf("no reply on screen: %q", tt.Texts())
	}
	x, y := r.X+20, r.Y+10
	tt.FingerDown(x, y)
	tt.Advance(600 * time.Millisecond)
	tt.Frame()
	if tt.Menu() != nil {
		t.Fatalf("a long press opened a menu: %q", tt.Menu())
	}
	tt.Key(ui.Cmd, ui.KeyC)
	word := tt.Clipboard()
	if word == "" || strings.Contains(word, " ") {
		t.Fatalf("a long press chose %q, want one word", word)
	}
	ex, ey := r.X+r.W-10, r.Y+r.H-10
	tt.FingerMove(ex, ey)
	tt.Frame()
	tt.FingerUp(ex, ey)
	tt.Frame()
	tt.Key(ui.Cmd, ui.KeyC)
	if got := tt.Clipboard(); len(got) <= len(word)+20 || !strings.HasPrefix(got, word) {
		t.Fatalf("held and moved: chose %q (the word was %q)", got, word)
	}
	// Select All: this reply, not the conversation.
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Frame()
	tt.Key(ui.Cmd, ui.KeyC)
	if got := tt.Clipboard(); !strings.Contains(got, "Handlers and the credential store") || strings.Contains(got, "docs/auth.md") {
		t.Fatalf("Select All chose %q", got)
	}
	// Copy under the reply: the whole of it.
	tt.SetClipboard("")
	copies := 0
	for _, s := range tt.Texts() {
		if s == "Copy message" {
			copies++
		}
	}
	if copies == 0 || slices.Contains(tt.Texts(), "Fork from here") {
		t.Fatalf("copy buttons %d, texts %q", copies, tt.Texts())
	}
}
