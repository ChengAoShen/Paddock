package main

import (
	"html"
	"strings"

	"paddock/internal/agentcfg"
)

// agentsTable is the Agent programs page's table: every program in the
// catalog, in its order, from the same records as docs/AGENTS.md's table
// (internal/agentcfg/agentsdoc_test.go), so neither can say what the code
// does not.
func agentsTable(l lang) string {
	zh := l.id == "zh"
	pick := func(en, z string) string {
		if zh {
			return z
		}
		return en
	}
	head := []string{
		pick("Program", "程序"), pick("Checked", "验证版本"), pick("Runs here", "开对话"),
		pick("Asks first", "改动前询问"), pick("Diffs", "改动显示为 diff"),
		pick("Switches model", "本对话内换模型"), pick("Team tools", "团队工具"),
		pick("Library MCP", "资料库 MCP"), pick("Library skills", "资料库技能"),
		pick("Pool", "接入额度池"),
	}
	yes := func(b bool) string {
		if b {
			return `<span class="yes" title="` + pick("Yes", "能") + `">✓</span>`
		}
		return `<span class="no" title="` + pick("No", "不能") + `">—</span>`
	}
	var b strings.Builder
	b.WriteString("<div class=\"table wide\"><table class=\"progs\">\n<thead><tr>")
	for _, h := range head {
		b.WriteString("<th>" + h + "</th>")
	}
	b.WriteString("</tr></thead>\n<tbody>\n")
	for _, a := range agentcfg.Agents {
		var note []string
		switch {
		case a.GatewayOnly:
			note = append(note, pick("Its ACP goes through its own gateway: use it in its own window", "它的 ACP 要走它自己的网关：在它自己的窗口里用"))
		case len(a.ACP) == 0:
			note = append(note, pick("No ACP: it can only use the pool and get the Library", "没有 ACP：只能接入额度池和同步资料库"))
		}
		if a.SignIn != "" {
			note = append(note, pick("Needs its own account's sign-in", "需要它自己的账号登录"))
		}
		if a.NoMCP {
			note = append(note, pick("It fails when a conversation brings MCP servers, so it gets none", "对话带着 MCP 服务器它就报错，所以不给它"))
		}
		if a.NoAsk {
			note = append(note, pick("Changes files without asking", "改文件前不询问"))
		}
		// the note goes under the program's name, so the table fits the page
		b.WriteString("<tr><td><b>" + html.EscapeString(a.Name) + "</b> <code>" + html.EscapeString(a.ID) + "</code>")
		if len(note) > 0 {
			b.WriteString("<small>" + html.EscapeString(strings.Join(note, pick("; ", "；"))) + "</small>")
		}
		b.WriteString("</td>")
		if c := a.Can; c != nil {
			b.WriteString("<td>" + html.EscapeString(c.Verified) + "</td>")
			for _, v := range []bool{c.Sessions, c.Approvals, c.Diffs, c.ModelSwitch, c.TeamTools, c.LibraryMCP, c.Skills} {
				b.WriteString("<td>" + yes(v) + "</td>")
			}
		} else {
			b.WriteString("<td class=\"none\" colspan=\"8\">" + pick("Not run in Paddock yet", "还没在 Paddock 里跑过") + "</td>")
		}
		b.WriteString("<td>" + yes(a.Wireable()) + "</td></tr>\n")
	}
	b.WriteString("</tbody></table></div>\n")
	return b.String()
}
