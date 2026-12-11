package addagent

import (
	"paddock/app/nui"
)

type addAgentState struct {
	cur sheet
}

func pageStateOf(a *nui.App) *addAgentState {
	return nui.StateOf[addAgentState](a, "pages.addagent", nil)
}
