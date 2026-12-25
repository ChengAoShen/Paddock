package nui

import (
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// ShownLine is a text in look that takes no room while it has nothing to
// say (text is ""): a note, a warning, a reading a source may not have. tip
// is its hover tip, nil for none.
func ShownLine(text, tip func() string, look ...style.Attr) {
	shownText(text, func() ui.Element {
		t := ui.Text(text).Style(look...)
		if tip != nil {
			t.Tooltip(tip)
		}
		return t
	})
}
