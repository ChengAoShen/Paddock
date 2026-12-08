package nui

// zhNativeNewtask are the Chinese of strings only the native start page
// has (nui/pages/newtask); merged into zhNative.
var zhNativeNewtask = map[string]string{
	"What should the agent do? (optional: you can also just start talking)":     "要这个 Agent 做什么？（可不填：之后直接对话也行）",
	"Only pictures go with a new task; attach other files in the conversation.": "新任务只能附带图片；其他文件请在对话中附加。",
}

func init() {
	for k, v := range zhNativeNewtask {
		zhNative[k] = v
	}
}
