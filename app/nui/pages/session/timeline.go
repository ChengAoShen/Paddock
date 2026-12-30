package session

import (
	"reflect"
	"slices"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
)

// rowKind is what a row of the conversation's list shows.
type rowKind int

const (
	rowOlder    rowKind = iota // "Load earlier messages"
	rowItem                    // an item, what split off after it, the branches there
	rowRest                    // splits anchored to none of the items shown
	rowSecRun                  // a run of the Secretary Bot's own calls, one quiet line (secrun.go)
	rowSignIn                  // held for the Claude sign-in, with the ways on (account.go)
	rowStepRun                 // a run of finished steps, one quiet line (toolrun.go)
	rowAllow                   // waiting for allowance, with Stop waiting (allowance.go)
	rowSent                    // the person's message on its way, or not sent (send.go)
	rowHanded                  // "Handed over from X ›", the conversation before this one (handoff.go)
	rowTurn                    // a finished turn's line, "Worked for 4 min ›" (turns.go)
	rowImageRun                // consecutive tools with image results
	rowFiles                   // the files a finished turn changed, under its answer (turnfiles.go)
	rowThinking                // the agent works and nothing of it shows yet (thinking.go)
	rowPlanProp                // a plan the Secretary Bot proposes, 确认 / 取消 (secretary_plan_card.go)
)

// row is a row of the list: what it is and whose. What it says it reads
// itself (convo.item, timeline.runs …), so that a reply growing or a step
// ending changes its own row and never the list.
type row struct {
	kind rowKind
	key  string
	id   string // its item, or the plan's
	// imageDetail: a call of an open run of images, its pictures shown in
	// the run's gallery.
	imageDetail bool
}

// timeline is one reading of a conversation: its rows, and what they show.
type timeline struct {
	// all are the items as they came (older pages, the viewer's images);
	// items those without the answered approvals, which are marks on their
	// calls' rows (approvalmarks.go).
	all, items []client.Item
	at         map[string]int // items by id
	marks      map[string]apMark
	rows       []row
	turns      map[string]*turn          // by row key
	runs       map[string][]*client.Item // by row key
	files      map[string]span           // by row key: the turn whose files changed
	inside     map[string][]string       // the folds an item is in, by its id: what opens to show it
	cards      map[string][]client.SecretaryAction
	anchors    map[string]bool // the splits' anchors among the items shown
	older      bool            // there are older items to read
	// latest is the latest finished reply, whose actions always show;
	// writing the reply being written now.
	latest, writing string
}

// span is a range of items.
type span struct{ from, to int }

// timelineIn is what a timeline is made of.
type timelineIn struct {
	d       *client.SessionDetail
	earlier []client.Item
	history bool // the source has older items
	noMore  bool
	splits  *client.SplitState
	bits    wsBits
	kind    convKind
	turns   bool // finished turns fold
	phone   bool
	sent    *sentMsg
	open    func(key string) bool
}

func (cv *convo) readTimeline() *timeline {
	_, history := cv.app.Backend().Source().(client.HistoryOps)
	return newTimeline(timelineIn{d: cv.d(), earlier: cv.earlier(), history: history, noMore: cv.st.noMore.Get(),
		splits: cv.splits.Value(), bits: cv.bits.Get(), kind: cv.kind, turns: !cv.app.Settings().TurnsOpen, phone: cv.p.Phone,
		sent: cv.st.comp.sent.Get(), open: cv.st.open.Has})
}

// earlier are the older items read, without those taken back since.
func (cv *convo) earlier() []client.Item {
	items, gone := cv.st.earlier.Get(), cv.st.undone.Get()
	if len(gone) == 0 || len(items) == 0 {
		return items
	}
	return slices.DeleteFunc(slices.Clone(items), func(it client.Item) bool { return gone[it.ID] })
}

