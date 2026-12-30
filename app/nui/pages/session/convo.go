package session

import (
	"context"
	"reflect"
	"slices"
	"time"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
)

// convKind is what a conversation is, for what its page has: a sub-agent's
// is read-only, the secretary's and the advisor's have none of a worktree's
// tools, a handed-off one is history, a side question's is a panel's.
type convKind int

const (
	kindAgent convKind = iota
	kindSub
	kindSecretary
	kindAdvisor
	kindHistory
	kindSide
)

func kindOf(a client.Agent) convKind {
	switch {
	case a.Role == client.RoleSubagent:
		return kindSub
	case isSecretary(a):
		return kindSecretary
	case isAdvisor(a):
		return kindAdvisor
	case nui.IsHistory(a):
		return kindHistory
	}
	return kindAgent
}

// convo is one conversation on screen: what its parts read, followed, and
// act on. It is made once as the conversation shows, and made anew only
// when its kind or this device's rights change.
type convo struct {
	p    *nui.Page
	app  *nui.App
	st   *state
	id   string
	kind convKind
	full bool // this device may change things
	// focused: it has the page's keys and names the window; alone: it is
	// the only column.
	focused, alone func() bool

	d    func() *client.SessionDetail // its detail, never nil
	w    func() *client.Workspace     // the workspace, nil until read
	ag   *ui.Memo[client.Agent]
	home func() string // the home folder of the machine it runs on

	splits   *nui.Loaded[*client.SplitState]
	bits     *ui.Memo[wsBits]
	tl       *ui.Memo[*timeline]
	list     *ui.ListElement[row, string]
	worktree *nui.Loaded[client.WorktreeState]
	side     *nui.Loaded[*client.SideThread] // the side question's thread; nil where there is none to ask
	// cards are the approvals whose card is in view (dock.go: the line
	// over the composer says the others).
	cards *ui.Signal[map[string]bool]
	// box is the conversation's panel, narrow a header too narrow for its
	// buttons.
	narrow *ui.Memo[bool]
	runs   func() elsewhere
	// pinned is the approval a phone shows over its composer, showNeed shows
	// one on its sheet (phoneDock).
	pinned   *ui.Signal[string]
	showNeed func(id string)

	// bgOpen is the background tasks' panel (background.go). It is this
	// view's, not the page state's: a page left stays made under the one
	// that replaced it, and its panel, whose button no longer shows, would
	// close the other's as it opens.
	bgOpen *ui.Signal[bool]
	// modelOpen is the model menu's, this view's own for the same reason.
	modelOpen *ui.Signal[bool]
}

// wsBits is what the rows show of the workspace: compared deeply, so that
// a workspace read anew with nothing new for this conversation changes
// nothing here.
type wsBits struct {
	Forks   map[string]bool // items a conversation was forked at
	Handed  []from
	Waiting map[string]bool // approvals waiting (the person's, an agent's)
	Cards   []client.SecretaryAction
	Plans   []planItem
}

// planItem is a plan the Secretary Bot proposes and its item in the
// approval queue.
type planItem struct {
	ID   string
	Plan client.PlanProposal
}

func bitsOf(w *client.Workspace, a client.Agent) wsBits {
	var b wsBits
	if w == nil {
		return b
	}
	b.Forks, b.Waiting = map[string]bool{}, map[string]bool{}
	for _, x := range w.Agents {
		if x.OriginItem != "" {
			b.Forks[x.OriginItem] = true
		}
	}
	for _, l := range [][]client.Approval{w.Approvals, w.Routed} {
		for _, ap := range l {
			b.Waiting[ap.ID] = true
		}
	}
	b.Handed = handedFrom(a, w)
	if isSecretary(a) && w.Secretary != nil && w.Secretary.Session == a.ID {
		b.Cards = w.Secretary.Actions
		// The plans the Secretary Bot proposed wait at the end of its chat
		// until the person confirms or cancels them: the queue's items
		// (client.ProposalItems), as everywhere.
		for _, x := range client.ProposalItems(w) {
			if pr := x.Proposal; pr.Plan != nil && pr.ProposedBy != client.ProposedByPersonQuick {
				b.Plans = append(b.Plans, planItem{x.ID, *pr.Plan})
			}
		}
	}
	return b
}

