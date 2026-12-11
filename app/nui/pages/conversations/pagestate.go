package conversations

import (
	"github.com/egoist/mygo/ui"
	"paddock/app/nui"
)

type conversationState struct {
	phoneFilters bool
	saved        filters
	imported     []string
	list         ui.ListState
	listW        float32
	imp          importState
	inboxAll     bool
}

func (s *conversationState) ResetPageState() {
	if s.imp.cancel != nil {
		s.imp.cancel()
	}
}

func pageStateOf(a *nui.App) *conversationState {
	return nui.StateOf[conversationState](a, "pages.conversations", nil)
}
