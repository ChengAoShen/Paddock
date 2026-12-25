package session

import (
	"context"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
)

// splitPanel is the split panel's state: the lines suggested and edited.
type splitPanel struct {
	sel    client.SplitSelection
	cards  *ui.Signal[[]*lineCard]
	read   *ui.Signal[bool] // the conversation was read for lines
	err    *ui.Signal[string]
	busy   *ui.Signal[bool]
	parent *ui.Signal[string] // lead | plain
	seq    int
}

func newSplit(sel client.SplitSelection) *splitPanel {
	return &splitPanel{sel: sel, cards: ui.NewSignalFunc([]*lineCard(nil), slices.Equal), read: ui.NewSignal(false), err: ui.NewSignal(""), busy: ui.NewSignal(false), parent: ui.NewSignal("lead")}
}

// lineCard is a line as edited, with what its card has open.
type lineCard struct {
	key                              int
	id                               string
	items                            []string // the messages it came from
	name, goal, agent, model, device *ui.Signal[string]
	why                              *ui.Signal[string]
	open                             *ui.Signal[bool]
	pack                             *ui.Signal[client.ContextPack]
}

func (sp *splitPanel) card(l client.SplitLine, open bool) *lineCard {
	sp.seq++
	pack := client.ContextPack{Goal: l.Goal, Tokens: 120, Files: l.Files}
	if l.Pack != nil {
		pack = *l.Pack
		if pack.Files == nil {
			pack.Files = slices.Clone(l.Files)
		}
	}
	return &lineCard{key: sp.seq, id: l.ID, items: l.Items, name: ui.NewSignal(l.Name), goal: ui.NewSignal(l.Goal), agent: ui.NewSignal(l.Agent), model: ui.NewSignal(l.Model),
		device: ui.NewSignal(l.Device), why: ui.NewSignal(l.Why), open: ui.NewSignal(open), pack: ui.NewSignalFunc(pack, nil)}
}

// line is the card as the source takes it.
func (lc *lineCard) line() client.SplitLine {
	pack := lc.pack.Peek()
	pack.Goal = lc.goal.Peek()
	return client.SplitLine{ID: lc.id, Name: lc.name.Peek(), Goal: lc.goal.Peek(), Agent: lc.agent.Peek(), Model: lc.model.Peek(), Device: lc.device.Peek(), Why: lc.why.Peek(),
		Items: lc.items, Files: pack.Files, Pack: &pack}
}

// openSplit opens the split panel for a selection (messages, text, or a
// point in history: from), or for the whole conversation; it reads the
// conversation for lines and fills their context packs.
func (cv *convo) openSplit(sel client.SplitSelection, from string) {
	if from != "" {
		sel.From = from
	}
	sp, d := newSplit(sel), cv.d()
	cv.suggest(sp)
	cv.app.OpenDialog(func(open *ui.Signal[bool]) {
		panelOver(cv.p, open, nui.T("Split"), 520, func(done func()) { cv.splitView(sp, d, open, done) })
	})
}

// suggest asks the source for lines, off the main thread.
func (cv *convo) suggest(sp *splitPanel) {
	src := cv.app.Backend().Source()
	cv.app.Background(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
		defer cancel()
		var lines []client.SplitLine
		api, err := splitter(src)
		if err == nil {
			lines, err = api.SuggestSplit(ctx, cv.id, sp.sel)
		}
		if err == nil {
			lines, err = api.PreviewSplit(ctx, cv.id, lines)
		}
		cv.app.Update(func() {
			sp.read.Set(true)
			if err != nil {
				sp.err.Set(failText(err))
				return
			}
			var cards []*lineCard
			for i, l := range lines {
				cards = append(cards, sp.card(l, i == 0 && len(lines) == 1))
			}
			sp.cards.Set(cards)
		})
	})
}

func uniq(a ...[]string) []string {
	var out []string
	seen := map[string]bool{}
	for _, l := range a {
		for _, s := range l {
			if !seen[s] {
				seen[s] = true
				out = append(out, s)
			}
		}
	}
	return out
}

