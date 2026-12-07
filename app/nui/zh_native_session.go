package nui

// zhNativeSession are the Chinese of strings only the native session page
// has.
var zhNativeSession = map[string]string{
	"Double-click to rename":            "双击重命名",
	"Copy the conversation as Markdown": "把对话复制为 Markdown",
	"Jump to latest":                    "跳到最新",
}

func init() {
	for k, v := range zhNativeSession {
		zhNative[k] = v
	}
}
