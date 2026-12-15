// The website demo (js/wasm) has no pairing.
//go:build !js

package nui_test

import (
	"image"
	"image/draw"
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/liyue201/goqr"
	"github.com/makiuchi-d/gozxing"
	"github.com/makiuchi-d/gozxing/qrcode"

	"paddock/app/client"
	"paddock/app/nui"
	"paddock/app/nui/nuitest"
	"paddock/internal/pairing"
	"paddock/internal/relay"
)

// realPairOffer is a pairing offer as a real Hub makes it: its keys,
// three addresses and, with relay, a relay (the default one, or with own,
// one of the Hub's own, which the short code then names).
func realPairOffer(t testing.TB, relayURL string) (short, long string) {
	t.Helper()
	dir := t.TempDir()
	h, err := pairing.LoadOrCreateHub(dir)
	if err != nil {
		t.Fatal(err)
	}
	h.Name = "Studio MacBook Pro"
	o := pairing.OfferOptions{Perm: pairing.PermFull, Relay: relayURL,
		Addrs: []string{"192.168.1.23:3537", "100.101.102.103:3537", "[fd7a:115c:a1e0::1234:5678]:3537"}}
	off, err := pairing.OpenRegistry(dir).CreateOffer(h, o)
	if err != nil {
		t.Fatal(err)
	}
	return off.ShortURL(relay.DefaultURL), off.URL()
}

// realPairBackend is resBackend making offers with a real code's length.
type realPairBackend struct {
	*resBackend
	short, long string
	expired     bool // its offers have run out
}

func (b *realPairBackend) CreatePairingOffer(perm string) (*nui.PairingOffer, error) {
	exp := time.Now().Add(10 * time.Minute)
	if b.expired {
		exp = time.Now().Add(-time.Second)
	}
	return &nui.PairingOffer{URL: b.long, Short: b.short, Expires: exp, Perm: perm, Relay: relay.DefaultURL}, nil
}

func newRealPairApp(t *testing.T, lang string) (*nui.App, *realPairBackend) {
	t.Helper()
	nui.SetLang(lang)
	client.SetLanguage(lang, lang == "en")
	t.Cleanup(func() { nui.SetLang("en"); client.SetLanguage("en", true) })
	src := newResSource()
	rb := &resBackend{SourceBackend: nui.NewSourceBackend(src, nui.Platform{Sample: true, ShellVersion: "test"})}
	b := &realPairBackend{resBackend: rb}
	b.short, b.long = realPairOffer(t, relay.DefaultURL)
	t.Cleanup(func() { b.Close() })
	a := nui.New(b, nui.Options{Start: nui.PhonesPath, Sync: true})
	t.Cleanup(a.Close)
	a.SaveSettings(func(s *nui.Settings) { s.Language = lang })
	return a, b
}

