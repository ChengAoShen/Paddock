package settings_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/client/sample"
	"paddock/app/nui"
	"paddock/app/nui/nuitest"
)

// reportPreview is the sheet's text that goes to GitHub.
func reportPreview(tt *ui.Tester) string {
	for _, x := range tt.Texts() {
		if strings.HasPrefix(x, "**What happened**") {
			return x
		}
	}
	return ""
}

// Report a problem shows what goes in: the version, the system and the
// diagnostics' summary, masked; the log only when ticked. Copy copies
// that; nothing is sent.
func TestReportSheet(t *testing.T) {
	diagHome(t)
	a, tt := settingsAt(t, "/settings?section=storage", "zh", 1440, 2600)
	if !tt.HasText("反馈") || !tt.HasText("报告问题…") {
		t.Fatalf("no feedback row: %q", tt.Texts())
	}
	a.Go("/settings?report=1")
	for i := 0; i < 50 && reportPreview(tt) == ""; i++ {
		tt.Frame()
	}
	body := reportPreview(tt)
	for _, want := range []string{"**Version**: Paddock test · ", "Paddock test (app)", "Role: the sample", "<details>"} {
		if !strings.Contains(body, want) {
			t.Fatalf("the report has no %q:\n%s", want, body)
		}
	}
	for _, no := range []string{"gateway listening", "someone@", "sk-ant", "== Log"} {
		if strings.Contains(body, no) {
			t.Fatalf("the report has %q without the log ticked:\n%s", no, body)
		}
	}
	for _, s := range []string{"报告问题", "附上最近的日志", "复制诊断信息", "在 GitHub 上提交", "发邮件"} {
		if !tt.HasText(s) {
			t.Fatalf("no %q: %q", s, tt.Texts())
		}
	}
	tt.SetSize(1440, 900)
	tt.Frame()
	reportShot(t, tt, "report-zh-1440")

	if err := tt.Click("附上最近的日志"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	body = reportPreview(tt)
	if !strings.Contains(body, "gateway listening") || !strings.Contains(body, "s…@example.com") || strings.Contains(body, "abcdefghijklmnop") {
		t.Fatalf("the log ticked:\n%s", body)
	}
	if err := tt.Click("复制诊断信息"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if c := tt.Clipboard(); !strings.Contains(c, "gateway listening") || strings.Contains(c, "someone@") {
		t.Fatalf("copied %q", c)
	}
}

func TestReportSheetPhone(t *testing.T) {
	diagHome(t)
	nui.SetLang("zh")
	client.SetLanguage("zh", false)
	nui.SyncReads = true
	t.Cleanup(func() { nui.SyncReads = false; nui.SetLang("en") })
	b := nui.NewSourceBackend(sample.New(false), nui.Platform{Sample: true, Phone: true, ShellVersion: "test"})
	t.Cleanup(func() { b.Close() })
	a := nui.New(b, nui.Options{Start: "/settings?report=1", Sync: true})
	t.Cleanup(a.Close)
	a.SaveSettings(func(s *nui.Settings) { s.Language = "zh" })
	tt := ui.NewTester(a.PhoneView("/settings?report=1"), 393, 852)
	tt.SetScale(2)
	for i := 0; i < 50 && reportPreview(tt) == ""; i++ {
		tt.Frame()
	}
	if reportPreview(tt) == "" || !tt.HasText("在 GitHub 上提交") {
		t.Fatalf("no sheet on the phone: %q", tt.Texts())
	}
	reportShot(t, tt, "report-zh-phone")
}

// reportShot writes the picture to $DIAG_SHOTS/<name>.png when set.
func reportShot(t *testing.T, tt *ui.Tester, name string) {
	if dir := os.Getenv("DIAG_SHOTS"); dir != "" {
		nuitest.SavePNG(t, filepath.Join(dir, name+".png"), tt.Image())
	}
}
