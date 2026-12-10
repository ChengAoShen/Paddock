package session

import (
	"bytes"
	"fmt"
	"image"
	"image/png"
	"testing"
	"time"

	"paddock/app/client"
	"paddock/app/nui"
)

// The pictures shown are kept up to a number of bytes, the least recently
// shown let go first (they were kept for the process, every one decoded
// at full size); one shown a moment ago stays.
func TestPictureCacheCapped(t *testing.T) {
	pc := &picCache{m: map[string]*picture{}, max: 10 << 20}
	t0 := time.Now()
	for i := range 40 { // 40 pictures of 1 MB, each shown once, a second apart
		now := t0.Add(time.Duration(i) * time.Second)
		pic := &picture{used: now, size: 1 << 20}
		pc.add(fmt.Sprint(i), pic)
		pc.done(pic, now)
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
	// Ones still showing (asked for in the last picKeep) are not let go,
	// even over the cap: they would be read again in the next frame.
	now := t0.Add(time.Minute)
	for k := range pc.m {
		pc.get(k, now)
	}
	big := &picture{used: now, size: 5 << 20}
	pc.add("big", big)
	pc.done(big, now)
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
	bmp, size, err := decodePicture(b.Bytes(), thumbSide)
	if err != nil {
		t.Fatal(err)
	}
	if w, h := bmp.Size(); w > thumbSide || h > thumbSide {
		t.Errorf("thumbnail %dx%d, over %d", w, h, thumbSide)
	}
	if size > thumbSide*thumbSide*4 {
		t.Errorf("thumbnail holds %d bytes", size)
	}
	full, fsize, _ := decodePicture(b.Bytes(), 0)
	if w, _ := full.Size(); w != 3000 || fsize < 3000*2000*4 {
		t.Errorf("whole picture %d wide, %d bytes", w, fsize)
	}
}

// A conversation's state not shown for a while lets go of what it caches
// for drawing (Markdown views, older messages) and keeps the draft.
func TestIdleStateTrimmed(t *testing.T) {
	states = map[string]*state{}
	t.Cleanup(func() { states = map[string]*state{} })
	st := stateOf("a")
	st.comp.text = "draft"
	st.earlier = make([]client.Item, 100)
	st.mdTok = &nui.Tokens{}
	st.usedAt = time.Now().Add(-stateIdle - time.Minute)
	statesTrimmed = time.Time{}
	stateOf("b")
	if st.earlier != nil || st.mdTok != nil {
		t.Error("an idle state kept its drawing caches")
	}
	if st.comp.text != "draft" || !st.md.ShareSelection {
		t.Error("trimming lost the draft or the options")
	}
}
