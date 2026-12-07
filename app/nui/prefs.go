package nui

import (
	"encoding/json"
	"sync"
)

// Small preferences of the views kept between launches (the web kept
// them in localStorage): the sidebar's rail and folds, the board's
// panel width, the timeline's folds, the graph's layout, the start
// page's templates. They share the one blob of UIState, a JSON object by
// key; without UIState (the browser build, tests) they last as long as
// the App.

type prefStore struct {
	loaded bool
	m      map[string]json.RawMessage
	mu     sync.Mutex // orders the saves made off the main thread
	seq    int
}

func (a *App) loadPrefs() {
	p := &a.prefs
	if p.loaded {
		return
	}
	p.loaded = true
	p.m = map[string]json.RawMessage{}
	if st, ok := a.b.(UIState); ok {
		if b := st.LoadUIState(); len(b) > 0 {
			_ = json.Unmarshal(b, &p.m)
		}
	}
}

// LoadPref reads the preference key into v; false when there is none (v
// is left as it was). Call it on the main thread.
func (a *App) LoadPref(key string, v any) bool {
	a.loadPrefs()
	raw, ok := a.prefs.m[key]
	return ok && json.Unmarshal(raw, v) == nil
}

// SavePref keeps v as the preference key, writing the blob when it
// changed; cheap to call every frame with a small value. Call it on the
// main thread.
func (a *App) SavePref(key string, v any) {
	a.loadPrefs()
	b, err := json.Marshal(v)
	if err != nil || string(b) == string(a.prefs.m[key]) {
		return
	}
	a.prefs.m[key] = b
	st, ok := a.b.(UIState)
	if !ok {
		return
	}
	all, _ := json.Marshal(a.prefs.m)
	if a.opts.Sync {
		_ = st.SaveUIState(all)
		return
	}
	p := &a.prefs
	p.mu.Lock()
	p.seq++
	seq := p.seq
	p.mu.Unlock()
	go func() {
		p.mu.Lock()
		defer p.mu.Unlock()
		if seq == p.seq { // a later save has the newer blob
			_ = st.SaveUIState(all)
		}
	}()
}
