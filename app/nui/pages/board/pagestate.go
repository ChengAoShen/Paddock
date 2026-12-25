package board

import (
	"maps"

	"github.com/egoist/mygo/ui"

	"paddock/app/nui"
)

// state is the board's own, kept while the app runs.
type state struct {
	asideW *ui.Signal[float32]         // the right panel's width at W, dragged 300…380 (kept)
	folded *ui.Signal[bool]            // the right panel folded to its edge (the person's choice, kept)
	tlFold *ui.Signal[map[string]bool] // the timeline's folded projects ("tl:<project>") and open quiet lines (kept)

	tab     *ui.Signal[string] // "" (approvals when any wait) | "approvals" | "messages"
	drawer  *ui.Signal[bool]   // the right panel shown as a drawer
	msg     *ui.Signal[string] // the composer's text
	msgAts  *nui.Attachments   // and what it attaches
	finOpen *ui.Signal[bool]   // the Finished column unfolded
	filters *ui.Signal[bool]   // the phone's filter sheet is up
	tl      *timelineState
	// phoneRng is the phone's timeline's range (phoneRanges).
	phoneRng *ui.Signal[string]
}

// boardPrefs are what is kept between launches through the App's SavePref
// (the graph keeps its own, graph/prefs.go).
type boardPrefs struct {
	AsideW float32         `json:"aside_w,omitempty"`
	Folded bool            `json:"aside_folded,omitempty"`
	TLFold map[string]bool `json:"tl_fold,omitempty"`
}

func stateOf(a *nui.App) *state {
	return nui.StateOf(a, "pages.board", func() *state {
		kept := boardPrefs{}
		a.LoadPref("board", &kept)
		if kept.AsideW < 300 || kept.AsideW > 380 {
			kept.AsideW = nui.AsideW
		}
		if kept.TLFold == nil {
			kept.TLFold = map[string]bool{}
		}
		return &state{asideW: ui.NewSignal(kept.AsideW), folded: ui.NewSignal(kept.Folded), tlFold: ui.NewSignalFunc(kept.TLFold, maps.Equal[map[string]bool]),
			tab: ui.NewSignal(""), drawer: ui.NewSignal(false), msg: ui.NewSignal(""), msgAts: nui.NewAttachments(), finOpen: ui.NewSignal(false),
			filters: ui.NewSignal(false), tl: newTimelineState(), phoneRng: ui.NewSignal(phoneRanges[0])}
	})
}

// save keeps what lasts between launches.
func (st *state) save(a *nui.App) {
	a.SavePref("board", boardPrefs{AsideW: st.asideW.Peek(), Folded: st.folded.Peek(), TLFold: st.tlFold.Peek()})
}

func (st *state) fold(a *nui.App, on bool) {
	st.folded.Set(on)
	st.save(a)
}

// flip opens or folds a line of the timeline.
func (st *state) flip(a *nui.App, key string) {
	m := maps.Clone(st.tlFold.Peek())
	m[key] = !m[key]
	st.tlFold.Set(m)
	st.save(a)
}
