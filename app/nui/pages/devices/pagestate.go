package devices

import (
	"paddock/app/nui"
)

type deviceState struct {
	thisSwitch nodeSwitch
	hubRuns    int
}

func pageStateOf(a *nui.App) *deviceState {
	return nui.StateOf[deviceState](a, "pages.devices", nil)
}
