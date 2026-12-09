package nui_test

import (
	"image"
	"image/png"
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/makiuchi-d/gozxing"
	"github.com/makiuchi-d/gozxing/qrcode"
	"rsc.io/qr"

	"paddock/app/client"
	"paddock/app/nui"
	"paddock/internal/pairing"
)

// realPairURL is a pairing link as long as a real one: a Hub's keys, three
// addresses and, with relay, the relay and its token.
func realPairURL(t testing.TB, relay bool) string {
	t.Helper()
	dir := t.TempDir()
	h, err := pairing.LoadOrCreateHub(dir)
	if err != nil {
		t.Fatal(err)
	}
	h.Name = "Studio MacBook Pro"
	o := pairing.OfferOptions{Perm: pairing.PermFull, Addrs: []string{"192.168.1.23:3537", "100.101.102.103:3537", "[fd7a:115c:a1e0::1234:5678]:3537"}}
	if relay {
		o.Relay = "wss://relay.paddock.dev"
	}
	off, err := pairing.OpenRegistry(dir).CreateOffer(h, o)
	if err != nil {
		t.Fatal(err)
	}
	return off.URL()
}

// realPairBackend is resBackend making offers with a real link's length,
// and its PNG as the shell makes it.
type realPairBackend struct {
	*resBackend
	url     string
	expired bool // its offers have run out
}

func (b *realPairBackend) CreatePairingOffer(perm string) (*nui.PairingOffer, error) {
	code, err := qr.Encode(b.url, qr.L)
	if err != nil {
		return nil, err
	}
	code.Scale = 8
	exp := time.Now().Add(10 * time.Minute)
	if b.expired {
		exp = time.Now().Add(-time.Second)
	}
	return &nui.PairingOffer{URL: b.url, QR: code.PNG(), Expires: exp, Perm: perm, Relay: "wss://relay.paddock.dev"}, nil
}

func newRealPairApp(t *testing.T, url string, lang string) *nui.App {
	a, _ := newRealPairAppB(t, url, lang)
	return a
}

func newRealPairAppB(t *testing.T, url string, lang string) (*nui.App, *realPairBackend) {
	t.Helper()
	nui.SetLang(lang)
	client.Language, client.EnglishRoles = lang, lang == "en"
	t.Cleanup(func() { nui.SetLang("en"); client.Language, client.EnglishRoles = "en", true })
	src := newResSource()
	rb := &resBackend{SourceBackend: nui.NewSourceBackend(src, nui.Platform{Sample: true, ShellVersion: "test"})}
	b := &realPairBackend{resBackend: rb, url: url}
	t.Cleanup(func() { b.Close() })
	a := nui.New(b, nui.Options{Start: nui.PhonesPath, Sync: true})
	t.Cleanup(a.Close)
	a.SaveSettings(func(s *nui.Settings) { s.Language = lang })
	return a, b
}

// Pictures of Devices › Phones' pairing code, light and dark, wide and
// narrow, in Chinese, and three frames of its motion:
// NUI_SHOTS=dir go test ./nui -run TestPairCodeShots.
func TestPairCodeShots(t *testing.T) {
	dir := os.Getenv("NUI_SHOTS")
	if dir == "" {
		t.Skip("NUI_SHOTS not set")
	}
	url := realPairURL(t, true)
	save := func(name string, img image.Image) {
		f, err := os.Create(filepath.Join(dir, name+".png"))
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		if err := png.Encode(f, img); err != nil {
			t.Fatal(err)
		}
	}
	for _, dark := range []bool{false, true} {
		for _, w := range []int{1440, 520} {
			a := newRealPairApp(t, url, "zh")
			tt := ui.NewTesterWith(a.View, w, 900, ui.TesterOptions{Dark: dark})
			tt.SetScale(2)
			settle(tt)
			theme := "light"
			if dark {
				theme = "dark"
			}
			name := "pair-" + theme + "-" + itoa(w)
			save(name, tt.Image())
			if w == 1440 {
				r, ok := tt.Find("配对码")
				if !ok {
					continue
				}
				for i := range 3 {
					tt.Advance(1300 * time.Millisecond)
					tt.Frame()
					save(name+"-frame"+itoa(i+1), crop(tt.Image(), r, 2, 40))
				}
			}
		}
	}
	pairStateShots(t, dir, url, save)
}

