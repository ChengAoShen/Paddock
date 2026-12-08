package nui

// zhNativeSession are the Chinese of strings only the native session page
// has.
var zhNativeSession = map[string]string{
	"Effort":                            "推理强度",
	"Reasoning effort":                  "推理强度",
	"Agent options":                     "Agent 选项",
	"Double-click to rename":            "双击重命名",
	"Latest message":                    "最新消息",
	"Final message":                     "最终回复",
	"Copy as Markdown":                  "复制为 Markdown",
	"Save as a Markdown file…":          "保存为 Markdown 文件…",
	"Open a shell here":                 "在此打开终端",
	"In the session's worktree":         "在会话的工作树中",
	"Copy the conversation as Markdown": "把对话复制为 Markdown",
	"Jump to latest":                    "跳到最新",
	"+{0} more queued":                  "还有 {0} 条排队",
	"{0} attachments":                   "{0} 个附件",
	"Sent to {0}":                       "已发送给 {0}",

	"Queue":                                 "排队",
	"Steer":                                 "引导",
	"Steer now":                             "立即引导",
	"Stop and send":                         "停止并发送",
	"After this turn":                       "本轮结束后再发",
	"Into this turn, at its next step":      "送进本轮，下一步就读到",
	"Stop this turn, then run this message": "先停下本轮，再运行这条消息",
	"{0} reads new messages only between turns": "{0} 只在两轮之间读取新消息",
	"More ways to send":                         "更多发送方式",
	"Send now":                                  "立即发送",
	"Move up":                                   "上移",
	"Move down":                                 "下移",
	"Queue paused":                              "队列已暂停",
	"Resume queue":                              "继续队列",
	"Sent while working":                        "工作中送达",
	"Messages":                                  "消息",
	"When the agent is working, Enter…":         "Agent 工作时，按 Enter…",
	"{0} does the other. An agent that cannot be steered always queues.": "{0} 则相反。不能引导的 Agent 一律排队。",

	"Send a message, paste or drop images and files, @ to mention a file or another agent": "发消息，可粘贴或拖入图片和文件，@ 提及文件或其他 Agent",

	"Edit & resend": "编辑并重发",
	"Put it back in the composer, from before it": "放回输入框，从它之前重新开始",
	"Edit this message and send it again? Files go back to before its turn and the conversation to the message before it; the undone branch is kept, and its text goes into the composer.": "编辑这条消息并重新发送？文件回到它那一轮之前，对话回到它的上一条消息；被撤销的分支会保留，它的文字会放进输入框。",
	"Its attachments cannot be restored: attach them again.": "它的附件无法恢复，请重新添加。",
	"Show in Changes":             "在变更中查看",
	"Show all {0} lines":          "显示全部 {0} 行",
	"Open in Changes":             "在变更中打开",
	"No diff for this file.":      "这个文件没有可显示的差异。",
	"Find in conversation":        "在对话中查找",
	"{0} of {1}":                  "第 {0} 个，共 {1} 个",
	"Searching earlier messages…": "正在搜索更早的消息…",
	"No matches":                  "没有匹配",
	"Previous match":              "上一个匹配",
	"Next match":                  "下一个匹配",
	"{0} cached":                  "其中缓存 {0}",
	"Open larger":                 "放大查看",
	// Quiet lines of the conversation: what happened around it.
	"Compacting context…":  "正在压缩上下文…",
	"Context compacted":    "已压缩上下文",
	"{0} → {1} tokens":     "{0} → {1} tokens",
	"from {0} tokens":      "压缩前 {0} tokens",
	"Mode: {0}":            "模式：{0}",
	"Model: {0}":           "模型：{0}",
	"Title: {0}":           "标题：{0}",
	"Retrying the request": "正在重试请求",
	"Rate limit reached":   "已达到速率限制",
	"Rate limit warning":   "即将达到速率限制",
}

func init() {
	for k, v := range zhNativeSession {
		zhNative[k] = v
	}
}
