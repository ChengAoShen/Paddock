package nui

// zhNativeNewtask are the Chinese of strings only the native start page
// has (nui/pages/newtask); merged into zhNative.
var zhNativeNewtask = map[string]string{
	"What should the agent do? You can leave it empty":                                       "要 Agent 做什么？可以留空",
	"What should the agents do? Optional: left empty, the lead waits for your first message": "要 Agent 们做什么？选填：留空时主控会等你发第一条消息",
	"Say what should be true when it is done.":                                               "写下完成时应该达成什么。",
	"Versions and pipelines need the task: write it in the prompt.":                          "多版本和流水线要按任务开工：请在提示词里写上任务。",
	"Only images can be attached here. Add other files in the conversation.":                 "这里只能附带图片，其他文件请在对话里添加。",
	"Work toward a goal":                          "目标",
	"One agent keeps at it until the goal is met": "一个 Agent 一直做到目标达成",
	"What should be true when it is done?":        "做完时应当是什么样？",
	"until the goal is met":                       "直到目标达成",
	"Search projects":                             "搜索项目",
	"The project is named {0}, as its folder":     "项目名为 {0}，与文件夹同名",
	"The agent did not start.":                    "Agent 没有启动。",
}

func init() {
	for k, v := range zhNativeNewtask {
		zhNative[k] = v
	}
}
