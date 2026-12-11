package approvals

import (
	"paddock/app/nui"
	"time"
)

type queueState struct {
	leaving  map[string]time.Time
	cards    map[string]*cardState
	queueSel string
	phoneAll bool
}

func pageStateOf(a *nui.App) *queueState {
	return nui.StateOf[queueState](a, "pages.board.approvals", func() *queueState {
		return &queueState{
			leaving: map[string]time.Time{},
			cards:   map[string]*cardState{},
		}
	})
}
