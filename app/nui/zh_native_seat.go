package nui

// The Chinese of the seat picker (seatpick.go) and the Graph's side
// panel: added to zhNative.
func init() {
	for en, zh := range map[string]string{
		"{0} cannot run {1}: it starts on {2}.":              "{0} 不能用 {1}：改用 {2}。",
		"Needs another program":                              "需要换程序",
		"Switch now":                                         "现在就换",
		"Switches when this turn ends.":                      "这一轮结束后再换。",
		"After this turn: {0}":                               "这一轮结束后换成 {0}",
		"Agent details":                                      "Agent 详情",
		"Earlier in this place":                              "这个位置之前的对话",
		"{0} earlier sessions in this place":                 "这个位置之前有 {0} 个对话",
		"Its place stays: name, role, team, queue and goal.": "位置不变：名字、角色、团队、队列和目标都保留。",
	} {
		zhNative[en] = zh
	}
}