// mergeNext merges a line with the next one.
func (sp *splitPanel) mergeNext(i int) {
	cards := sp.cards.Peek()
	if i < 0 || i+1 >= len(cards) {
		return
	}
	a, b := cards[i].line(), cards[i+1].line()
	a.Goal += "\n" + b.Goal
	a.Items = uniq(a.Items, b.Items)
	a.Files = uniq(a.Files, b.Files)
	pack := *a.Pack
	pack.Goal = a.Goal
	pack.Excerpts = slices.Clone(pack.Excerpts)
	for _, e := range b.Pack.Excerpts {
		if e.Item == "" || !slices.ContainsFunc(a.Pack.Excerpts, func(x client.Excerpt) bool { return x.Item == e.Item }) {
			pack.Excerpts = append(pack.Excerpts, e)
		}
	}
	pack.Decisions = uniq(a.Pack.Decisions, b.Pack.Decisions)
	pack.Files = uniq(a.Pack.Files, b.Pack.Files)
	pack.Open = uniq(a.Pack.Open, b.Pack.Open)
	pack.Tokens += b.Pack.Tokens
	a.Pack = &pack
	sp.cards.Set(slices.Replace(slices.Clone(cards), i, i+2, sp.card(a, cards[i].open.Peek())))
}

// move moves a line's card to another place.
func (sp *splitPanel) move(from, to int) {
	cards := sp.cards.Peek()
	if from == to || from < 0 || to < 0 || from >= len(cards) || to >= len(cards) {
		return
	}
	c := cards[from]
	sp.cards.Set(slices.Insert(slices.Delete(slices.Clone(cards), from, from+1), to, c))
}

func (sp *splitPanel) remove(i int) {
	sp.cards.Set(slices.Delete(slices.Clone(sp.cards.Peek()), i, i+1))
}

// at is the place of a card, followed.
func (sp *splitPanel) at(lc *lineCard) int { return slices.Index(sp.cards.Get(), lc) }

// ready says, followed, whether the lines can start: each has a name and a
// goal.
func (sp *splitPanel) ready() bool {
	cards := sp.cards.Get()
	ok := len(cards) > 0
	for _, c := range cards {
		if strings.TrimSpace(c.name.Get()) == "" || strings.TrimSpace(c.goal.Get()) == "" {
			ok = false
		}
	}
	return ok
}

// splitView is the split panel's content.
func (cv *convo) splitView(sp *splitPanel, d *client.SessionDetail, open *ui.Signal[bool], done func()) {
	k := nui.Tok()
	splitHead(sp, nui.RoleName(d.Agent), done)
	nui.Scroll().Style(s.Grow(1), s.MinHeight(0)).Children(func() {
		ui.Column().Style(s.Padding(8, 24-nui.ScrollGutter, 16, 24), s.Gap(12)).Children(func() {
			ui.Show(sp.read, func() {
				ui.For(sp.cards, func(c *lineCard) int { return c.key }, func(c *lineCard) { cv.lineView(sp, c, d) })
				ui.ButtonBase().Style(s.Height(40), s.Gap(6), s.Radius(nui.RTile), s.BorderWidth(1), s.BorderColor(k.Dash), s.BorderStyle(s.Dashed), s.Align(s.Center), s.Justify(s.Center), s.TextColor(k.Text2), s.Hover(s.TextColor(k.Text), s.BorderColor(k.Text3))).
					Label(nui.T("Add a line")).Children(func() {
					nui.Icon("plus", 14)
					ui.Text(nui.T("Add a line")).Style(s.FontSize(nui.FSSm))
				}).OnClick(func() {
					sp.cards.Set(append(slices.Clone(sp.cards.Peek()), sp.card(client.SplitLine{ID: fmt.Sprintf("n%d", time.Now().UnixNano()), Agent: "codex"}, true)))
				})
			}, func() {
				ui.Row().Style(s.Gap(8), s.Padding(24, 0), s.Align(s.Center)).Children(func() {
					ui.Spinner().Style(s.Width(14), s.Height(14))
					ui.Text(nui.T("Reading the conversation for lines of work…")).Style(s.TextColor(k.Text2))
				})
			})
			ui.Show(func() bool { return sp.err.Get() != "" }, func() { nui.ErrorText(sp.err) })
		})
	})
	cv.splitFoot(sp, open)
}

func splitHead(sp *splitPanel, name string, done func()) {
	k := nui.Tok()
	src := nui.T("Suggested lines for the whole conversation")
	switch {
	case sp.sel.From != "":
		src = nui.T("From this message: the code starts from its checkpoint")
	case len(sp.sel.Items) > 0 || sp.sel.Text != "":
		src = nui.T("From the selection")
	}
	ui.Row().Style(s.Gap(8), s.Align(s.Start), s.Padding(16, 16, 8, 24), s.NoShrink(true)).Children(func() {
		ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2)).Children(func() {
			ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
				nui.Icon("split", 16).Style(s.TextColor(k.Text))
				ui.Text(nui.T("Split")).Style(s.FontSize(16), s.FontWeight(600), s.TextColor(k.Text))
				nui.Faint("· "+name).Style(s.FontSize(nui.FSSm), s.SingleLine(true))
			})
			ui.Text(src).Style(s.FontSize(nui.FSSm), s.TextColor(k.Text3))
		})
		nui.IconBtn("xmark", nui.T("Close"), 13).OnClick(done)
	})
}