// newConvo reads conversation id of page p; det has a value.
func newConvo(p *nui.Page, id string, det *nui.Loaded[*client.SessionDetail], kind convKind, full bool, focused, alone func() bool) *convo {
	st := stateOf(p.App, id)
	st.shown++
	ui.OnCleanup(func() { st.shown--; st.usedAt = time.Now() })
	last := ui.Untrack(det.Value)
	d := ui.NewMemoFunc(func() *client.SessionDetail {
		if v := det.Value(); v != nil {
			last = v
		}
		return without(last, st.undone.Get())
	}, func(a, b *client.SessionDetail) bool { return a == b })
	cv := &convo{p: p, app: p.App, st: st, bgOpen: ui.NewSignal(false), modelOpen: ui.NewSignal(false), id: id, kind: kind, full: full, focused: focused, alone: alone,
		d: d.Get, w: p.Workspace, cards: ui.NewSignalFunc(map[string]bool{}, nil).OwnedWrite(), pinned: ui.NewSignal("").OwnedWrite()}
	cv.ag = ui.NewMemoFunc(func() client.Agent { return cv.d().Agent }, func(a, b client.Agent) bool { return reflect.DeepEqual(a, b) })
	first := last.Agent
	cv.home = nui.MachineHome(p, first.Device, first.Dir)
	cv.splits = splitState(p, id)
	cv.bits = nui.PickList(p, func(w *client.Workspace) wsBits { return bitsOf(w, cv.ag.Get()) })
	cv.tl = ui.NewMemoFunc(cv.readTimeline, nil)
	runs := nui.Pick(p, func(w *client.Workspace) elsewhere { return whereRuns(p, w, cv.ag.Get()) })
	cv.runs = runs.Get
	cv.worktree = cv.loadWorktree()
	if !cv.bare() && kind != kindSub {
		cv.side = cv.loadSide()
	}
	cv.followSent()
	ui.Watch(cv.working, func(on, _ bool) {
		if !on {
			st.stopping.Set(false)
		}
	})
	c := ui.Current()
	st.links = func(url string) bool { cv.followLink(c, url); return true }
	return cv
}

// without is d with none of the items gone.
func without(d *client.SessionDetail, gone map[string]bool) *client.SessionDetail {
	if d == nil || !slices.ContainsFunc(d.Items, func(it client.Item) bool { return gone[it.ID] }) {
		return d
	}
	v := *d
	v.Items = slices.DeleteFunc(slices.Clone(d.Items), func(it client.Item) bool { return gone[it.ID] })
	return &v
}

// filesHere says, followed, whether the conversation's files are on this
// machine: a path its text names can be shown in Finder (filelinks.go).
func (cv *convo) filesHere() bool { return nui.FilesHere(cv.app, cv.w(), cv.ag.Get().Device) }

// dir is the session's directory: paths under it show without it.
func (cv *convo) dir() string { return cv.ag.Get().Dir }

// bare: the conversation has none of a worktree's tools (changes, split,
// terminal, tree): the secretary's and the advisor's.
func (cv *convo) bare() bool { return cv.kind == kindSecretary || cv.kind == kindAdvisor }

// reads makes a memo of what a part shows of the detail.
func reads[T comparable](cv *convo, fn func(d *client.SessionDetail) T) *ui.Memo[T] {
	return ui.NewMemo(func() T { return fn(cv.d()) })
}

// readsList is reads for what == cannot compare.
func readsList[T any](cv *convo, fn func(d *client.SessionDetail) T) *ui.Memo[T] {
	return ui.NewMemoFunc(func() T { return fn(cv.d()) }, func(a, b T) bool { return reflect.DeepEqual(a, b) })
}

// working says, followed, whether a turn runs.
func (cv *convo) working() bool { return turnRuns(cv.d()) }

// stopped: a message brings its program back first.
func (cv *convo) stopped() bool {
	st := cv.d().Agent.Status
	return st == client.StatusStopped || st == "exited"
}

// do acts on the session and has it read again.
func (cv *convo) do(fn func(ctx context.Context, s client.Source) error) {
	cv.app.Do(fn, cv.reload)
}

func (cv *convo) reload() { cv.app.Reload("session:" + cv.id) }

// ask is doing something with the source's session operations.
func (cv *convo) session(fn func(ctx context.Context, s client.SessionAPI) error) {
	cv.do(func(ctx context.Context, src client.Source) error {
		s, ok := src.(client.SessionAPI)
		if !ok {
			return client.ErrUnsupported
		}
		return fn(ctx, s)
	})
}

// stopWait is how long Stop waits for the turn to end before it can be
// pressed again (the agent may have gone on to a steered message).
const stopWait = 8 * time.Second

// stopTurn stops the turn that runs, and says so until it ends: a program
// takes a moment to stop.
func (cv *convo) stopTurn() {
	stopping := cv.st.stopping
	if stopping.Peek() {
		return
	}
	stopping.Set(true)
	again := func() { stopping.Set(false) }
	cv.app.DoErr(func(ctx context.Context, s client.Source) error { return s.Control(ctx, cv.id, "cancel") }, func(err error) {
		if err != nil {
			again()
		}
		cv.reload()
	})
	time.AfterFunc(stopWait, func() { cv.app.Update(again) })
}

// control stops, cancels or resumes the session.
func (cv *convo) control(action string) {
	cv.do(func(ctx context.Context, s client.Source) error { return s.Control(ctx, cv.id, action) })
}
