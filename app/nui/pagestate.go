package nui

// StateOf returns the page-owned state stored on a under key, creating it
// with init on first use. Page packages put mutable state here instead of
// in package-level globals so multiple App instances stay isolated and
// switching Hubs/sources (EventSource) clears stale UI state in one place.
func StateOf[T any](a *App, key string, init func() *T) *T {
	if a == nil {
		if init != nil {
			return init()
		}
		return new(T)
	}
	if a.pageStates == nil {
		a.pageStates = map[string]any{}
	}
	if cur, ok := a.pageStates[key].(*T); ok && cur != nil {
		return cur
	}
	var v *T
	if init != nil {
		v = init()
	}
	if v == nil {
		v = new(T)
	}
	a.pageStates[key] = v
	return v
}

// ResetPageStates drops all page state registered via StateOf. Called
// automatically when the backend switches sources (EventSource).
func (a *App) ResetPageStates() {
	if a == nil {
		return
	}
	for _, state := range a.pageStates {
		if resetter, ok := state.(interface{ ResetPageState() }); ok {
			resetter.ResetPageState()
		}
	}
	clear(a.pageStates)
}
