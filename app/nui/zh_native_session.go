package nui

// zhNativeSession are the Chinese of strings only the native session page
// has.
var zhNativeSession = map[string]string{
	"Double-click to rename":            "双击重命名",
	"Copy as Markdown":                  "复制为 Markdown",
	"Save as a Markdown file…":          "保存为 Markdown 文件…",
	"Open a shell here":                 "在此打开终端",
	"In the session's worktree":         "在会话的工作树中",
	"Copy the conversation as Markdown": "把对话复制为 Markdown",
	"Jump to latest":                    "跳到最新",
	"+{0} more queued":                  "还有 {0} 条排队",
	"{0} attachments":                   "{0} 个附件",
}

func init() {
	for k, v := range zhNativeSession {
		zhNative[k] = v
	}
}
