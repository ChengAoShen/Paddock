package session

import (
	"paddock/app/nui"
	"time"
)

type sessionState struct {
	rewinds         map[string]*rewindState
	topAlign        bool
	pillPhone       bool
	pillLevel       int
	pillNarrow      bool
	pillFold        int
	pillWide        map[string]float32
	pillsCut        map[string]bool
	composerTop     float32
	pillOpen        map[string]*bool
	pendingModes    map[string]pendingMode
	secretarySeenAt map[string]int
	cardSeq         int
	states          map[string]*state
	statesTrimmed   time.Time
	side            bool
	sideFile        string
}

func pageStateOf(a *nui.App) *sessionState {
	return nui.StateOf[sessionState](a, "pages.session", func() *sessionState {
		return &sessionState{
			rewinds:         map[string]*rewindState{},
			pillWide:        map[string]float32{},
			pillsCut:        map[string]bool{},
			pillOpen:        map[string]*bool{},
			pendingModes:    map[string]pendingMode{},
			secretarySeenAt: map[string]int{},
			states:          map[string]*state{},
		}
	})
}
