package convfold

import (
	"strings"
	"time"
)

// ZhText is the Chinese of the words the fold writes into a conversation
// itself (approvals answered, checkpoints, a stop). The app's table takes
// them in (client.AddZh); the Hub folds with them for a page in Chinese
// (Translator).
var ZhText = map[string]string{
	" (by Secretary Bot)": "（秘书 Bot 代答）",
	"Stopped":             "已停止",
	"allow once":          "允许一次", "allow always": "始终允许", "reject once": "拒绝", "reject always": "始终拒绝",
	"cancelled": "已取消", " (auto)": "（自动）", "Checkpoint %d": "检查点 %d", "Restored checkpoint %d": "已恢复到检查点 %d",
	"before turn %d": "第 %d 轮之前", ": ": "：",
}

// Translator is the fold's words in a language: "zh" Chinese, any other
// English.
func Translator(lang string) func(string) string {
	if lang != "zh" {
		return nil
	}
	return func(s string) string {
		if v, ok := ZhText[s]; ok {
			return v
		}
		return s
	}
}

func nonEmpty(ss ...string) string {
	for _, s := range ss {
		if s != "" {
			return s
		}
	}
	return ""
}

func nonZero(ts ...time.Time) time.Time {
	for _, t := range ts {
		if !t.IsZero() {
			return t
		}
	}
	return time.Time{}
}

func firstLine(s string, n int) string {
	return capRunes(strings.TrimSpace(strings.SplitN(s, "\n", 2)[0]), n)
}
