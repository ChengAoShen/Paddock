package approvals

import (
	"cmp"
	"net/url"
	"reflect"
	"slices"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
	"paddock/app/nui/kit"
)

// What needs the person, on a phone (SPEC §9): a row each, and a sheet from
// the bottom that shows one at a time, to answer there or to go to.

// SortedNeeds are the items, the risky ones first, then the oldest.
func SortedNeeds(w *client.Workspace) []client.AttentionItem {
	if w == nil {
		return nil
	}
	out := client.NeedsYouItems(w.Attention)
	slices.SortStableFunc(out, func(a, b client.AttentionItem) int {
		if a.HighRisk != b.HighRisk {
			if a.HighRisk {
				return -1
			}
			return 1
		}
		return a.Created.Compare(b.Created)
	})
	return out
}

// NeedText is what an item is about, in a line.
func NeedText(it client.AttentionItem) string {
	if it.Kind == client.AttentionApproval {
		return cmp.Or(it.Title, it.Detail)
	}
	return cmp.Or(it.Detail, it.Title)
}

// NeedRow is an item's row; open shows it on the sheet.
func NeedRow(p *nui.Page, it client.AttentionItem, open func(id string)) {
	who := nui.Pick(p, func(w *client.Workspace) asker { return askerOf(w, it.SessionID, it.TaskID, it.Agent) })
	kit.PhoneRow(NeedText(it)).Style(s.MinHeight(60)).OnClick(func() { open(it.ID) }).Children(func() {
		ui.DynamicOn(who.Get, asker.mark)
		kit.PhoneTwo(func() {
			ui.Row().Style(s.Gap(6), s.Align(s.Center), s.MinWidth(0)).Children(func() {
				kit.PhoneHead(NeedText(it))
				if it.HighRisk {
					nui.Pill(nui.T("Dangerous"), nui.ToneError).Style(s.NoShrink(true))
				}
			})
			kit.PhoneLine(func() string { return who.Get().line })
		})
		kit.PhoneMore()
	})
}

// Needs is what needs the person, as a phone shows it: a sheet over the
// page that made it, on one item. The item stays the one it was opened on:
// answered, here or anywhere, the sheet says so, and only Next brings
// another, so that a tap meant for one never answers the one after it.
type Needs struct {
	p    *nui.Page
	list *ui.Memo[[]client.AttentionItem]
	open *ui.Signal[bool]
	at   *ui.Signal[string]
	last int    // where the item was in the list
	ap   string // its approval, once seen
}

// NewNeeds makes the sheet for the items keep keeps (nil: all).
func NewNeeds(p *nui.Page, keep func(w *client.Workspace, it client.AttentionItem) bool) *Needs {
	n := &Needs{p: p, open: ui.NewSignal(false), at: ui.NewSignal("")}
	n.list = nui.PickList(p, func(w *client.Workspace) []client.AttentionItem {
		return slices.DeleteFunc(SortedNeeds(w), func(it client.AttentionItem) bool { return keep != nil && !keep(w, it) })
	})
	n.sheet()
	return n
}

// List are the items, in order, followed.
func (n *Needs) List() []client.AttentionItem { return n.list.Get() }

// Open shows item id.
func (n *Needs) Open(id string) {
	n.ap = ""
	n.at.Set(id)
	n.last = max(0, n.index(n.list.Peek()))
	n.open.Set(true)
}

// OpenApproval shows the item approval id waits as, if it does.
func (n *Needs) OpenApproval(id string) {
	for _, it := range n.list.Peek() {
		if it.ApprovalID == id {
			n.Open(it.ID)
			return
		}
	}
}

func (n *Needs) index(l []client.AttentionItem) int {
	id := n.at.Get()
	return slices.IndexFunc(l, func(it client.AttentionItem) bool { return it.ID == id })
}

// next is the item after this one, round to the first; the one now in its
// place when it is gone.
func (n *Needs) next() {
	l := n.list.Peek()
	if len(l) == 0 {
		return
	}
	i := ui.Untrack(func() int { return n.index(l) })
	if i >= 0 {
		i++
	} else {
		i = n.last
	}
	n.last = i % len(l)
	n.ap = ""
	n.at.Set(l[n.last].ID)
}

// stage is what the sheet shows of its item.
type stage struct {
	id   string
	it   client.AttentionItem
	ap   client.Approval
	how  string // "" it is not in the list; else one of these
	mine bool   // gone: it was answered on this phone
}

const (
	needCard      = "card"      // an approval or a question, answered here
	needAnswering = "answering" // its answer is on the way
	needGo        = "go"        // anything else: dealt with where it is
)

