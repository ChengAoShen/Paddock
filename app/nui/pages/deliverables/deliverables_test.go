package deliverables

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
)

// linkSample adds a presented link and a tool's screenshot to the sample.
type linkSample struct{ *client.Mock }

func (s linkSample) Workspace(ctx context.Context) (*client.Workspace, error) {
	w, err := s.Mock.Workspace(ctx)
	if w == nil {
		return w, err
	}
	cp := *w
	cp.Deliverables = append([]client.Deliverable{
		{ID: "d-link", TaskID: "t-passkey", SessionID: "a-lead", Agent: "Lead", Icon: "claudecode", Title: "Staging site", Kind: "url", Path: "https://staging.example.com", Version: 1, Created: time.Now().Add(-3 * time.Minute)},
		{ID: "d-tool", TaskID: "t-passkey", SessionID: "a-lead", Agent: "Lead", Icon: "claudecode", Title: "Screenshot", Kind: "image", Path: "tool://a-lead/x/0", Version: 1, Created: time.Now().Add(-4 * time.Minute)},
	}, w.Deliverables...)
	return &cp, err
}

func zhApp(t *testing.T, start string, w int) *ui.Tester {
	t.Helper()
	client.Language, client.EnglishRoles = "zh", false
	nui.SetLang("zh")
	nui.SyncReads = true
	t.Cleanup(func() {
		nui.SyncReads = false
		nui.SetLang("en")
		client.Language, client.EnglishRoles = "en", true
	})
	b := nui.NewSourceBackend(linkSample{client.NewMock(false)}, nui.Platform{Sample: true, ShellVersion: "test"})
	t.Cleanup(func() { b.Close() })
	a := nui.New(b, nui.Options{Start: start, Sync: true})
	t.Cleanup(a.Close)
	a.SaveSettings(func(s *nui.Settings) { s.Language = "zh" })
	tt := ui.NewTester(a.View, w, 900)
	for range 4 {
		tt.Frame()
	}
	return tt
}

// In Chinese the cards' kinds, the Hub's own titles and the ages are
// Chinese; a presented link opens a plain line, not the Hub's 404.
func TestDeliverablesChinese(t *testing.T) {
	tt := zhApp(t, "/deliverables", 1440)
	for _, s := range []string{"图片", "文档", "改动", "网址", "截图", "3 分钟前"} {
		if !tt.HasText(s) {
			t.Errorf("no %q in %q", s, tt.Texts())
		}
	}
	for _, s := range []string{"image", "markdown", "diff", "Screenshot", "url"} {
		if tt.HasText(s) {
			t.Errorf("English %q left", s)
		}
	}
	tt = zhApp(t, "/deliverables/d-link", 1440)
	if !tt.HasText("这是一个网址") || !tt.HasText("在浏览器中打开") {
		t.Errorf("link: %q", tt.Texts())
	}
	for _, s := range tt.Texts() {
		if strings.Contains(s, "404") || strings.Contains(s, "无法加载") {
			t.Errorf("link shows %q", s)
		}
	}
}
