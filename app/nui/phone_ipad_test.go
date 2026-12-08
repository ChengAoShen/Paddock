package nui_test

import (
	"fmt"
	"testing"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
)

// An iPad gets the phone's pages as a centred column no wider than
// PhoneMaxWidth; a phone's column is its screen's width, as it was.
func TestPhoneColumnOnIPad(t *testing.T) {
	for _, sz := range []struct{ w, h int }{{393, 852}, {1032, 1376}, {1376, 1032}} {
		for _, path := range []string{"/board", "/sessions", "/quotas", "/me", "/settings", "/devices"} {
			t.Run(fmt.Sprintf("%vx%v%s", sz.w, sz.h, path), func(t *testing.T) {
				a, _ := newPhone(t, client.NewMock(false), true, path)
				tt := ui.NewTesterWith(a.PhoneView(path), sz.w, sz.h, ui.TesterOptions{})
				tt.SetScale(2)
				for range 3 {
					tt.Frame()
				}
				var lo, hi float32 = 1e9, 0
				for _, el := range tt.AccessAll() {
					r := el.Bounds
					// The window and its scroll are the screen's width.
					if r.W <= 0 || r.H <= 0 || r.W >= float32(sz.w)-1 {
						continue
					}
					lo, hi = min(lo, r.X), max(hi, r.X+r.W)
				}
				if hi == 0 {
					t.Fatalf("no elements: %q", tt.Texts())
				}
				if sz.w < 800 {
					if hi < float32(sz.w)-40 {
						t.Errorf("a phone's column ends at %v of %v", hi, sz.w)
					}
					return
				}
				if hi-lo > nui.PhoneMaxWidth+1 {
					t.Errorf("content spans %v..%v: %v wide", lo, hi, hi-lo)
				}
				if d := (lo+hi)/2 - float32(sz.w)/2; d < -30 || d > 30 {
					t.Errorf("content spans %v..%v: not centred in %v", lo, hi, sz.w)
				}
			})
		}
	}
}