func (n *Needs) sheet() {
	p, k := n.p, nui.Tok()
	now := nui.PickList(p, func(w *client.Workspace) stage {
		l := n.list.Get()
		i := n.index(l)
		if i < 0 {
			return stage{id: n.at.Get(), mine: pageStateOf(p.App).answered[n.ap]}
		}
		n.ap = l[i].ApprovalID
		st := stage{id: l[i].ID, it: l[i], how: needGo}
		for _, ap := range w.Approvals {
			if ap.ID != st.it.ApprovalID || ap.ID == "" {
				continue
			}
			st.ap, st.how = ap, needCard
			if Leaving(p.App, ap.ID) {
				st.how = needAnswering
			}
		}
		return st
	})
	// Its place, for Next once it is gone.
	ui.Watch(func() int { return n.index(n.list.Get()) }, func(i, _ int) {
		if i >= 0 {
			n.last = i
		}
	})
	// The card gives way to a shorter one as it is answered: the second tap
	// of two, now beside the sheet, does not close it.
	c := ui.Current()
	var changed time.Time
	ui.Watch(func() string { return now.Get().how }, func(string, string) { changed = c.Now() })
	settling := nui.Busy(func() bool { return !changed.IsZero() && c.Now().Sub(changed) < settle })
	nui.GuardDialog(n.open, func(backdrop, panel ui.Element, done func()) {
		panel.Label(nui.T("Needs you"))
		nui.PhoneSheet(backdrop, panel)
		nui.SheetHandle()
		ui.Row().Style(s.Padding(4, 7, 0, 18), s.Gap(8), s.Align(s.Center), s.NoShrink(true)).Children(func() {
			ui.Text(nui.T("Needs you")).Style(s.FontSize(17), s.FontWeight(600), s.TextColor(k.Text), s.Grow(1))
			kit.PhoneLine(func() string {
				l := n.list.Get()
				if i := n.index(l); i >= 0 {
					return nui.T("Item {0} of {1}", i+1, len(l))
				}
				return nui.T("{0} more to do", len(l))
			}).Style(s.NoShrink(true))
			nui.IconBtn("xmark", nui.T("Close"), 14).Style(s.Width(nui.PhoneTap), s.Height(nui.PhoneTap)).OnClick(done)
		})
		ui.DynamicOnFunc(now.Get, func(st stage) {
			nui.Scroll().Style(s.Shrink(1), s.MinHeight(0)).Children(func() {
				ui.Column().Style(s.Padding(6, 18-nui.ScrollGutter, 14, 18), s.Gap(10)).Children(func() { n.item(st, done) })
			})
		}, func(a, b stage) bool { return reflect.DeepEqual(a, b) })
		// At the sheet's foot, the same place for every item: a second tap on
		// Next meets Next, not an answer.
		ui.Row().Style(s.Padding(0, 18, 8, 18), s.NoShrink(true)).Children(func() {
			ui.Show(func() bool { st := now.Get(); return st.it.SessionID != "" && st.how != needGo }, func() {
				kit.PhoneLink(nui.T("Open conversation")).OnClick(func() { n.goTo(now.Peek().it, done) })
			})
			ui.Spacer()
			ui.Show(func() bool { l := n.list.Get(); return len(l) > 1 || len(l) == 1 && n.index(l) < 0 }, func() {
				kit.PhoneLink(nui.T("Next one")).OnClick(n.next)
			})
		})
	}, settling)
}

// settle is how long after a card gave way a tap beside the sheet is one
// meant for the card.
const settle = 700 * time.Millisecond

// item is one item on the sheet.
func (n *Needs) item(st stage, done func()) {
	p := n.p
	say := func(icon, text string) {
		ui.Row().Style(s.Gap(10), s.Align(s.Center), s.MinHeight(60)).Children(func() {
			nui.Icon(icon, 18).Style(s.TextColor(nui.Tok().Text2))
			kit.PhoneHead(text)
		})
	}
	switch st.how {
	case needCard:
		can := may(p)
		recapLines(st.it.Doing, st.it.Progress)
		card(p, st.ap, can, func() bool { return false }, look{phone: true, alone: true, bare: true})
		ui.Show(func() bool { return !can.Get() }, func() {
			nui.Notice(nui.T("This device can only view. Ask the Hub's owner for approval rights."))
		})
	case needAnswering:
		say("clock", nui.T("Answering…"))
	case needGo:
		who := askerOf(ui.Untrack(p.Workspace), st.it.SessionID, st.it.TaskID, st.it.Agent)
		ui.Row().Style(s.Gap(12), s.Align(s.Center), s.MinWidth(0)).Children(func() {
			who.mark()
			kit.PhoneTwo(func() {
				ui.Text(cmp.Or(st.it.Ask, NeedText(st.it))).Style(s.FontSize(kit.PhoneTitle), s.FontWeight(600), s.TextColor(nui.Tok().Text))
				kit.PhoneLine(who.line)
			})
		})
		recapLines(st.it.Doing, st.it.Progress)
		label := nui.T("Open conversation")
		if st.it.SessionID == "" {
			label = nui.T("Open the plan")
		}
		ui.Row().Style(s.Gap(10)).Children(func() {
			answers := st.it.SessionID != "" && nui.Can(ui.Untrack(p.Workspace), "full")
			kind := nui.BtnPrimary
			if answers {
				kind = nui.BtnDefault
			}
			kit.PhoneBtn(label, kind).OnClick(func() { n.goTo(st.it, done) })
			if answers {
				kit.PhoneBtn(nui.T("Reply"), nui.BtnPrimary).OnClick(func() { done(); n.reply(st.it) })
			}
		})
	default:
		text := nui.T("Dealt with elsewhere")
		if st.mine {
			text = nui.T("Answered")
		}
		say("check", text)
	}
}

// goTo opens the conversation an item is of; a deadline of none is the
// plan's.
func (n *Needs) goTo(it client.AttentionItem, done func()) {
	done()
	if it.SessionID != "" {
		n.p.Go("/session/" + url.PathEscape(it.SessionID))
		return
	}
	n.p.Go("/plan")
}
