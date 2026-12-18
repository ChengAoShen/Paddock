package conversations_test

import (
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/client/sample"
	"paddock/app/nui"
)

// Paddock's own stream never shows as a conversation's preview: the inbox
// says the lead's report short, in Chinese, and a team notice sent on the
// bus is passed over (NUI_SHOTS=dir: conversations-preview-zh.png).
func TestInboxPreviewNotPaddockNotes(t *testing.T) {
	client.SetLanguage("zh", false)
	t.Cleanup(func() { client.SetLanguage("en", true) })
	m := sample.New(false)
	m.AgentSays("t-passkey", "a-lead", "汇报（完成）：通行密钥登录已合并，测试全部通过。\n\nCause: …\n(branch paddock/x, worktree /w/x)")
	m.AgentSays("t-passkey", "a-lead", "[Paddock team] You have a new message.\n\n--- report from 后端 ---\nReport (done): ok\n\nReply with the paddock send_message tool (to: \"后端\") when an answer is needed.")
	b := nui.NewSourceBackend(m, nui.Platform{Sample: true, ShellVersion: "test"})
	a := nui.New(b, nui.Options{Start: "/sessions", Sync: true})
	t.Cleanup(func() { b.Close(); a.Close() })
	a.SaveSettings(func(s *nui.Settings) { s.Language = "zh" })
	tt := ui.NewTester(a.View, 1440, 900)
	tt.SetScale(2)
	for range 4 {
		tt.Frame()
	}
	shotTo(t, tt, "conversations-preview-zh.png")
	all := strings.Join(tt.Texts(), "\n")
	for _, bad := range []string{"[Paddock", "You have a new message", "--- report from", "Report (done)", "汇报（完成）"} {
		if strings.Contains(all, bad) {
			t.Errorf("the page shows Paddock's stream %q", bad)
		}
	}
	if !strings.Contains(all, "负责人 汇报：已完成 · 通行密钥登录已合并，测试全部通过。") {
		t.Errorf("the lead's report is not said short: %q", tt.Texts())
	}
}
