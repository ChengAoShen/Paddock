package convfold

import (
	"strings"
	"time"
)

// ZhText is the Chinese of the words the fold writes into a conversation
// itself (approvals answered, checkpoints, a stop). The app's table takes
// them in (client.AddZh); the Hub folds with them for a page in Chinese
// (Translator).
var ZhText = map[string]string{
	" (by Secretary Bot)": "（秘书 Bot 代答）",
	"Stopped":             "已停止",
	"Rewound":             "已回退",
	"Rewound, files too":  "已回退，文件也还原了",
	"allow once":          "允许一次", "allow always": "始终允许", "reject once": "拒绝", "reject always": "始终拒绝",
	"cancelled": "已取消", " (auto)": "（自动）", "Checkpoint %d": "检查点 %d", "Restored checkpoint %d": "已恢复到检查点 %d",
	"before turn %d": "第 %d 轮之前", ": ": "：",
	// the pool's Claude Code (agentd claudeask.go)
	"This turn ran in Compatible mode":                    "这一轮跑在兼容模式",
	"Claude Code is asking something: answer it to go on": "Claude Code 在问你一件事，回答后接着跑",
	"Claude Code's question was dismissed":                "已忽略 Claude Code 的提问",
	"Claude Code's question changed; nothing was pressed": "Claude Code 的提问变了，没有按任何键",
	"The answer couldn't reach Claude Code":               "回答没能送到 Claude Code",
	"reason: ":                                            "原因：",
	"Claude Code's prompt didn't take the image":          "Claude Code 的输入框没有收下图片",
	"Claude Code's prompt didn't take the message":        "Claude Code 的输入框没有收下这条消息",
	"Save mode didn't start":                              "省额度没有启动",
	"the interactive mode stalled waiting on a tool call": "交互界面等工具调用时卡住了",
	"the image can't be pasted into Claude Code's prompt": "这张图片贴不进 Claude Code 的输入框",
	// a start that takes long (agentd kept.go)
	"Still starting. A system prompt may be waiting on the screen of the Mac this runs on: click Allow there, over Screen Sharing if you are away": "还在启动。运行它的那台 Mac 上可能有系统弹窗在等人点：请到那台 Mac 上点“允许”，人不在旁边可以用屏幕共享",
	// a program started again on changed MCP servers (mcpText)
	"MCP servers updated: ": "MCP 服务器已更新：",
	"{names} added":         "新增 {names}", "{names} removed": "移除 {names}", "{names} changed": "更新 {names}",
	"{name}, {name}": "{name}、{name}", "{part}; {part}": "{part}；{part}",
}

// mcpChange is a notice's "mcp" (agentd MCPChange).
type mcpChange struct {
	Added   []string `json:"added"`
	Removed []string `json:"removed"`
	Changed []string `json:"changed"`
}

// mcpText is the line for MCP servers that changed: "MCP servers updated:
// excalidraw added", "MCP 服务器已更新：新增 excalidraw".
func (c *Conv) mcpText(m mcpChange) string {
	// The separators are taken from a pattern, so that a bare ", " is no
	// key of the table.
	nameSep := strings.TrimSuffix(strings.TrimPrefix(c.zh("{name}, {name}"), "{name}"), "{name}")
	partSep := strings.TrimSuffix(strings.TrimPrefix(c.zh("{part}; {part}"), "{part}"), "{part}")
	var parts []string
	for _, p := range []struct {
		names []string
		how   string
	}{{m.Added, "{names} added"}, {m.Removed, "{names} removed"}, {m.Changed, "{names} changed"}} {
		if len(p.names) > 0 {
			parts = append(parts, strings.Replace(c.zh(p.how), "{names}", strings.Join(p.names, nameSep), 1))
		}
	}
	return c.zh("MCP servers updated: ") + strings.Join(parts, partSep)
}

// Translator is the fold's words in a language: "zh" Chinese, any other
// English.
func Translator(lang string) func(string) string {
	if lang != "zh" {
		return nil
	}
	return func(s string) string {
		if v, ok := ZhText[s]; ok {
			return v
		}
		return s
	}
}

func nonEmpty(ss ...string) string {
	for _, s := range ss {
		if s != "" {
			return s
		}
	}
	return ""
}

func nonZero(ts ...time.Time) time.Time {
	for _, t := range ts {
		if !t.IsZero() {
			return t
		}
	}
	return time.Time{}
}

func firstLine(s string, n int) string {
	return capRunes(strings.TrimSpace(strings.SplitN(s, "\n", 2)[0]), n)
}
