package session

import (
	"slices"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"

	"paddock/app/client"
	"paddock/app/nui"
	"paddock/app/nui/kit"
)

// sessionState is what the conversations of an App share.
type sessionState struct {
	panels *panels
	// pending are the modes chosen that the Hub has not confirmed yet, by
	// session (pills.go).
	pending *ui.Signal[map[string]pendingMode]
	// secretarySeenAt is how many items the secretary had said when the Hub
	// was last told the person saw them, by session.
	secretarySeenAt map[string]int
	states          map[string]*state
	statesTrimmed   time.Time
}

func pageStateOf(a *nui.App) *sessionState {
	return nui.StateOf(a, "pages.session", func() *sessionState {
		return &sessionState{
			panels:          newPanels(),
			pending:         ui.NewSignalFunc(map[string]pendingMode{}, nil),
			secretarySeenAt: map[string]int{},
			states:          map[string]*state{},
		}
	})
}

// state is one session's page state. It outlives the page (by session id),
// so a draft and the folds opened survive going elsewhere and coming back.
// What changes is in signals; what derives from them belongs to the view
// (convo).
type state struct {
	id string
	// colID is the column a sub-agent's conversation shows in when that is
	// not its own id (a column opened before 0.0.22: subview.go).
	colID string

	// open are the folds opened: tool calls, thoughts, sub-agents, finished
	// turns, runs of steps and Paddock's own notes, by item or row key.
	open *ui.Set[string]
	// place is where the list was as its page was left: the row at its top,
	// "" at the end.
	place string

	// earlier are the items read from the Hub beyond the in-memory window,
	// oldest first; noMore: there are none before them.
	earlier      *ui.Signal[[]client.Item]
	noMore       *ui.Signal[bool]
	loadingOlder *ui.Signal[bool]

	changesOpen *ui.Signal[bool] // a phone's sheet of the changes
	planOpen    *ui.Signal[bool] // the plan's list, open under its line (dock.go); a phone's sheet
	btwOpen     *ui.Signal[bool] // the side question's panel (panels.go)
	bgOpen      *ui.Signal[bool] // the background tasks' panel (background.go)
	renaming    *ui.Signal[bool]

	comp *composer
	find *findState
	chg  *changesState
	btw  *btwState

	// seek is an item to show: its folds open and the list goes to it
	// (convo.show). approvalLink is the last ?approval= followed.
	seek *ui.Signal[string]
	// undone are the items taken back here (rewindTo): they go at once, and
	// stay gone with a Hub that does not take them away itself (before
	// 0.0.31). stopping: Stop was pressed and the turn has not ended yet.
	undone       *ui.Signal[map[string]bool]
	stopping     *ui.Signal[bool]
	approvalLink string
	// approval is the approval shown on a sheet over this conversation (a
	// teammate's, or one whose card is not among the items), by its id.
	approval *ui.Signal[string]
	// outcomes are the secretary's cards answered here, by card.
	outcomes *ui.Signal[map[string]string]

	viewer *kit.Viewer // the image viewer (viewer.go)

	// md and mdSoft are the Markdown of replies, and of thoughts and plans;
	// links is what a click on a link does now (the view's).
	md, mdSoft *markdown.Options
	phone      bool // the text is a phone's size
	links      func(url string) bool

	shown  int       // the views showing it
	usedAt time.Time // when the state was last asked for (trimStates)
}

func newState(id string, phone bool) *state {
	st := &state{id: id, phone: phone, open: ui.NewSet[string](), earlier: ui.NewSignalFunc([]client.Item(nil), nil),
		noMore: ui.NewSignal(false), loadingOlder: ui.NewSignal(false),
		changesOpen: ui.NewSignal(false), planOpen: ui.NewSignal(false), btwOpen: ui.NewSignal(false), bgOpen: ui.NewSignal(false), renaming: ui.NewSignal(false),
		comp: newComposer(), find: newFind(), chg: newChanges(), btw: newBtw(),
		seek: ui.NewSignal(""), undone: ui.NewSignalFunc(map[string]bool{}, nil), stopping: ui.NewSignal(false), approval: ui.NewSignal(""), outcomes: ui.NewSignalFunc(map[string]string{}, nil), viewer: kit.NewViewer()}
	st.markdown()
	return st
}

// markdown makes the options the state's Markdown shows with.
func (st *state) markdown() {
	k := nui.Tok()
	fs, soft := float32(nui.FS), float32(nui.FSSm)
	if st.phone {
		fs, soft = 16, 14
	}
	link := func(url string) bool { return st.links != nil && st.links(url) }
	st.md = &markdown.Options{ShareSelection: true, OnLink: link, Theme: &markdown.Theme{FontSize: fs, CodeFont: nui.Mono, LineHeight: 1.6, Text: k.Text, Muted: k.Text3,
		Link: k.AccentInk, Code: k.Text, CodeBackground: k.Well, BlockSpacing: 0.6, ListIndent: mdListIndent}}
	// Thoughts and plans read as the reply does, smaller and softer.
	st.mdSoft = &markdown.Options{ShareSelection: true, OnLink: link, Theme: &markdown.Theme{FontSize: soft, CodeFont: nui.Mono, LineHeight: 1.55, Text: k.Text2, Muted: k.Text3,
		Link: k.AccentInk, Code: k.Text2, CodeBackground: k.Well, BlockSpacing: 0.5, ListIndent: mdListIndent}}
	nui.SidewaysCode(st.md)
	nui.SidewaysCode(st.mdSoft)
}

// stateOf is a session's page state.
func stateOf(a *nui.App, id string) *state {
	now := time.Now()
	ps := pageStateOf(a)
	st := ps.states[id]
	if st == nil {
		st = newState(id, a.Platform().Phone)
		ps.states[id] = st
		ps.statesTrimmed = time.Time{} // one more: trim now
	}
	st.usedAt = now
	trimStates(a, now)
	return st
}

// States outlive their pages for the draft and the folds opened, but what
// they cache for drawing (the Markdown views' images and layouts, the
// older messages read from the Hub) was kept for every conversation ever
// opened, for the life of the process. A state lets that go once it has
// not shown for stateIdle, or once stateKeep others showed after it (a
// person going through many conversations in a few minutes held 1.5–3 MB
// for each); it is made again when the conversation shows. One on screen
// (shown, its views counted) is never let go.
const (
	stateIdle  = 10 * time.Minute
	stateKeep  = 4
	stateShown = 5 * time.Second
)

func trimStates(a *nui.App, now time.Time) {
	ps := pageStateOf(a)
	if now.Sub(ps.statesTrimmed) < time.Minute {
		return
	}
	ps.statesTrimmed = now
	byUse := make([]*state, 0, len(ps.states))
	for _, st := range ps.states {
		byUse = append(byUse, st)
	}
	slices.SortFunc(byUse, func(x, y *state) int { return y.usedAt.Compare(x.usedAt) })
	for i, st := range byUse {
		idle := now.Sub(st.usedAt)
		if st.shown > 0 || st.loadingOlder.Peek() {
			continue // on screen, or older items on the way join what it holds
		}
		if idle >= stateIdle || (i >= stateKeep && idle >= stateShown) {
			st.trim()
		}
	}
}

// trim lets go what a state caches for drawing, keeping what the person
// made (the draft, the folds opened, where the list was).
func (st *state) trim() {
	st.markdown()
	st.earlier.Set(nil)
	st.noMore.Set(false)
	st.btw.items = nil
}