// newTimeline lays the conversation out in rows. It runs at every change of
// the conversation, over all its items, so it keeps to what is cheap: what
// a row says is worked out by the row.
func newTimeline(in timelineIn) *timeline {
	d := in.d
	hasOlder := in.history && len(d.Items) > 0 && d.Items[0].ID == client.OlderItemID
	shown := d.Items
	if hasOlder {
		shown = shown[1:]
	}
	t := &timeline{older: hasOlder && !in.noMore, all: shown, turns: map[string]*turn{}, runs: map[string][]*client.Item{}, files: map[string]span{}, inside: map[string][]string{}}
	if len(in.earlier) > 0 {
		t.all = append(append(make([]client.Item, 0, len(in.earlier)+len(shown)), in.earlier...), shown...)
	}
	anchored := anchoredItems(in.splits, in.bits.Forks)
	t.items, t.marks = approvalMarks(t.all, anchored)
	items := t.items
	t.at = make(map[string]int, len(items))
	for i := range items {
		t.at[items[i].ID] = i
	}
	if in.kind == kindSide {
		for i := range items {
			t.rows = append(t.rows, row{kind: rowItem, id: items[i].ID, key: items[i].ID})
		}
		if d.Busy {
			t.rows = append(t.rows, row{kind: rowThinking, key: "\x00thinking"})
		}
		t.replies(d.Busy)
		return t
	}
	sec := in.kind == kindSecretary
	if sec {
		t.cards = secretaryCardsByReply(t.all, in.bits.Cards)
	}
	t.anchors = t.anchorsShown(in.splits)
	add := func(r row) { t.rows = append(t.rows, r) }

	for _, h := range in.bits.Handed {
		add(row{kind: rowHanded, key: "\x00from" + h.ID, id: h.ID})
	}
	if t.older {
		add(row{kind: rowOlder, key: "\x00older"})
	}
	var heads map[int]*turn
	var hidden hiddenSet
	if !sec && in.kind != kindSub && in.turns { // a sub-agent's is opened to read its work
		heads, hidden = turnsOf(items, in.open, in.bits.Waiting, d.Busy)
	}
	var files map[int]span
	if !sec {
		files = turnFiles(items, d.Busy)
	}
	in1 := func(key string, i int) {
		id := items[i].ID
		t.inside[id] = append(t.inside[id], key)
	}
	for _, h := range heads {
		for i := h.head + 1; i < h.end; i++ {
			if h.folds(i) {
				in1(h.key, i)
			}
		}
	}
	t.rows = slices.Grow(t.rows, len(items)/4+16)
	for i := 0; i < len(items); i++ {
		if h := heads[i]; h != nil {
			t.turns[h.key] = h
		}
		if hidden.has(i) {
			continue
		}
		it := &items[i]
		if h := heads[i]; h != nil {
			add(row{kind: rowItem, id: it.ID, key: it.ID})
			add(row{kind: rowTurn, key: h.key})
			continue
		}
		if end := imageRunEnd(items, i, anchored, hidden); end > i+1 {
			key := it.ID + "\x00images"
			t.run(key, i, end, in1)
			add(row{kind: rowImageRun, key: key})
			if in.open(key) {
				for j := i; j < end; j++ {
					add(row{kind: rowItem, id: items[j].ID, key: items[j].ID, imageDetail: true})
				}
			}
			i = end - 1
			continue
		}
		if !sec && runMember(items, i, anchored, d.Busy) {
			if end, ok := stepRunAt(items, i, anchored, d.Busy); ok {
				key := it.ID + "\x00steps"
				t.run(key, i, end, in1)
				add(row{kind: rowStepRun, key: key})
				if in.open(key) {
					for j := i; j < end; j++ {
						add(row{kind: rowItem, id: items[j].ID, key: items[j].ID})
					}
				}
				i = end - 1
				continue
			}
		}
		if sec && quietTool(it) {
			end := i
			for end < len(items) && quietTool(&items[end]) {
				end++
			}
			key := it.ID + "\x00run"
			t.run(key, i, end, in1)
			add(row{kind: rowSecRun, key: key})
			i = end - 1
			continue
		}
		add(row{kind: rowItem, id: it.ID, key: it.ID})
		if sp, ok := files[i]; ok {
			key := it.ID + "\x00files"
			t.files[key] = sp
			add(row{kind: rowFiles, key: key})
		}
	}
	if in.splits != nil && len(items) > 0 && hasRest(in.splits, t.anchors) {
		add(row{kind: rowRest, key: "\x00rest"})
	}
	if in.sent != nil && !in.sent.inTray() && !in.sent.arrived(d) {
		add(row{kind: rowSent, key: "\x00sent"})
	}
	// The working state shows once (SPEC §4): on a desktop in the
	// composer's row in words ("Working for 2 min 52 s"), so the list has
	// no thinking line; a phone's composer has only the dot for it.
	if in.phone && thinkingNow(d, in.sent) {
		add(row{kind: rowThinking, key: "\x00thinking"})
	}
	if d.Allowance != nil { // its card says until when, and Stop waiting
		add(row{kind: rowAllow, key: "\x00allowance"})
	}
	if d.SignIn != nil && d.SignIn.Held { // held for the sign-in: its card says why and how on
		add(row{kind: rowSignIn, key: "\x00signin"})
	}
	for _, pl := range in.bits.Plans {
		add(row{kind: rowPlanProp, key: "\x00plan:" + pl.ID, id: pl.ID})
	}
	t.replies(d.Busy)
	return t
}

// run notes the items of a run, and that they are in its fold.
func (t *timeline) run(key string, from, to int, in func(key string, i int)) {
	l := make([]*client.Item, 0, to-from)
	for i := from; i < to; i++ {
		l = append(l, &t.items[i])
		in(key, i)
	}
	t.runs[key] = l
}

// replies finds the latest finished reply, whose actions show always (the
// others' on hover), and the one being written. A turn running has not
// finished its reply.
func (t *timeline) replies(busy bool) {
	running := busy
	for i := len(t.items) - 1; i >= 0; i-- {
		it := &t.items[i]
		if busy && i == len(t.items)-1 && it.Kind == "agent" {
			t.writing = it.ID
		}
		if running && it.Kind == "user" && !it.Steered {
			running = false // before the turn running
		} else if !running && it.Kind == "agent" {
			t.latest = it.ID
			return
		}
	}
}

// anchorsShown are which of the splits' anchors are among the items.
func (t *timeline) anchorsShown(ss *client.SplitState) map[string]bool {
	m := map[string]bool{}
	if ss == nil {
		return m
	}
	note := func(id string) {
		if id != "" {
			_, m[id] = t.at[id]
		}
	}
	for _, o := range ss.Outs {
		note(o.Anchor)
	}
	if ss.Hint != nil {
		note(ss.Hint.Anchor)
	}
	return m
}

// item is item id of the conversation, followed: the same pointer until
// what it holds changes; as it last was once it is gone.
func (cv *convo) item(id string) *ui.Memo[*client.Item] {
	last := &client.Item{ID: id}
	return ui.NewMemoFunc(func() *client.Item {
		t := cv.tl.Get()
		if i, ok := t.at[id]; ok {
			last = &t.items[i]
		}
		return last
	}, func(a, b *client.Item) bool { return a == b || reflect.DeepEqual(a, b) })
}

// runOf is the items of the run of row key, followed.
func (cv *convo) runOf(key string) *ui.Memo[[]*client.Item] {
	var last []*client.Item
	return ui.NewMemoFunc(func() []*client.Item {
		if l, ok := cv.tl.Get().runs[key]; ok {
			last = l
		}
		return last
	}, func(a, b []*client.Item) bool { return reflect.DeepEqual(a, b) })
}
