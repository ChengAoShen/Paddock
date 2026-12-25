package quotas

import (
	"os"
	"testing"

	"github.com/egoist/mygo/ui"

	"paddock/app/client/sample"
	"paddock/app/nui"
	"paddock/app/nui/nuitest"
)

// The page, a card's details and the add sheet's steps, on a computer and
// a phone, in Chinese; pictures with NUI_SHOTS=<dir>.
func TestQuotasShots(t *testing.T) {
	dir := os.Getenv("NUI_SHOTS")
	for _, x := range []struct {
		name, path string
		w, h       float32
		click      []string
		want       []string
	}{
		{"quotas", "/quotas", 1440, 1500, nil, []string{"额度", "最紧", "本机识别到的"}},
		{"quotas-1000", "/quotas", 1000, 1000, nil, nil},
		{"quotas-phone", "/quotas", 402, 2600, nil, nil},
		{"quotas-detail", "/quotas", 1440, 1000, []string{"ChatGPT Pro"}, []string{"优先级", "先用", "最后用", "续费", "暂停"}},
		{"quotas-detail-phone", "/quotas", 402, 874, []string{"ChatGPT Pro"}, []string{"优先级", "暂停"}},
		{"quotas-add", "/quotas?add=1", 1440, 900, nil, []string{"Choose a vendor"}},
		{"quotas-add-signin", "/quotas?add=claude", 1440, 900, nil, []string{"Sign in"}},
		{"quotas-add-waiting", "/quotas?add=claude", 1440, 900, []string{"Sign in"}, []string{"Waiting for the sign-in…"}},
		{"quotas-add-code", "/quotas?add=copilot", 1440, 900, []string{"Sign in"}, nil},
		{"quotas-add-signin-phone", "/quotas?add=claude", 402, 874, nil, nil},
		{"quotas-add-key", "/quotas?add=1", 1440, 900, []string{"Choose a vendor", "DeepSeek"}, []string{"API key"}},
	} {
		t.Run(x.name, func(t *testing.T) {
			phone := x.w == 402
			a, _ := nuitest.App(t, sample.New(false), "zh", x.path, nui.Platform{Sample: true, Phone: phone, ShellVersion: "test"})
			view := a.View
			if phone {
				view = a.PhoneView(x.path)
			}
			tt := nuitest.Window(t, view, x.w, x.h)
			for _, c := range x.click {
				c = nui.T(c)
				if b, ok := tt.AccessByRole(ui.RoleButton, c); ok {
					tt.ClickAt(ui.Point{X: b.Bounds.X + b.Bounds.W/2, Y: b.Bounds.Y + b.Bounds.H/2})
					nuitest.Settle(tt)
				} else {
					nuitest.Click(t, tt, c)
				}
			}
			for _, w := range x.want {
				nuitest.Want(t, tt, nui.T(w))
			}
			nuitest.Shot(t, tt, dir, x.name)
		})
	}
}

// A read with nothing new makes nothing: the cards stay as they are.
func TestQuotasKept(t *testing.T) {
	a, tt := accountApp(t, "/quotas")
	was := tt.Stats().Made
	a.Refresh()
	nuitest.Settle(tt)
	if n := tt.Stats().Made - was; n != 0 {
		t.Errorf("a read with nothing new made %d elements", n)
	}
}
