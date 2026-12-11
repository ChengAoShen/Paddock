package rules

import (
	"paddock/app/client"
	"paddock/app/nui"
)

type ruleState struct {
	lastEditor *editor
	pending    *client.AutoRule
}

func pageStateOf(a *nui.App) *ruleState {
	return nui.StateOf[ruleState](a, "pages.rules", nil)
}
