package board

import (
	"paddock/app/nui"
)

type boardState struct {
	tlFold      map[string]bool
	st          *state
	layoutOpen  bool
	prefsLoaded bool
}

func pageStateOf(a *nui.App) *boardState {
	return nui.StateOf[boardState](a, "pages.board", func() *boardState {
		return &boardState{
			tlFold: map[string]bool{},
			st:     &state{asideW: nui.AsideW, open: map[string]bool{}},
		}
	})
}