func (cv *convo) splitFoot(sp *splitPanel, open *ui.Signal[bool]) {
	k := nui.Tok()
	ui.Row().Style(s.Gap(16), s.Align(s.End), s.Padding(16, 24, 24, 24), s.BorderColor(k.Hairline), s.NoShrink(true), s.BorderWidth(1, 0, 0, 0)).Children(func() {
		ui.Column().Style(s.Gap(6), s.MinWidth(0), s.Shrink(1)).Children(func() {
			nui.SectLabel(nui.T("This conversation becomes"))
			nui.Seg(sp.parent, nui.Opts("lead", nui.T("Their lead"), "plain", nui.T("A plain conversation")), nil)
			nui.Faint(func() string {
				if sp.parent.Get() == "plain" {
					return nui.T("The lines go on their own.")
				}
				return nui.T("It gets the lines' reports and hands out follow-ups.")
			})
		})
		ui.Spacer()
		nui.Btn(func() string {
			if n := len(sp.cards.Get()); n > 0 {
				return nui.T("Start {0} lines", n)
			}
			return nui.T("Start split")
		}, "split", nui.BtnPrimary, nui.BtnMd).Style(s.Height(36), s.NoShrink(true)).Disabled(func() bool { return sp.busy.Get() || !sp.ready() }).OnClick(func() { cv.startLines(sp, open) })
	})
}

// startLines starts the lines with their edited packs.
func (cv *convo) startLines(sp *splitPanel, open *ui.Signal[bool]) {
	sp.busy.Set(true)
	sp.err.Set("")
	req := client.SplitRequest{Parent: sp.parent.Peek(), From: sp.sel.From}
	for _, c := range sp.cards.Peek() {
		req.Lines = append(req.Lines, c.line())
	}
	cv.splitDo(sp.busy, sp.err, open, func(ctx context.Context, api client.SessionAPI) error {
		_, err := api.SplitLines(ctx, cv.id, req)
		return err
	})
}

// splitDo runs a change of the splits for a dialog: its error is said there;
// done, the dialog closes and the splits are read again.
func (cv *convo) splitDo(busy *ui.Signal[bool], said *ui.Signal[string], open *ui.Signal[bool], fn func(ctx context.Context, api client.SessionAPI) error) {
	src, app := cv.app.Backend().Source(), cv.app
	app.Background(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
		api, err := splitter(src)
		if err == nil {
			err = fn(ctx, api)
		}
		cancel()
		app.Update(func() {
			busy.Set(false)
			if err != nil {
				said.Set(failText(err))
				return
			}
			open.Set(false)
			app.Reload("split:" + cv.id)
			cv.reload()
			app.Refresh()
		})
	})
}

