package settings_test

import (
	"image"
	"log/slog"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"paddock/app/nui/nuitest"
	"paddock/internal/applog"
)

// diagHome is a fresh Paddock home with a log that has a record, an
// error carrying a key, and an email.
func diagHome(t *testing.T) string {
	home := proxyHome(t)
	t.Setenv("PADDOCK_HOME", home)
	applog.Start(home)
	t.Cleanup(applog.Stop)
	log := slog.New(applog.Handler())
	log.Info("gateway listening", "addr", "http://127.0.0.1:3535")
	log.Warn("upstream refused request", "account", "someone@example.com", "err", "401: x-api-key: sk-ant-api03-abcdefghijklmnopqrstuvwxyz0123456789")
	return home
}

// The section: the switch and the level change the setting at once; Copy
// diagnostics… shows everything first, then copies it.
func TestDiagnosticsSection(t *testing.T) {
	home := diagHome(t)
	for _, w := range []int{1440, 1000} {
		_, tt := settingsAt(t, "/settings?section=storage", "zh", w, 2600)
		for _, s := range []string{"诊断", "记录日志", "日志只记操作和错误，不含对话内容、文件内容和密钥。", "级别", "普通", "详细", "占用", "复制诊断信息…"} {
			if !tt.HasText(s) {
				t.Fatalf("%d: no %q: %q", w, s, tt.Texts())
			}
		}
		diagShot(t, tt, w, "diag-section-zh-"+strconv.Itoa(w), "诊断")
	}
	_, tt := settingsAt(t, "/settings?section=storage", "zh", 1440, 2600)
	if err := tt.Click("详细"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if s := applog.LoadSetting(home); s.Level != applog.LevelVerbose || s.Off || applog.Current().Level != applog.LevelVerbose {
		t.Fatalf("verbose: %+v", s)
	}
	clickSwitch(t, tt, "记录日志")
	if s := applog.LoadSetting(home); !s.Off || !applog.Current().Off {
		t.Fatalf("off: %+v", s)
	}
	if tt.HasText("级别") {
		t.Fatal("the level shows while the log is off")
	}
	clickSwitch(t, tt, "记录日志")

	if err := tt.Click("复制诊断信息…"); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 50 && !tt.HasText("复制"); i++ {
		tt.Frame()
	}
	var preview string
	for _, x := range tt.Texts() {
		if strings.HasPrefix(x, "Paddock diagnostics") {
			preview = x
		}
	}
	for _, want := range []string{"Paddock test (app)", "Role: the sample", "gateway listening", "account=s…@example.com", "x-api-key: …", "== Routes"} {
		if !strings.Contains(preview, want) {
			t.Fatalf("the preview has no %q:\n%s", want, preview)
		}
	}
	if strings.Contains(preview, "someone@") || strings.Contains(preview, "abcdefghijklmnop") {
		t.Fatalf("the preview has a secret:\n%s", preview)
	}
	note := "共 " + strconv.Itoa(len([]rune(preview))) + " 个字符。不含对话内容、文件内容和密钥，邮箱只留首字母和域名。"
	if !tt.HasText(note) {
		t.Fatalf("no %q: %q", note, tt.Texts())
	}
	tt.SetSize(1440, 900)
	tt.Frame()
	diagShot(t, tt, 1440, "diag-preview-zh-1440", "")
	if err := tt.Click("复制"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if tt.Clipboard() != preview {
		t.Fatalf("copied %d characters, the preview has %d", len(tt.Clipboard()), len(preview))
	}
	if tt.HasText(note) {
		t.Fatal("the preview stays open after Copy")
	}
}

// A conversation's "⋯" opens the preview at once (?diagnose=), on a
// device of another machine's Hub with the line saying so.
func TestDiagnosticsOfAConversation(t *testing.T) {
	diagHome(t)
	a, tt := settingsAt(t, "/settings?section=storage", "zh", 1440, 1400)
	a.Go("/settings?diagnose=4f2a9c1b7d3e")
	for i := 0; i < 50 && !tt.HasText("这段对话的诊断信息"); i++ {
		tt.Frame()
	}
	if !tt.HasText("这段对话的诊断信息") {
		t.Fatalf("no preview: %q", tt.Texts())
	}
}

// clickSwitch flips the switch named name.
func clickSwitch(t *testing.T, tt *ui.Tester, name string) {
	t.Helper()
	sw, ok := tt.AccessByRole(ui.RoleSwitch, name)
	if !ok {
		t.Fatalf("no switch %q", name)
	}
	tt.ClickAt(sw.Bounds.X+sw.Bounds.W/2, sw.Bounds.Y+sw.Bounds.H/2)
	tt.Frame()
}

// diagShot writes the tester's picture to $DIAG_SHOTS/<name>.png when
// set; from is the text the picture starts a little above ("" for all).
func diagShot(t *testing.T, tt *ui.Tester, w int, name, from string) {
	dir := os.Getenv("DIAG_SHOTS")
	if dir == "" {
		return
	}
	img := tt.Image()
	var out image.Image = img
	if from != "" {
		if r, ok := tt.Find(from); ok {
			s := float32(img.Bounds().Dx()) / float32(w)
			y0 := int((r.Y - 60) * s)
			out = img.SubImage(image.Rect(0, max(0, y0), img.Bounds().Dx(), min(img.Bounds().Dy(), y0+int(520*s))))
		}
	}
	nuitest.SavePNG(t, filepath.Join(dir, name+".png"), out)
}
