package agents

import (
	"testing"

	"paddock/app/client"
	"paddock/app/nui"
)

// What a program does under Paddock, in Chinese too: a plain sentence
// when it cannot be a session here, else only what it misses (nothing for
// one that does all of it), the full list in the tooltip (SPEC §11.3).
func TestLimitLine(t *testing.T) {
	nui.SetLang("zh")
	defer nui.SetLang("en")
	for _, c := range []struct {
		pr        client.Program
		want, tip string
	}{
		{client.Program{ID: "goose"}, "未验证：还没在 Paddock 里跑过对话", ""}, // never run here (0.0.23: said)
		{client.Program{ID: "openclaw", GatewayOnly: true}, "已接入额度池；请在它自己的应用里用，这里不能开对话", ""},
		{client.Program{ID: "droid", SignIn: "a Factory account (run droid once and sign in)"}, "需要 Factory 账号（先运行一次 droid 并登录）", ""},
		{client.Program{ID: "codewhale", NoMCP: true}, "没有团队工具：它不接受 MCP 服务器", ""},
		{client.Program{ID: "x", NoAsk: true}, "不会先询问就改文件：它没有“改动前询问”的模式", ""},
		{client.Program{ID: "claude", Can: &client.ProgramCan{Verified: "2.1.340", Sessions: true, Approvals: true, Diffs: true, ModelSwitch: true,
			TeamTools: true, LibraryMCP: true, Skills: true}}, "",
			"全部可用：对话 · 审批 · 差异 · 原地换模型 · 团队工具 · MCP · 技能（在 2.1.340 上验证）"},
		{client.Program{ID: "kimi", Can: &client.ProgramCan{Verified: "2.9.1", Sessions: true, Diffs: true, TeamTools: true, LibraryMCP: true, Skills: true}},
			"没有审批、原地换模型", "没有审批、原地换模型；对话 · 差异 · 团队工具 · MCP · 技能（在 2.9.1 上验证）"},
		// Pi asks before edits where edits are allowed too: said, not a surprise
		{client.Program{ID: "pi", Can: &client.ProgramCan{Verified: "1.8.0", Sessions: true, Approvals: true, Diffs: true, ModelSwitch: true, Skills: true, EditsAsk: true}},
			"没有团队工具、MCP、自动允许编辑", ""},
		{client.Program{ID: "crush", Can: &client.ProgramCan{Verified: "0.105.0", LibraryMCP: true}}, "没有对话、技能", "没有对话、技能；MCP（在 0.105.0 上验证）"},
	} {
		got, tip := limitLine(c.pr)
		if got != c.want || c.tip != "" && tip != c.tip {
			t.Errorf("%s: %q (%q), want %q", c.pr.ID, got, tip, c.want)
		}
	}
}
