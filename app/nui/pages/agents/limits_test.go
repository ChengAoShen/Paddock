package agents

import (
	"testing"

	"paddock/app/client"
	"paddock/app/nui"
)

// What a program cannot do under Paddock reads as one plain sentence, in
// Chinese too.
func TestLimitLine(t *testing.T) {
	nui.SetLang("zh")
	defer nui.SetLang("en")
	for _, c := range []struct {
		pr   client.Program
		want string
	}{
		{client.Program{ID: "goose"}, ""},
		{client.Program{ID: "openclaw", GatewayOnly: true}, "已接入额度池；请在它自己的应用里用，这里不能开对话"},
		{client.Program{ID: "droid", SignIn: "a Factory account (run droid once and sign in)"}, "需要 Factory 账号（先运行一次 droid 并登录）"},
		{client.Program{ID: "codewhale", NoMCP: true}, "没有团队工具：它不接受 MCP 服务器"},
		{client.Program{ID: "kimi", NoAsk: true}, "不会先询问就改文件：它没有“改动前询问”的模式"},
	} {
		if got := limitLine(c.pr); got != c.want {
			t.Errorf("%s: %q, want %q", c.pr.ID, got, c.want)
		}
	}
}
