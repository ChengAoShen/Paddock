package nui

// zhNativeModePick are the Chinese of the permission picker an agent is
// made with (modepick.go) and of its fixed rows; merged into zhNative.
var zhNativeModePick = map[string]string{
	"What the agents do":                  "Agent 做什么",
	"What the agent does":                 "Agent 做什么",
	"Set all":                             "全部设为",
	"Set every agent's permission":        "把每个 Agent 的权限设成同一个",
	"{0} asks before each edit here too.": "{0} 在这里也会每次编辑前询问。",
	"An advisor only reads: it answers and changes nothing.":               "顾问只读：只回答，不改动任何东西。",
	"A reviewer only reads: it reports what it finds and changes nothing.": "审查者只读：只报告发现，不改动任何东西。",
}

func init() {
	for k, v := range zhNativeModePick {
		zhNative[k] = v
	}
}
