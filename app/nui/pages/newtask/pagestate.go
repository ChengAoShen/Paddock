package newtask

import (
	"paddock/app/nui"
)

type presetState struct {
	presets []preset
	loaded  bool
}

func pageStateOf(a *nui.App) *presetState {
	return nui.StateOf[presetState](a, "pages.newtask", nil)
}
