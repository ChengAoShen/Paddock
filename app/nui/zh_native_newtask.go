package nui

// zhNativeNewtask are the Chinese of strings only the native start page
// has (nui/pages/newtask); merged into zhNative.
var zhNativeNewtask = map[string]string{
	"What should the agent do? You can leave it empty":                       "要 Agent 做什么？可以留空",
	"Only images can be attached here. Add other files in the conversation.": "这里只能附带图片，其他文件请在对话里添加。",
}

func init() {
	for k, v := range zhNativeNewtask {
		zhNative[k] = v
	}
}
