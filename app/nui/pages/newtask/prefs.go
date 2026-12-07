package newtask

import "paddock/app/nui"

// presetsOf is the App whose saved templates presets holds: they are
// kept between launches through its SavePref.
var presetsOf *nui.App

func persistPresets(a *nui.App) {
	if presetsOf != a {
		presetsOf = a
		var saved []preset
		if a.LoadPref("newtask.templates", &saved) {
			presets = saved
		}
	}
	a.SavePref("newtask.templates", presets)
}
