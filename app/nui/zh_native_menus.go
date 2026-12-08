package nui

// The Chinese of the conversation's ⋯ menu, tidied into groups: added to
// zhNative.
func init() {
	for en, zh := range map[string]string{
		"Branch out":                                                        "分出",
		"New session in its own worktree":                                   "在独立工作树里开新会话",
		"It works in its own worktree":                                      "在独立工作树里工作",
		"The lead compares and merges":                                      "主控比较并合并",
		"Summarize to free up context":                                      "总结以腾出上下文",
		"Codex keeps working toward it":                                     "Codex 持续朝它推进",
		"Agent's terminal":                                                  "Agent 终端",
		"Give each line of work to the agent that suits it":                 "把每条线交给合适的 Agent",
		"Reads go ahead; changes ask":                                       "读取直接进行，改动先询问",
		"Edits go ahead; commands still ask":                                "编辑直接通过，命令仍询问",
		"Reads and plans; changes nothing":                                  "只读和规划，不改动",
		"Stop this turn, then send":                                         "停下本轮，再发送",
		"Your Claude Code defaults to bypass. Paddock asks before changes.": "你的 Claude Code 默认是 bypass，Paddock 默认改动前询问。",
		"Use bypass here too":                                               "这里也用 bypass",
	} {
		zhNative[en] = zh
	}
}
