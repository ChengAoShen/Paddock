package nui

import (
	"strings"

	"github.com/egoist/mygo/ui"
)

// KeysText is a text that names keys as a Mac writes them (⌘1, ⌘⏎), in the
// words of the system it shows on: Ctrl+1 on Windows and Linux.
func KeysText(text string) string {
	if strings.Contains(ui.ShortcutText(ui.Cmd, ui.KeyK), "⌘") {
		return text
	}
	return ctrlText(text)
}

var ctrlWords = strings.NewReplacer("⌘⇧", "Ctrl+Shift+", "⇧⌘", "Ctrl+Shift+", "⌥⌘", "Ctrl+Alt+", "⇧", "Shift+", "⌘-", "Ctrl-", "⌘ ", "Ctrl ", "⌘", "Ctrl+", "⏎", "Enter", "⌫", "Backspace")

func ctrlText(text string) string { return ctrlWords.Replace(text) }