// lineView is a line: its name, goal, agent, model and device, why the agent
// suits it, and its context pack. It drags to reorder, merges with the next
// and can be removed.
func (cv *convo) lineView(sp *splitPanel, lc *lineCard, d *client.SessionDetail) {
	k := nui.Tok()
	over, lifted := ui.NewSignal(false), ui.NewSignal(false)
	at := func() int { return sp.at(lc) }
	cd := nui.Card().Style(s.Padding(16), s.Gap(8), s.When(over, s.Shadow(s.BoxShadow{Spread: 2, Color: k.Accent})), s.When(lifted, s.Opacity(.5)))
	cd.OnDragOver(func(_ dragLine, on bool) { over.Set(on) }).OnDrop(func(from dragLine, _ ui.Point) {
		over.Set(false)
		sp.move(ui.Untrack(func() int { return sp.at(from.lc) }), at())
	})
	cd.Children(func() {
		ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
			ui.Box().Style(s.TextColor(k.Text3), s.Cursor(s.CursorGrab)).Tooltip(nui.T("Drag to reorder")).Drag(dragLine{lc}).OnDragging(func(on bool) { lifted.Set(on) }).Children(func() { nui.Icon("drag", 16) })
			name := nui.T("Line name, e.g. Backend API")
			nui.TextBox(lc.name, name).MaxLength(24).Style(s.FontWeight(600), s.Grow(1), s.MinWidth(0)).Label(name)
			nui.Faint(func() string { return fmt.Sprintf("%d/%d", at()+1, len(sp.cards.Get())) })
			ui.Show(func() bool { return at() > 0 }, func() {
				nui.IconBtn("chevron.up", nui.T("Move up"), 13).OnClick(func() { sp.move(at(), at()-1) })
			})
			ui.Show(func() bool { return at() < len(sp.cards.Get())-1 }, func() {
				nui.IconBtn("rejoin", nui.T("Merge with the next line"), 14).OnClick(func() { sp.mergeNext(at()) })
			})
			nui.IconBtn("trash", nui.T("Remove this line"), 14).OnClick(func() { sp.remove(at()) })
		})
		todo := nui.T("What this line should get done")
		nui.TextAreaBox(lc.goal, todo).Lines(2, 6).Style(s.MinHeight(0)).Label(todo)
		ui.Row().Style(s.Gap(6), s.Wrap(true)).Children(func() {
			opts := ui.NewMemoFunc(func() [3][]nui.Option {
				a, b, c := lineOptions(cv.p.Workspace(), lc.agent.Get(), lc.model.Get(), lc.device.Get())
				return [3][]nui.Option{a, b, c}
			}, func(a, b [3][]nui.Option) bool { return reflect.DeepEqual(a, b) })
			of := func(i int) func() []nui.Option { return func() []nui.Option { return opts.Get()[i] } }
			nui.Dropdown(lc.agent, of(0), nui.DropdownOpts{Label: nui.T("Agent"), Small: true}, func(v string) {
				if v != lc.agent.Peek() {
					lc.agent.Set(v)
					lc.why.Set("")
				}
			})
			nui.Dropdown(lc.model, of(1), nui.DropdownOpts{Label: nui.T("Model"), Small: true}, nil)
			nui.Dropdown(lc.device, of(2), nui.DropdownOpts{Label: nui.T("Machine"), Small: true, Placeholder: nui.T("Same machine")}, nil)
		})
		ui.Show(func() bool { return lc.why.Get() != "" }, func() {
			ui.Row().Style(s.Gap(4), s.Align(s.Start)).Children(func() {
				nui.Icon("suggest", 12).Style(s.TextColor(k.Text3))
				nui.Faint(lc.why).Style(s.Shrink(1))
			})
		})
		ui.ButtonBase().Style(s.Height(26), s.Gap(6), s.Justify(s.Start), s.TextColor(k.Text2)).Expanded(lc.open).Label(nui.T("Context pack")).OnClick(func() { lc.open.Set(!lc.open.Peek()) }).Children(func() {
			chevron("chevron.right", 12, 90, lc.open.Get)
			ui.Text(nui.T("Context pack")).Style(s.FontSize(nui.FSSm), s.FontWeight(500))
			nui.Faint(func() string {
				pk := lc.pack.Get()
				return nui.T("{0} excerpts · about {1} tokens", len(pk.Excerpts), pk.Tokens)
			})
		})
		ui.Show(lc.open, func() { lc.packView(d) })
	})
}

// dragLine is a line's card dragged to reorder.
type dragLine struct{ lc *lineCard }

// lineOptions are a line's choices of agent, model and device.
func lineOptions(w *client.Workspace, agent, model, device string) (progs, models, devices []nui.Option) {
	has := func(l []nui.Option, v string) bool {
		return slices.ContainsFunc(l, func(o nui.Option) bool { return o.Value == v })
	}
	models = []nui.Option{{Value: "", Label: nui.T("Agent's own default")}}
	if w != nil {
		for _, pr := range w.Programs {
			if pr.Installed && !has(progs, pr.ID) {
				progs = append(progs, nui.Option{Value: pr.ID, Label: pr.Name, Logo: pr.Icon})
			}
		}
		for _, m := range client.RunnableModels(w, agent) {
			o := nui.Option{Value: m.ID, Label: m.ID, Logo: m.Icon}
			if m.Group {
				o.Logo, o.Icon = "", "arrow.triangle.branch"
			}
			models = append(models, o)
		}
		for _, dv := range w.Devices {
			if dv.Kind == "phone" || dv.Perm != "" {
				continue
			}
			devices = append(devices, nui.MachineChoice(w, dv))
			devices[len(devices)-1].Value = dv.Name
		}
	}
	// The one chosen, whatever the workspace has.
	if !has(progs, agent) {
		progs = append(progs, nui.Option{Value: agent, Label: agent})
	}
	if !has(models, model) {
		models = append(models, nui.Option{Value: model, Label: model})
	}
	if device != "" && !has(devices, device) {
		devices = append(devices, nui.Option{Value: device, Label: device})
	}
	return
}