// pairStateShots are the code's quiet looks, on the page's ground:
// waiting, expired, paired mid-way and done; and the code at 1x.
func pairStateShots(t *testing.T, dir string, url string, save func(string, image.Image)) {
	for _, dark := range []bool{false, true} {
		theme := "light"
		if dark {
			theme = "dark"
		}
		var since time.Time
		for _, st := range []struct {
			name string
			look nui.PairLook
			at   time.Duration // after since
		}{{"waiting", nui.PairWaiting, 0}, {"expired", nui.PairExpired, 0}, {"paired-mid", nui.PairDone, 350 * time.Millisecond}, {"paired", nui.PairDone, 2 * time.Second}} {
			look := st.look
			u := url
			if look == nui.PairWaiting {
				u = ""
			}
			tt := ui.NewTesterWith(func(c *ui.Context) {
				k := nui.Tok(c)
				ui.Box(c).Fill().Background(k.Ambient[0]).Center().Children(func() {
					nui.PairCode(c, u, look, since, 300)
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
	a, b := newRealPairAppB(t, url, "zh")
	b.expired = true
	tt := ui.NewTesterWith(a.View, 1440, 900, ui.TesterOptions{})
	tt.SetScale(2)
	settle(tt)
	save("pair-expired-light-1440", tt.Image())
	a = newRealPairApp(t, url, "zh")
	tt = ui.NewTesterWith(a.View, 1440, 900, ui.TesterOptions{})
	settle(tt)
	if r, ok := tt.Find("配对码"); ok {
		save("pair-light-1x", crop(tt.Image(), r, 1, 30))
	}
}

func itoa(n int) string { return strconv.Itoa(n) }

// decodeQR reads the QR code in img as ZXing does on an Android phone
// (its HybridBinarizer), without trying harder.
func decodeQR(img image.Image) (string, error) {
	bmp, err := gozxing.NewBinaryBitmap(gozxing.NewHybridBinarizer(gozxing.NewLuminanceSourceFromImage(img)))
	if err != nil {
		return "", err
	}
	res, err := qrcode.NewQRCodeReader().Decode(bmp, nil)
	if err != nil {
		return "", err
	}
	return res.GetText(), nil
}

// The round pairing code is still a QR code that reads back as its link:
// a real link's length with and without the relay, light and dark, at
// 1x and 2x, still and at moments of its motion. -short reads the longer
// link only.
func TestPairCodeDecodes(t *testing.T) {
	relays := []bool{false, true}
	if testing.Short() {
		relays = relays[1:]
	}
	for _, relay := range relays {
		url := realPairURL(t, relay)
		for _, dark := range []bool{false, true} {
			for _, scale := range []float32{1, 2} {
				a := newRealPairApp(t, url, "en")
				tt := ui.NewTesterWith(a.View, 1440, 900, ui.TesterOptions{Dark: dark})
				tt.SetScale(scale)
				settle(tt)
				r, ok := tt.Find("Pairing code")
				if !ok {
					t.Fatalf("no pairing code: %q", tt.Texts())
				}
				for i, step := range []time.Duration{0, 1700 * time.Millisecond, 1100 * time.Millisecond, 2300 * time.Millisecond} {
					tt.Advance(step)
					tt.Frame()
					img := crop(tt.Image(), r, scale, 24)
					got, err := decodeQR(img)
					if err != nil || got != url {
						if d := os.Getenv("NUI_SHOTS"); d != "" {
							f, _ := os.Create(filepath.Join(d, "undecoded.png"))
							png.Encode(f, img)
							f.Close()
						}
						t.Errorf("relay %v dark %v scale %v frame %d: %v, read %d of %d characters", relay, dark, scale, i, err, len(got), len(url))
					}
				}
			}
		}
	}
}

// The code moves only while it can be seen and motion is not reduced.
func TestPairCodeStill(t *testing.T) {
	url := realPairURL(t, false)
	view := func(c *ui.Context) { nui.PairCode(c, url, nui.PairLive, time.Time{}, 300) }
	tt := ui.NewTester(view, 340, 340)
	tt.Frame()
	if !tt.FramePending() {
		t.Error("the code does not move")
	}
	tt.SetWindowHidden(true)
	tt.Frame()
	tt.Frame()
	if tt.FramePending() {
		t.Error("the code moves in a hidden window")
	}
	still := ui.NewTesterWith(view, 340, 340, ui.TesterOptions{Preferences: ui.Preferences{ReduceMotion: true, TextScale: 1}})
	still.Frame()
	if still.FramePending() {
		t.Error("the code moves with motion reduced")
	}
}

// crop is r (in points, at scale s) of img with pad points around.
func crop(img *image.RGBA, r ui.Rect, s, pad float32) image.Image {
	x0, y0 := int((r.X-pad)*s), int((r.Y-pad)*s)
	x1, y1 := int((r.X+r.W+pad)*s), int((r.Y+r.H+pad)*s)
	return img.SubImage(image.Rect(x0, y0, x1, y1))
}
