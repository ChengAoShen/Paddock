package session

import (
	"bytes"
	"fmt"
	"image"
	"image/png"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
)

// The pictures shown are kept up to a number of bytes, the least recently
// shown let go first (they were kept for the process, every one decoded
// at full size); one on screen stays.
func TestPictureCacheCapped(t *testing.T) {
	pc := &picCache{m: map[string]*picture{}, max: 10 << 20}
	t0 := time.Now()
	for i := range 40 { // 40 pictures of 1 MB, each shown once, a second apart
		now := t0.Add(time.Duration(i) * time.Second)
		pic := &picture{used: now, look: ui.NewSignal(picLook{loading: true})}
		pc.m[fmt.Sprint(i)] = pic
		pc.read(pic, nil, 1<<20)
	}
	if pc.bytes > pc.max {
		t.Errorf("%d MB kept, over the %d MB cap", pc.bytes>>20, pc.max>>20)
	}
	if len(pc.m) != 10 {
		t.Errorf("%d pictures kept, want 10", len(pc.m))
	}
	if pc.m["0"] != nil || pc.m["39"] == nil {
		t.Error("the oldest should go first and the newest stay")
	}
	// Ones still showing are not let go, even over the cap: they would be
	// read again at once.
	for _, pic := range pc.m {
		pic.shown = 1
	}
	big := &picture{look: ui.NewSignal(picLook{loading: true}), shown: 1}
	pc.m["big"] = big
	pc.read(big, nil, 5<<20)
	if len(pc.m) != 11 {
		t.Errorf("%d pictures kept, want all 11 that show", len(pc.m))
	}
}

// A thumbnail is decoded small, not at the photo's size.
func TestThumbnailDecodedSmall(t *testing.T) {
	var b bytes.Buffer
	if err := png.Encode(&b, image.NewRGBA(image.Rect(0, 0, 3000, 2000))); err != nil {
		t.Fatal(err)
	}
	img, size, err := nui.DecodePicture(b.Bytes(), thumbSide)
	if err != nil {
		t.Fatal(err)
	}
	if w, h := ui.ImageSize(img); w > thumbSide || h > thumbSide {
		t.Errorf("thumbnail %.0fx%.0f, over %d", w, h, thumbSide)
	}
	if size > thumbSide*thumbSide*4 {
		t.Errorf("thumbnail holds %d bytes", size)
	}
	full, fsize, _ := nui.DecodePicture(b.Bytes(), 0)
	if w, _ := ui.ImageSize(full); w != 3000 || fsize < 3000*2000*4 {
		t.Errorf("whole picture %.0f wide, %d bytes", w, fsize)
	}
}

// Inline SVG deliverables decode in the conversation just as in Deliverables.
func TestSVGDecodedInlineAndThumb(t *testing.T) {
	svg := []byte(`<svg xmlns="http://www.w3.org/2000/svg" width="800" height="400" viewBox="0 0 800 400"><rect width="800" height="400" fill="#fff"/></svg>`)
	for _, side := range []int{0, thumbSide, inlineSide} {
		img, _, err := nui.DecodePicture(svg, side)
		if err != nil || img == nil {
			t.Fatalf("side=%d: err=%v img=%v", side, err, img)
		}
		if w, h := ui.ImageSize(img); w != 800 || h != 400 {
			t.Errorf("side=%d: size = %.0fx%.0f, want 800x400", side, w, h)
		}
	}
}

// A conversation's state not shown for a while lets go of what it caches
// for drawing (Markdown views, older messages) and keeps the draft.
func TestIdleStateTrimmed(t *testing.T) {
	a := &nui.App{}
	st := stateOf(a, "a")
	st.comp.text.Set("draft")
	st.earlier.Set(make([]client.Item, 100))
	md := st.md
	st.usedAt = time.Now().Add(-stateIdle - time.Minute)
	pageStateOf(a).statesTrimmed = time.Time{}
	stateOf(a, "b")
	if len(st.earlier.Peek()) > 0 || st.md == md {
		t.Error("an idle state kept its drawing caches")
	}
	if st.comp.text.Peek() != "draft" || !st.md.ShareSelection {
		t.Error("trimming lost the draft or the options")
	}
}

// Past stateKeep conversations, those that showed least recently let go
// of their drawing caches at once, not 10 minutes later; one still
// loading older items, or shown a moment ago (a column), keeps them.
func TestStatesBeyondKeepTrimmed(t *testing.T) {
	a := &nui.App{}
	now := time.Now()
	var sts []*state
	for i := range stateKeep + 3 {
		sts = append(sts, stateOf(a, fmt.Sprintf("s%d", i)))
	}
	for i, st := range sts {
		st.earlier.Set(make([]client.Item, 10))
		st.usedAt = now.Add(-time.Duration(stateKeep+3-i) * time.Minute) // s0 the oldest
	}
	sts[1].loadingOlder.Set(true)
	pageStateOf(a).statesTrimmed = time.Time{}
	trimStates(a, now)
	for i, st := range sts {
		kept := i >= 3 || i == 1
		if (len(st.earlier.Peek()) > 0) != kept {
			t.Errorf("s%d: kept %v, want %v", i, (len(st.earlier.Peek()) > 0), kept)
		}
	}
	// on screen: kept whatever its rank, however long ago it opened
	for i := range stateKeep + 2 {
		st := stateOf(a, fmt.Sprintf("c%d", i))
		st.earlier.Set(make([]client.Item, 10))
		st.shown, st.usedAt = 1, now.Add(-time.Hour)
	}
	pageStateOf(a).statesTrimmed = time.Time{}
	trimStates(a, time.Now())
	for i := range stateKeep + 2 {
		if pageStateOf(a).states[fmt.Sprintf("c%d", i)].earlier.Peek() == nil {
			t.Errorf("c%d, on screen, was trimmed", i)
		}
	}
}
