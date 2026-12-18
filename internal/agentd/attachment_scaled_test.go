package agentd

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

// a screenshot-sized PNG: text-like stripes, so it compresses like one
func screenshotPNG(t testing.TB, w, h int) []byte {
	t.Helper()
	m := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			v := uint8(255)
			if (x/3+y/7)%5 == 0 {
				v = uint8(x * y)
			}
			m.Set(x, y, color.RGBA{v, v / 2, 255 - v, 255})
		}
	}
	var b bytes.Buffer
	if err := png.Encode(&b, m); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

// An image asked for at a side comes scaled (once, then from disk), the
// whole one when no side is asked; both may be kept for good by the app.
func TestServeAttachmentScaled(t *testing.T) {
	att := NewAttachments(t.TempDir())
	data := screenshotPNG(t, 2596, 1828)
	a, err := att.Save(data, "image/png")
	if err != nil {
		t.Fatal(err)
	}
	m := &Manager{att: att}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /v1/attachments/{hash}", m.serveAttachment)
	get := func(q string) (*httptest.ResponseRecorder, time.Duration) {
		start := time.Now()
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest("GET", "/v1/attachments/"+a.Hash+q, nil))
		return w, time.Since(start)
	}
	whole, dw := get("")
	if whole.Code != 200 || !bytes.Equal(whole.Body.Bytes(), data) || whole.Header().Get("Content-Type") != "image/png" {
		t.Fatalf("whole: %d %s %d bytes", whole.Code, whole.Header().Get("Content-Type"), whole.Body.Len())
	}
	if whole.Header().Get("Cache-Control") == "" || whole.Header().Get("ETag") == "" {
		t.Fatalf("no cache headers: %v", whole.Header())
	}
	first, d1 := get("?side=480")
	again, d2 := get("?side=400")
	t.Logf("whole %d bytes in %s; side=480 %d bytes in %s first, %s after", len(data), dw, first.Body.Len(), d1, d2)
	if first.Code != 200 || !bytes.Equal(first.Body.Bytes(), again.Body.Bytes()) {
		t.Fatalf("scaled: %d, the second differs", first.Code)
	}
	cfg, _, err := image.DecodeConfig(bytes.NewReader(first.Body.Bytes()))
	if err != nil || cfg.Width != 480 || cfg.Height != 1828*480/2596 {
		t.Fatalf("scaled to %dx%d, %v", cfg.Width, cfg.Height, err)
	}
	if first.Body.Len()*5 > len(data) {
		t.Fatalf("a thumbnail of %d bytes for %d", first.Body.Len(), len(data))
	}
	if d2 > 50*time.Millisecond {
		t.Fatalf("a kept copy took %s", d2)
	}
	// past the last step, and a small image: the original
	if w, _ := get("?side=4000"); !bytes.Equal(w.Body.Bytes(), data) {
		t.Fatal("side past the steps isn't the original")
	}
	small, _ := att.Save(screenshotPNG(t, 100, 50), "image/png")
	if got, err := att.Scaled(small.Hash, 480); err != nil || got.Path != small.Path {
		t.Fatalf("a small image scaled: %+v %v", got, err)
	}
	// a hash that isn't stored
	if w, _ := get2(mux, "/v1/attachments/"+string(bytes.Repeat([]byte("a"), 64))+"?side=480"); w.Code != 404 {
		t.Fatalf("missing: %d", w.Code)
	}
}

func get2(mux *http.ServeMux, path string) (*httptest.ResponseRecorder, error) {
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, httptest.NewRequest("GET", path, nil))
	return w, nil
}

func TestDownscaleMean(t *testing.T) {
	m := image.NewRGBA(image.Rect(0, 0, 4, 2))
	for i := range m.Pix {
		m.Pix[i] = 255
	}
	m.Set(0, 0, color.RGBA{0, 0, 0, 255})
	d := Downscale(m, 2)
	if d.Bounds().Dx() != 2 || d.Bounds().Dy() != 1 {
		t.Fatalf("size %v", d.Bounds())
	}
	if r := d.Pix[0]; r < 190 || r > 192 { // (0+255*3)/4
		t.Fatalf("mean %d", r)
	}
}
