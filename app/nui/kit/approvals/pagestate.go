package approvals

import (
	"maps"
	"time"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
)

// queueState is what the queue remembers, one per App.
type queueState struct {
	// leaving are the approvals being answered, by id, so their cards leave
	// at once.
	leaving *ui.Signal[map[string]time.Time]
	// cards keep each card's own state by approval id.
	cards map[string]*cardState
	// sel is the card the keys act on.
	sel *ui.Signal[string]
	// answered are those answered on this device: one gone for another
	// reason was dealt with elsewhere.
	answered map[string]bool
}

// cardState is a card's own: its menu, the scope chosen, a reason being
// written, a question's answers.
type cardState struct {
	open    *ui.Signal[bool]   // the whole command or diff shows
	menu    *ui.Signal[string] // "" | "always" | "deny"
	scope   *ui.Signal[string]
	pattern *ui.Signal[string]
	why     *ui.Signal[string]
	ans     *ui.Signal[map[string][]string]
	text    map[string]*ui.Signal[string] // by question
}

func pageStateOf(a *nui.App) *queueState {
	return nui.StateOf(a, "kit.approvals", func() *queueState {
		return &queueState{
			leaving: ui.NewSignalFunc(map[string]time.Time{}, maps.Equal[map[string]time.Time]), cards: map[string]*cardState{},
			sel: ui.NewSignal(""), answered: map[string]bool{},
		}
	})
}

func stateOf(a *nui.App, p client.Approval) *cardState {
	cards := pageStateOf(a).cards
	st := cards[p.ID]
	if st == nil {
		st = &cardState{open: ui.NewSignal(false), menu: ui.NewSignal(""), scope: ui.NewSignal(defaultScope(p)), pattern: ui.NewSignal(""), why: ui.NewSignal(""),
			ans: ui.NewSignalFunc(map[string][]string{}, nil), text: map[string]*ui.Signal[string]{}}
		if p.Command != "" {
			st.pattern = ui.NewSignal(CommandPattern(p.Command))
		}
		for _, q := range p.Questions {
			st.text[q.ID] = ui.NewSignal("")
		}
		cards[p.ID] = st
	}
	return st
}

// flip opens the card's menu name, or closes it.
func (st *cardState) flip(name string) {
	if st.menu.Peek() == name {
		name = ""
	}
	st.menu.Set(name)
}

// words are what is written for each question, followed.
func (st *cardState) words() map[string]string {
	out := map[string]string{}
	for id, t := range st.text {
		out[id] = t.Get()
	}
	return out
}

func init() { nui.OnWorkspace(forgetLeft) }

// forgetLeft drops the answers, and the cards, the workspace no longer
// lists.
func forgetLeft(a *nui.App, w *client.Workspace) {
	st := pageStateOf(a)
	live := map[string]bool{}
	for _, ap := range w.Approvals {
		live[ap.ID] = true
	}
	for _, ap := range w.Routed { // answered by the person stepping in
		live[ap.ID] = true
	}
	left := maps.Clone(st.leaving.Peek())
	maps.DeleteFunc(left, func(id string, _ time.Time) bool { return !live[id] })
	st.leaving.Set(left)
	maps.DeleteFunc(st.cards, func(id string, _ *cardState) bool { return !live[id] })
}
