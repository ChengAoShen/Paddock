package deliverables

import (
	"context"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
)

func TestIsText(t *testing.T) {
	mp4 := []byte{0, 0, 0, 0x20, 'f', 't', 'y', 'p', 'i', 's', 'o', 'm', 0, 0, 2, 0}
	for _, c := range []struct {
		b    []byte
		want bool
	}{
		{[]byte("hello\n世界"), true},
		{nil, true},
		{[]byte("a\x00b"), false},
		{[]byte{0xff, 0xfe, 'a'}, false},
		{mp4, false},
	} {
		if got := isText(c.b); got != c.want {
			t.Errorf("isText(%q) = %v, want %v", c.b, got, c.want)
		}
	}
}

// binSample adds a binary file with a code-like kind and a video.
type binSample struct {
	*client.Mock
	reads *atomic.Int32
}

func (s binSample) Workspace(ctx context.Context) (*client.Workspace, error) {
	w, err := s.Mock.Workspace(ctx)
	if w == nil {
		return w, err
	}
	cp := *w
	cp.Deliverables = append([]client.Deliverable{
		{ID: "d-bin", TaskID: "t-passkey", SessionID: "a-lead", Agent: "Lead", Icon: "claudecode", Title: "data.bin", Kind: "code", Path: "out/data.bin", Size: 16, Version: 1, Created: time.Now(), Presented: true},
		{ID: "d-vid", TaskID: "t-passkey", SessionID: "a-lead", Agent: "Lead", Icon: "claudecode", Title: "demo.mp4", Kind: "video", Path: "out/demo.mp4", Mime: "video/mp4", Size: 64 << 20, Version: 1, Created: time.Now(), Presented: true},
	}, w.Deliverables...)
	return &cp, err
}

func (s binSample) File(ctx context.Context, ref string) (string, []byte, error) {
	switch ref {
	case "dlv:d-bin":
		return "application/octet-stream", []byte{0, 0, 0, 0x20, 'f', 't', 'y', 'p', 0xff, 0xfe, 0, 1, 2, 3, 4, 5}, nil
	case "dlv:d-vid":
		s.reads.Add(1)
		return "video/mp4", make([]byte, 16), nil
	}
	return s.Mock.File(ctx, ref)
}

func binApp(t *testing.T, start string, phone bool) (*ui.Tester, *atomic.Int32) {
	t.Helper()
	zhApp(t, "/deliverables", 1440) // the language and the control row, put back after
	reads := new(atomic.Int32)
	b := nui.NewSourceBackend(binSample{client.NewMock(false), reads}, nui.Platform{OS: "darwin", Phone: phone, Sample: true, ShellVersion: "test"})
	t.Cleanup(func() { b.Close() })
	a := nui.New(b, nui.Options{Start: start, Sync: true})
	t.Cleanup(a.Close)
	a.SaveSettings(func(s *nui.Settings) { s.Language = "zh" })
	w := 1440
	if phone {
		w = 390
	}
	tt := ui.NewTester(a.View, w, 900)
	frames(tt)
	return tt, reads
}

// A file that is not UTF-8 text is never drawn as text: a card says it
// can't be previewed, with its size.
func TestViewerBinaryNotText(t *testing.T) {
	tt, _ := binApp(t, "/deliverables/d-bin", false)
	if !tt.HasText("这个文件无法预览") {
		t.Fatalf("no cannot-preview card in %q", tt.Texts())
	}
	for _, s := range tt.Texts() {
		if strings.Contains(s, "ftyp") || strings.ContainsRune(s, 0) || strings.ContainsRune(s, utf8RuneError) {
			t.Fatalf("binary drawn as text: %q", s)
		}
	}
}

const utf8RuneError = '�'

// A video is played, not read: without a web view (a phone) a card opens
// it in the system's player, and the file is not loaded whole.
func TestViewerVideoOnPhone(t *testing.T) {
	for _, phone := range []bool{false, true} {
		tt, reads := binApp(t, "/deliverables/d-vid", phone)
		if !tt.HasText("用系统播放器播放") {
			t.Fatalf("phone=%v: no player card in %q", phone, tt.Texts())
		}
		if n := reads.Load(); n != 0 {
			t.Fatalf("phone=%v: the video was read whole %d times", phone, n)
		}
	}
}
