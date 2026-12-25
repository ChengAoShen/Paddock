package convfold

import "time"

// Mirror is the app's copy of a conversation the Hub folds (Serve), kept
// by the patches it sends. It reads like a Conv.
type Mirror struct {
	// Lang is the language it was folded in: a stream in another begins
	// anew.
	Lang    string
	seq     int64
	items   []Item
	dropped int
	state   State
	url     func(hash string) string
}

// NewMirror is an empty mirror in lang whose attachments load from url.
func NewMirror(lang string, url func(hash string) string) *Mirror {
	return &Mirror{Lang: lang, url: url}
}

// Apply takes a patch in.
func (m *Mirror) Apply(p Patch) {
	if p.Full {
		m.items = nil
	}
	at := make(map[string]int, len(m.items))
	for i, it := range m.items {
		at[it.ID] = i
	}
	for _, it := range p.Items {
		FillURLs(&it, m.url)
		if i, ok := at[it.ID]; ok {
			m.items[i] = it
			continue
		}
		at[it.ID] = len(m.items)
		m.items = append(m.items, it)
	}
	for _, a := range p.Appends {
		if i, ok := at[a.ID]; ok {
			m.items[i].Text += a.Text
			m.items[i].Duration = a.Duration
		}
	}
	if p.First != "" {
		if i, ok := at[p.First]; ok && i > 0 {
			m.items = append([]Item(nil), m.items[i:]...)
		}
	}
	m.dropped = p.Dropped
	if p.State != nil {
		m.state = *p.State
	}
	m.seq = p.Seq
}

// FillURLs names where a page loads an item's images (the Hub folds
// with none).
func FillURLs(it *Item, url func(hash string) string) {
	if url == nil {
		return
	}
	fill := func(list []Attachment) {
		for i := range list {
			list[i].URL = url(list[i].Hash)
		}
	}
	fill(it.Images)
	if it.Tool != nil {
		fill(it.Tool.Images)
	}
	if it.Sub != nil {
		for _, s := range it.Sub.Steps {
			if s != nil {
				fill(s.Images)
			}
		}
	}
}

// Seq is the seq of the last event the Hub folded into it.
func (m *Mirror) Seq() int64 { return m.seq }

// Busy: a turn runs, as the events tell.
func (m *Mirror) Busy() bool { return m.state.Busy }

// EndedAt is Conv.EndedAt; zero from a Hub before 0.0.29, which does not
// tell it.
func (m *Mirror) EndedAt() time.Time { return m.state.EndedAt }

// Items are its items, hidden ones included: the caller must not change
// them.
func (m *Mirror) Items() []Item { return m.items }

// Window is a copy of the items as a page shows them.
func (m *Mirror) Window() []Item {
	out := make([]Item, 0, len(m.items)+1)
	if m.dropped > 0 && len(m.items) > 0 {
		out = append(out, OlderNotice(m.dropped, m.items[0]))
	}
	for _, it := range m.items {
		if it.Kind != HiddenItem {
			out = append(out, it)
		}
	}
	return out
}

// View is what a page reads (see Conv.View).
func (m *Mirror) View() View {
	s := m.state
	return View{Seq: m.seq, Items: m.Window(), Plan: s.Plan, Files: s.Files, Commands: s.Commands, Models: s.Models,
		Options: s.Options, Modes: s.Modes, AgentMode: s.AgentMode, Queue: s.Queue, Paused: s.Paused, Steer: s.Steer, Tasks: s.Tasks,
		Goal: s.Goal, SignIn: s.SignIn, Allow: s.Allow, Busy: s.Busy}
}

// EndTurnTools ends the calls left open (Conv.EndTurnTools).
func (m *Mirror) EndTurnTools() { endTurnTools(m.items) }
