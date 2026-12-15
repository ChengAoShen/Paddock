package client

import "testing"

// Paddock's own words in a team message are in Chinese in a Chinese app;
// what the agent wrote stays.
func TestBusTextZh(t *testing.T) {
	old := Lang()
	t.Cleanup(func() { setLang(old) })
	setLang("zh")
	in := "Report (done): Added the expiry check.\n(reported over the reviewer's objection)\n(branch paddock/x, worktree /w/x)"
	want := "汇报（完成）：Added the expiry check.\n（审查者反对，仍按完成汇报）\n（分支 paddock/x，工作区 /w/x）"
	if got := busText("report", in); got != want {
		t.Errorf("report:\n%s\nwant\n%s", got, want)
	}
	if got := busText("share", "Shared notes.md"); got != "分享了 notes.md" {
		t.Errorf("share: %q", got)
	}
	if got := busText("message", "Report (done): mine"); got != "Report (done): mine" {
		t.Errorf("an agent's message changed: %q", got)
	}
	setLang("en")
	if got := busText("report", in); got != in {
		t.Errorf("English changed: %q", got)
	}
}

// setLang sets the pages' language alone.
func setLang(l string) { lang.Store(l) }
