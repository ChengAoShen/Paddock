package board

import (
	"github.com/egoist/mygo/ui/markdown"
	"paddock/app/nui"
)

type boardState struct {
	tlFold   map[string]bool
	st       *state
	secState struct {
		msg     string
		sending bool
		md      markdown.Options
		seen    string // the last reply marked read
	}
	layoutOpen  bool
	prefsLoaded bool
}

func pageStateOf(a *nui.App) *boardState {
	return nui.StateOf[boardState](a, "pages.board", func() *boardState {
		s := &boardState{
			tlFold: map[string]bool{},
			st:     &state{asideW: nui.AsideW, open: map[string]bool{}},
		}
		nui.SidewaysCode(&s.secState.md)
		return s
	})
}
