package nui

// The Chinese of a project's menu in the sidebar, its "Remove from list"
// confirm and the mark of a project whose folder is gone: added to
// zhNative.
func init() {
	for en, zh := range map[string]string{
		"Remove from list…":                              "从列表移除…",
		"Remove from list":                               "从列表移除",
		"Archives its conversations; files on disk stay": "归档它的对话；磁盘上的文件不动",
		"Remove “{0}” from the list?":                    "从列表移除“{0}”？",
		"Its one conversation is archived. You can restore it from Conversations.":     "它的 1 个对话会被归档，可以在“对话”里恢复。",
		"Its {0} conversations are archived. You can restore them from Conversations.": "它的 {0} 个对话会被归档，可以在“对话”里恢复。",
		"Files on disk stay as they are.":                                              "磁盘上的文件保持不动。",
		"Folder no longer exists":                                                      "文件夹不存在",
		"Its folder no longer exists":                                                  "它的文件夹不存在",
	} {
		zhNative[en] = zh
	}
}
