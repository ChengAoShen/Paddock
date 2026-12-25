//go:build !js

package pagetest

import (
	"image"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"paddock/app/nui"
	"paddock/app/nui/nuitest"
	"paddock/internal/relay"
)

// Pictures of Devices › Phones' pairing code, light and dark, wide and
// narrow, in Chinese; the compatibility code; and the quiet looks:
// NUI_SHOTS=dir go test ./nui -run TestPairCodeShots.
func TestPairCodeShots(t *testing.T) {
	dir := os.Getenv("NUI_SHOTS")
	if dir == "" {
		t.Skip("NUI_SHOTS not set")
	}
	save := func(name string, img image.Image) {
		nuitest.SavePNG(t, filepath.Join(dir, name+".png"), img)
	}
	for _, dark := range []bool{false, true} {
		theme := "light"
		if dark {
			theme = "dark"
		}
		for _, w := range []int{1440, 520} {
			a, _ := newRealPairApp(t, "zh")
			tt := ui.NewTesterWith(a.View, float32(w), 900, ui.TesterOptions{Dark: dark})
			tt.SetScale(2)
			settle(tt)
			name := "pair-" + theme + "-" + itoa(w)
			save(name, tt.Image())
			if w != 1440 {
				continue
			}
			if r, ok := tt.Find("配对码"); ok {
				save(name+"-code", crop(tt.Image(), r, 2, 40))
			}
			if err := tt.Click("手机上的 Paddock 较旧？显示兼容码"); err != nil {
				t.Fatal(err)
			}
			settle(tt)
			save("pair-compat-"+theme+"-1440", tt.Image())
			if r, ok := tt.Find("配对码"); ok {
				save("pair-compat-"+theme+"-1440-code", crop(tt.Image(), r, 2, 40))
			}
		}
		short, _ := realPairOffer(t, relay.DefaultURL)
		for _, st := range []struct {
			name string
			look nui.PairLook
			at   time.Duration
		}{{"waiting", nui.PairWaiting, 0}, {"expired", nui.PairExpired, 0}, {"paired", nui.PairDone, 2 * time.Second}} {
			u := short
			if st.look == nui.PairWaiting {
				u = ""
			}
			var since time.Time
			tt := ui.NewTesterWith(func() {
				ui.Box().Style(style.Width(style.Fill), style.Height(style.Fill), style.Background(nui.Tok().Ambient[0]), style.Align(style.Center), style.Justify(style.Center)).Children(func() {
					nui.PairCode(func() string { return u }, func() nui.PairLook { return st.look }, func() time.Time { return since }, 300)
				})
			}, 360, 360, ui.TesterOptions{Dark: dark})
			tt.SetScale(2)
			since = tt.Now()
			tt.Frame()
			tt.Advance(st.at)
			tt.Frame()
			save("state-"+st.name+"-"+theme, tt.Image())
		}
	}
	a, b := newRealPairApp(t, "zh")
	b.expired = true
	tt := ui.NewTesterWith(a.View, 1440, 900, ui.TesterOptions{})
	tt.SetScale(2)
	settle(tt)
	save("pair-expired-light-1440", tt.Image())
	a, _ = newRealPairApp(t, "zh")
	tt = ui.NewTesterWith(a.View, 1440, 900, ui.TesterOptions{})
	settle(tt)
	if r, ok := tt.Find("配对码"); ok {
		save("pair-light-1x", crop(tt.Image(), r, 1, 30))
	}
}