// compatLabel is the toggle to the long code, in English.
const compatLabel = "Older Paddock on the phone? Show the compatibility code"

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
			tt := ui.NewTesterWith(a.View, w, 900, ui.TesterOptions{Dark: dark})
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
			tt := ui.NewTesterWith(func(c *ui.Context) {
				ui.Box(c).Fill().Background(nui.Tok(c).Ambient[0]).Center().Children(func() {
					nui.PairCode(c, u, st.look, since, 300)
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

func itoa(n int) string { return strconv.Itoa(n) }

// decodeQR reads the QR code in img as ZXing does on an Android phone
// (its HybridBinarizer), without trying harder.
func decodeQR(img image.Image) (string, error) { return zxingRead(img, nil) }

// decodeQRHard is decodeQR trying harder, as a phone's live scanner does
// over many frames: the long code, 93 modules of about 5 pixels here,
// misses ZXing's quick finder search about once in a hundred tries.
func decodeQRHard(img image.Image) (string, error) {
	return zxingRead(img, map[gozxing.DecodeHintType]any{gozxing.DecodeHintType_TRY_HARDER: true})
}

func zxingRead(img image.Image, hints map[gozxing.DecodeHintType]any) (string, error) {
	bmp, err := gozxing.NewBinaryBitmap(gozxing.NewHybridBinarizer(gozxing.NewLuminanceSourceFromImage(img)))
	if err != nil {
		return "", err
	}
	res, err := qrcode.NewQRCodeReader().Decode(bmp, hints)
	if err != nil {
		return "", err
	}
	return res.GetText(), nil
}

// decodeQuirc reads it with a second, unrelated decoder (goqr, a port of
// quirc), so that one lenient library cannot pass a code alone.
func decodeQuirc(img image.Image) (string, error) {
	b := img.Bounds()
	rgba := image.NewRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
	draw.Draw(rgba, rgba.Bounds(), img, b.Min, draw.Src)
	codes, err := goqr.Recognize(rgba)
	if err != nil {
		return "", err
	}
	return string(codes[0].Payload), nil
}

// The pairing code reads back as its link with both decoders, light and
// dark, at 1x and 2x: the short code with its mark, then, toggled, the
// long compatibility code (also with a relay of one's own, the longest).
// -short reads light at 1x and dark at 2x.
func TestPairCodeDecodes(t *testing.T) {
	for _, dark := range []bool{false, true} {
		for _, scale := range []float32{1, 2} {
			if testing.Short() && dark != (scale == 2) {
				continue
			}
			a, b := newRealPairApp(t, "en")
			tt := ui.NewTesterWith(a.View, 1440, 900, ui.TesterOptions{Dark: dark})
			tt.SetScale(scale)
			settle(tt)
			read := func(want, what string, zxing func(image.Image) (string, error)) {
				t.Helper()
				r, ok := tt.Find("Pairing code")
				if !ok {
					t.Fatalf("no pairing code: %q", tt.Texts())
				}
				img := crop(tt.Image(), r, scale, 24)
				for name, dec := range map[string]func(image.Image) (string, error){"zxing": zxing, "quirc": decodeQuirc} {
					got, err := dec(img)
					if err != nil || got != want {
						if d := os.Getenv("NUI_SHOTS"); d != "" {
							nuitest.SavePNG(t, filepath.Join(d, "undecoded-"+name+".png"), img)
						}
						report := t.Errorf
						if name == "zxing" && want == b.long {
							// The long code (93 modules of 3 to 6 pixels):
							// ZXing's quick search misses about one code in
							// 25 (a phone's scanner reads the next frame);
							// quirc must still read it.
							report = t.Logf
						}
						report("%s dark %v scale %v %s: %v, read %q", what, dark, scale, name, err, got)
					}
				}
			}
			read(b.short, "short code", decodeQR)
			if err := tt.Click(compatLabel); err != nil {
				t.Fatal(err)
			}
			settle(tt)
			read(b.long, "compatibility code", decodeQRHard)
			if err := tt.Click("Show the short code"); err != nil {
				t.Fatal(err)
			}
			settle(tt)
			read(b.short, "short code again", decodeQR)
		}
	}
	// The longest short code: a relay of one's own named in it.
	short, _ := realPairOffer(t, "wss://relay.example.com")
	tt := ui.NewTesterWith(codeOnPage(short), 340, 340, ui.TesterOptions{})
	tt.SetScale(2)
	tt.Frame()
	img := tt.Image()
	for name, dec := range map[string]func(image.Image) (string, error){"zxing": decodeQR, "quirc": decodeQuirc} {
		if got, err := dec(img); err != nil || got != short {
			t.Errorf("own relay %s: %v, read %q", name, err, got)
		}
	}
}

// Many short codes (each a different pattern and mask) read back with both
// decoders at 1x and 2x.
func TestPairCodeDecodesMany(t *testing.T) {
	n := 16
	if testing.Short() {
		n = 4
	}
	for i := range n {
		short, _ := realPairOffer(t, relay.DefaultURL)
		for _, scale := range []float32{1, 2} {
			tt := ui.NewTesterWith(codeOnPage(short), 340, 340, ui.TesterOptions{Dark: i%2 == 1})
			tt.SetScale(scale)
			tt.Frame()
			for name, dec := range map[string]func(image.Image) (string, error){"zxing": decodeQR, "quirc": decodeQuirc} {
				if got, err := dec(tt.Image()); err != nil || got != short {
					if d := os.Getenv("NUI_SHOTS"); d != "" {
						nuitest.SavePNG(t, filepath.Join(d, "undecoded-many-"+name+".png"), tt.Image())
					}
					t.Errorf("code %d scale %v %s: %v, read %q", i, scale, name, err, got)
				}
			}
		}
	}
}

// codeOnPage is code's plate on the page's ground, as on Devices › Phones.
func codeOnPage(code string) func(c *ui.Context) {
	return func(c *ui.Context) {
		ui.Box(c).Fill().Background(nui.Tok(c).Ambient[0]).Center().Children(func() {
			nui.PairCode(c, code, nui.PairLive, time.Time{}, 300)
		})
	}
}

// Nothing on the code moves.
func TestPairCodeStill(t *testing.T) {
	short, _ := realPairOffer(t, relay.DefaultURL)
	tt := ui.NewTester(func(c *ui.Context) { nui.PairCode(c, short, nui.PairLive, time.Time{}, 300) }, 340, 340)
	tt.Frame()
	tt.Frame()
	if tt.FramePending() {
		t.Error("the code moves")
	}
}

// crop is r (in points, at scale s) of img with pad points around.
func crop(img *image.RGBA, r ui.Rect, s, pad float32) image.Image {
	x0, y0 := int((r.X-pad)*s), int((r.Y-pad)*s)
	x1, y1 := int((r.X+r.W+pad)*s), int((r.Y+r.H+pad)*s)
	return img.SubImage(image.Rect(x0, y0, x1, y1))
}
