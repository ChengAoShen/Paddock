package session

import (
	"context"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
)

// Split (docs/archive/CONCEPTS-愿景-2026-11.md §5.1, split.tsx): a conversation becomes several
// lines, each with only the context it needs (a context pack), each handed
// to the agent that suits it; finished lines report back and can be
// joined back. It opens from the header's Split, ⌘⇧S, the floating Split
// out over a selection, a message's menu (Split out, Split from here…),
// a long press on a phone, and the agent's suggestion card.

// splitState is the conversation's splits (refreshed with the workspace;
// nil when the source can't split).
func splitState(p *nui.Page, id string) *client.SplitState {
	d := nui.Load(p.App, "split:"+id, func(ctx context.Context, s client.Source) (*client.SplitState, error) {
		sp, ok := s.(client.SessionAPI)
		if !ok {
			return nil, nil
		}
		return sp.SplitState(ctx, id)
	})
	return d.Value
}

func splitter(s client.Source) (client.SessionAPI, error) {
	if sp, ok := s.(client.SessionAPI); ok {
		return sp, nil
	}
	return nil, client.ErrUnsupported
}

// failText is a split's error for people.
func failText(err error) string {
	s := nui.ErrText(err)
	if strings.Contains(strings.ToLower(err.Error()), "not supported") {
		return nui.T("This Hub cannot split conversations yet.")
	}
	return s
}

// ── In the conversation ─────────────────────────────────────

// hasRest tells whether splits are anchored to none of the items shown.
func hasRest(ss *client.SplitState, ids map[string]bool) bool {
	for _, o := range ss.Outs {
		if o.Anchor == "" || !ids[o.Anchor] {
			return true
		}
	}
	return ss.Hint != nil && (ss.Hint.Anchor == "" || !ids[ss.Hint.Anchor])
}

// splitInline goes after an item: what split off there (folded cards,
// then the results of finished lines) and the agent's suggestion anchored
// there. With except (the ids of the items shown), it shows what is
// anchored to none of them.
func splitInline(c *ui.Context, p *nui.Page, st *state, ss *client.SplitState, item string, except map[string]bool) {
	at := func(a string) bool {
		if except != nil {
			return a == "" || !except[a]
		}
		return a == item
	}
	var outs []client.SplitOut
	for _, o := range ss.Outs {
		if at(o.Anchor) {
			outs = append(outs, o)
		}
	}
	hint := ss.Hint
	if hint != nil && !at(hint.Anchor) {
		hint = nil
	}
	if len(outs) == 0 && hint == nil {
		return
	}
	ui.Column(c).Gap(10).Children(func() {
		if len(outs) > 0 {
			ui.Column(c).Gap(6).Children(func() {
				for _, o := range outs {
					splitFold(c.Key(o.Session), p, o)
				}
			})
		}
		pending, offered := false, false
		for _, o := range outs {
			if o.Result != nil {
				splitResult(c.Key("r"+o.Session), p, st, o)
				offered = offered || !o.Rejoined
			}
			if !o.Rejoined && o.Result == nil {
				pending = true
			}
		}
		// Joining back needs no report: a line that stopped without one
		// can be brought back too (the dialog has every line, so once a
		// report's card offers it, a second button would only repeat it).
		if pending && !offered {
			ui.Row(c).Children(func() {
				if nui.Btn(c, nui.T("Join back…"), "rejoin", nui.BtnDefault, nui.BtnSm).Clicked() {
					openRejoin(p, st)
				}
			})
		}
		if hint != nil {
			splitHint(c, p, st, hint)
		}
	})
}

// splitFold is a line folded where it left the conversation: its name,
// agent, status and progress; it opens the line.
func splitFold(c *ui.Context, p *nui.Page, o client.SplitOut) {
	k := nui.Tok(c)
	b := nui.Frost(c, ui.ButtonBase(c)).Padding(10, 14).Gap(12).Radius(nui.RCard).Justify(ui.Start).Label(o.Name).Tooltip(o.Goal)
	if o.Rejoined {
		b.Opacity(.7)
	}
	if b.Hovered() {
		b.Shadow(0, 0, 0, 1, k.AccentLine)
	}
	if b.Clicked() {
		p.Go("/session/" + o.Session)
	}
	b.Children(func() {
		ui.Box(c).Size(22, 22).Radius(6).Background(k.AccentSoft).TextColor(k.AccentInk).Center().Shrink(0).Children(func() { nui.Icon(c, "split", 13) })
		nui.Mark(c, o.Icon, o.Program, 24)
		ui.Column(c).Grow(1).MinWidth(0).Gap(3).Children(func() {
			ui.Row(c).Gap(8).MinWidth(0).Children(func() {
				ui.Text(c, o.Name).FontWeight(600).TextColor(k.Text).SingleLine().Shrink(0)
				sub := nui.T("Split into lines")
				if o.Device != "" {
					sub += " · " + o.Device
				}
				nui.Faint(c, sub).SingleLine().Shrink(1)
			})
			bar(c, o.Progress)
		})
		if o.Rejoined {
			nui.Chip(c, "", nui.T("Joined back"))
		} else {
			nui.Status(c, o.Status, "")
		}
		nui.Icon(c, "chevron.right", 13).TextColor(k.Text3)
	})
}

// bar is a progress bar (.bar.sp-bar), 4 high.
func bar(c *ui.Context, v float64) {
	k := nui.Tok(c)
	if v < 0 {
		v = 0
	} else if v > 1 {
		v = 1
	}
	ui.Box(c).Height(4).Radius(2).Background(k.Track).Clip().Children(func() {
		ui.Box(c).Height(4).WidthPercent(float32(v * 100)).Radius(2).Background(k.Accent)
	})
}

// splitResult is what a finished line sent back.
func splitResult(c *ui.Context, p *nui.Page, st *state, o client.SplitOut) {
	k := nui.Tok(c)
	r := o.Result
	add, del := 0, 0
	for _, f := range r.Files {
		add += f.Added
		del += f.Removed
	}
	nui.Card(c).Padding(14, 16).Gap(8).BorderWidth(1, 1, 1, 3).BorderColor(k.Green).Children(func() {
		ui.Row(c).Gap(8).Children(func() {
			nui.Icon(c, "result", 16).TextColor(k.GreenFG)
			nui.Mark(c, o.Icon, o.Program, 20)
			ui.Text(c, nui.T("{0} reported back", o.Name)).FontWeight(600).TextColor(k.Text).SingleLine().Grow(1).Shrink(1)
			nui.Faint(c, nui.AgoText(r.Done))
		})
		ui.Text(c, r.Summary).FontSize(nui.FSSm).LineHeight(1.5).TextColor(k.Text2)
		if len(r.Files) > 0 || len(r.Deliverables) > 0 {
			ui.Row(c).Gap(6).Wrap().Children(func() {
				if len(r.Files) > 0 {
					var paths []string
					for _, f := range r.Files {
						paths = append(paths, f.Path)
					}
					ui.Row(c).Height(20).Padding(0, 7).Gap(4).Radius(nui.RTag).Background(k.Well).Tooltip(strings.Join(paths, "\n")).Children(func() {
						ui.Text(c, nui.T("{0} files", len(r.Files))).Font(nui.Mono).FontSize(nui.FS2xs).TextColor(k.Text2)
						ui.Text(c, fmt.Sprintf("+%d", add)).Font(nui.Mono).FontSize(nui.FS2xs).TextColor(k.DiffAddFG)
						ui.Text(c, fmt.Sprintf("−%d", del)).Font(nui.Mono).FontSize(nui.FS2xs).TextColor(k.DiffDelFG)
					})
				}
				for _, d := range r.Deliverables {
					ui.Row(c.Key(d)).Height(20).Padding(0, 7).Gap(4).Radius(nui.RTag).Background(k.Well).Children(func() {
						nui.Icon(c, "image", 11).TextColor(k.Text3)
						ui.Text(c, d).FontSize(nui.FS2xs).TextColor(k.Text2)
					})
				}
			})
		}
		ui.Row(c).Gap(6).Children(func() {
			if nui.Btn(c, nui.T("Open the line"), "", nui.BtnDefault, nui.BtnSm).Clicked() {
				p.Go("/session/" + o.Session)
			}
			if !o.Rejoined {
				if nui.Btn(c, nui.T("Join back…"), "rejoin", nui.BtnDefault, nui.BtnSm).Clicked() {
					openRejoin(p, st)
				}
			}
		})
	})
}

// splitHint is an agent's suggestion to split: inline, never in the way,
// dismissible.
func splitHint(c *ui.Context, p *nui.Page, st *state, h *client.SplitHint) {
	k := nui.Tok(c)
	ui.Row(c).Gap(12).AlignItems(ui.Start).Padding(12, 14).Radius(nui.RTile).Border(1, k.Gold.Alpha(.6)).BorderStyle(ui.BorderDashed).
		Background(k.Gold.Alpha(.07)).Children(func() {
		nui.Icon(c, "suggest", 16).TextColor(k.GoldFG).MarginTop(1)
		ui.Column(c).Grow(1).MinWidth(0).Gap(6).Children(func() {
			ui.Text(c, h.Text).FontSize(nui.FSSm).LineHeight(1.5).TextColor(k.Text2)
			if len(h.Lines) > 0 {
				ui.Row(c).Gap(6).Wrap().Children(func() {
					for _, l := range h.Lines {
						nui.Chip(c.Key(l), "", l)
					}
				})
			}
		})
		ui.Row(c).Gap(6).Shrink(0).Children(func() {
			if nui.Btn(c, nui.T("Split…"), "", nui.BtnDefault, nui.BtnSm).Clicked() {
				openSplit(st, client.SplitSelection{}, "")
			}
			if nui.IconBtn(c, "xmark", nui.T("Dismiss"), 12).Clicked() {
				id := st.id
				p.App.Do(func(ctx context.Context, s client.Source) error {
					sp, err := splitter(s)
					if err != nil {
						return err
					}
					return sp.DismissSplitHint(ctx, id)
				}, func() { p.App.Reload("split:" + id) })
			}
		})
	})
}

// ── The split panel ─────────────────────────────────────────

// splitPanel is the split panel's state: the lines suggested and edited.
type splitPanel struct {
	sel    client.SplitSelection
	from   string
	cards  []*lineCard // nil while the conversation is read
	err    string
	parent string // lead | plain
	busy   bool
	open   bool
	// act changes the cards, after they are built.
	act func()
}

// lineCard is a line as edited, with what its card has open.
type lineCard struct {
	client.SplitLine
	open                     bool
	key                      int
	addDec, addFile, addOpen string
}

// dragLine is a line's card dragged to reorder.
type dragLine int

// openSplit opens the split panel for a selection (messages, text, or a
// point in history: from), or for the whole conversation; it reads the
// conversation for lines and fills their context packs.
func openSplit(st *state, sel client.SplitSelection, from string) {
	if from != "" {
		sel.From = from
	}
	sp := &splitPanel{sel: sel, parent: "lead", open: true}
	st.split = sp
	st.splitStart = true
}

// startSuggest asks the source for lines, off the main thread.
func startSuggest(p *nui.Page, st *state) {
	sp := st.split
	id, sel := st.id, sp.sel
	src := p.App.Backend().Source()
	run := func() {
		ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
		defer cancel()
		var lines []client.SplitLine
		s, err := splitter(src)
		if err == nil {
			lines, err = s.SuggestSplit(ctx, id, sel)
		}
		if err == nil {
			lines, err = s.PreviewSplit(ctx, id, lines)
		}
		p.App.Update(func() {
			if st.split != sp {
				return
			}
			sp.cards = []*lineCard{}
			if err != nil {
				sp.err = failText(err)
				return
			}
			for i, l := range lines {
				pageStateOf(p.App).cardSeq++
				sp.cards = append(sp.cards, &lineCard{SplitLine: l, key: pageStateOf(p.App).cardSeq, open: i == 0 && len(lines) == 1})
			}
		})
	}
	if nui.SyncReads {
		run()
		return
	}
	go run()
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
	a, b := sp.cards[i], sp.cards[i+1]
	m := *a
	m.Goal = a.Goal + "\n" + b.Goal
	m.Items = uniq(a.Items, b.Items)
	m.Files = uniq(a.Files, b.Files)
	if a.Pack != nil && b.Pack != nil {
		pk := *a.Pack
		pk.Goal = m.Goal
		pk.Excerpts = append([]client.Excerpt{}, a.Pack.Excerpts...)
		for _, e := range b.Pack.Excerpts {
			dup := false
			for _, x := range a.Pack.Excerpts {
				if x.Item != "" && x.Item == e.Item {
					dup = true
				}
			}
			if !dup {
				pk.Excerpts = append(pk.Excerpts, e)
			}
		}
		pk.Decisions = uniq(a.Pack.Decisions, b.Pack.Decisions)
		pk.Files = uniq(a.Pack.Files, b.Pack.Files)
		pk.Open = uniq(a.Pack.Open, b.Pack.Open)
		pk.Tokens = a.Pack.Tokens + b.Pack.Tokens
		m.Pack = &pk
	} else if m.Pack == nil {
		m.Pack = b.Pack
	}
	sp.cards = append(append(sp.cards[:i:i], &m), sp.cards[i+2:]...)
}

// move moves a line's card to another place.
func (sp *splitPanel) move(from, to int) {
	if from == to || from < 0 || to < 0 || from >= len(sp.cards) || to >= len(sp.cards) {
		return
	}
	c := sp.cards[from]
	rest := append(sp.cards[:from:from], sp.cards[from+1:]...)
	sp.cards = append(rest[:to:to], append([]*lineCard{c}, rest[to:]...)...)
}

func (sp *splitPanel) ready() bool {
	if len(sp.cards) == 0 {
		return false
	}
	for _, c := range sp.cards {
		if strings.TrimSpace(c.Name) == "" || strings.TrimSpace(c.Goal) == "" {
			return false
		}
	}
	return true
}

// splitPanelView is the split panel: a glass panel at the window's right
// (a sheet from the bottom on a phone).
func splitPanelView(c *ui.Context, p *nui.Page, st *state, d *client.SessionDetail, w *client.Workspace) {
	k := nui.Tok(c)
	sp := st.split
	if st.splitStart {
		st.splitStart = false
		startSuggest(p, st)
	}
	nui.GuardDialog(c, &sp.open, nil, func(backdrop, panel ui.Element, _ *bool) {
		backdrop.Background(k.ScrimSoft)
		if p.Phone {
			nui.PhoneSheet(c, backdrop, panel)
			_, h := c.Size()
			panel.Height(h * .88)
		} else {
			backdrop.AlignItems(ui.End).Justify(ui.Stretch).Padding(nui.BarH+nui.InsetPx, nui.InsetPx, nui.InsetPx, nui.InsetPx)
			panel.Width(520).FillHeight().Radius(nui.RPanel)
		}
		panel.Clip().Background(k.SheetBG).Border(1, k.GlassBorder).Shadow(0, 8, 32, 0, k.GlassShadow).Label(nui.T("Split"))
		panel.Children(func() {
			splitHead(c, sp, d, w)
			nui.Scroll(c).Grow(1).MinHeight(0).Children(func() {
				ui.Column(c).Padding(8, 24-nui.ScrollGutter, 16, 24).Gap(12).Children(func() {
					if sp.cards == nil {
						ui.Row(c).Gap(8).Padding(24, 0).Children(func() {
							ui.Spinner(c).Size(14, 14)
							ui.Text(c, nui.T("Reading the conversation for lines of work…")).TextColor(k.Text2)
						})
						return
					}
					for i, lc := range sp.cards {
						lineCardView(c.Key(lc.key), p, sp, d, w, i)
					}
					if sp.act != nil {
						sp.act()
						sp.act = nil
					}
					add := ui.ButtonBase(c).Height(40).Gap(6).Radius(nui.RTile).Border(1, k.Dash).BorderStyle(ui.BorderDashed).
						TextColor(k.Text2).Label(nui.T("Add a line"))
					if add.Hovered() {
						add.TextColor(k.Text).BorderColor(k.Text3)
					}
					add.Children(func() {
						nui.Icon(c, "plus", 14)
						ui.Text(c, nui.T("Add a line")).FontSize(nui.FSSm)
					})
					if add.Clicked() {
						pageStateOf(p.App).cardSeq++
						sp.cards = append(sp.cards, &lineCard{SplitLine: client.SplitLine{ID: fmt.Sprintf("n%d", time.Now().UnixNano()), Agent: "codex",
							Pack: &client.ContextPack{Tokens: 120}}, key: pageStateOf(p.App).cardSeq, open: true})
					}
					if sp.err != "" {
						nui.ErrorText(c, sp.err)
					}
				})
			})
			splitFoot(c, p, st, sp)
		})
	})
	if !sp.open {
		st.split = nil
	}
}

func splitHead(c *ui.Context, sp *splitPanel, d *client.SessionDetail, w *client.Workspace) {
	k := nui.Tok(c)
	src := nui.T("Suggested lines for the whole conversation")
	switch {
	case sp.sel.From != "":
		src = nui.T("From this message: the code starts from its checkpoint")
	case len(sp.sel.Items) > 0 || sp.sel.Text != "":
		src = nui.T("From the selection")
	}
	ui.Row(c).Gap(8).AlignItems(ui.Start).Padding(16, 16, 8, 24).Children(func() {
		ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
			ui.Row(c).Gap(6).Children(func() {
				nui.Icon(c, "split", 16).TextColor(k.Text)
				ui.Text(c, nui.T("Split")).FontSize(16).FontWeight(600).TextColor(k.Text)
				nui.Faint(c, "· "+nui.RoleName(d.Agent)).FontSize(nui.FSSm).SingleLine()
			})
			ui.Text(c, src).FontSize(nui.FSSm).TextColor(k.Text3)
		})
		if nui.IconBtn(c, "xmark", nui.T("Close"), 13).Clicked() {
			sp.open = false
		}
	})
}

func splitFoot(c *ui.Context, p *nui.Page, st *state, sp *splitPanel) {
	k := nui.Tok(c)
	ui.Row(c).Gap(16).AlignItems(ui.End).Padding(16, 24, 24, 24).BorderWidth(1, 0, 0, 0).BorderColor(k.Hairline).Shrink(0).Children(func() {
		ui.Column(c).Gap(6).MinWidth(0).Shrink(1).Children(func() {
			nui.SectLabel(c, nui.T("This conversation becomes"))
			nui.Seg(c, &sp.parent, nui.Opts("lead", nui.T("Their lead"), "plain", nui.T("A plain conversation")))
			hint := nui.T("It gets the lines' reports and hands out follow-ups.")
			if sp.parent == "plain" {
				hint = nui.T("The lines go on their own.")
			}
			nui.Faint(c, hint)
		})
		ui.Spacer(c)
		label := nui.T("Start split")
		if n := len(sp.cards); n > 0 {
			label = nui.T("Start {0} lines", n)
		}
		b := nui.Btn(c, label, "split", nui.BtnPrimary, nui.BtnMd).Height(36).Disabled(sp.busy || !sp.ready())
		if !sp.ready() || sp.busy {
			b.Opacity(.45)
		}
		if b.Clicked() && sp.ready() && !sp.busy {
			startLines(p, st, sp)
		}
	})
}

// startLines starts the lines with their edited packs.
func startLines(p *nui.Page, st *state, sp *splitPanel) {
	sp.busy, sp.err = true, ""
	var lines []client.SplitLine
	for _, c := range sp.cards {
		l := c.SplitLine
		if l.Pack != nil {
			pk := *l.Pack
			pk.Goal = l.Goal
			l.Pack = &pk
		}
		lines = append(lines, l)
	}
	req := client.SplitRequest{Lines: lines, Parent: sp.parent, From: sp.sel.From}
	id := st.id
	src := p.App.Backend().Source()
	run := func() {
		ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
		var err error
		s, err := splitter(src)
		if err == nil {
			_, err = s.SplitLines(ctx, id, req)
		}
		cancel()
		p.App.Update(func() {
			sp.busy = false
			if err != nil {
				sp.err = failText(err)
				return
			}
			sp.open = false
			st.split = nil
			p.App.Reload("split:" + id)
			p.App.Reload("session:" + id)
			p.App.Refresh()
		})
	}
	if nui.SyncReads {
		run()
		return
	}
	go run()
}

// lineCardView is a line: its name, goal, agent, model and device, why
// the agent suits it, and its context pack. It drags to reorder, merges
// with the next and can be removed.
func lineCardView(c *ui.Context, p *nui.Page, sp *splitPanel, d *client.SessionDetail, w *client.Workspace, i int) {
	k := nui.Tok(c)
	lc := sp.cards[i]
	n := len(sp.cards)
	cd := nui.Card(c).Padding(16).Gap(8)
	if _, over := ui.DragOver[dragLine](cd); over {
		cd.Shadow(0, 0, 0, 2, k.Accent)
	}
	if from, ok := ui.Drop[dragLine](cd); ok {
		sp.act = func() { sp.move(int(from), i) }
	}
	cd.Children(func() {
		remove, merge, up := false, false, false
		ui.Row(c).Gap(6).Children(func() {
			h := ui.Box(c).TextColor(k.Text3).Tooltip(nui.T("Drag to reorder")).Drag(dragLine(i))
			if h.Dragging() {
				cd.Opacity(.5)
			}
			h.Children(func() { nui.Icon(c, "drag", 16) })
			ui.TextInput(c, &lc.Name).MaxLength(24).Placeholder(nui.T("Line name, e.g. Backend API")).FontWeight(600).Grow(1).Label(nui.T("Line name, e.g. Backend API"))
			nui.Faint(c, fmt.Sprintf("%d/%d", i+1, n))
			if i > 0 && nui.IconBtn(c, "chevron.up", nui.T("Move up"), 13).Clicked() {
				up = true
			}
			if i < n-1 && nui.IconBtn(c, "rejoin", nui.T("Merge with the next line"), 14).Clicked() {
				merge = true
			}
			if nui.IconBtn(c, "trash", nui.T("Remove this line"), 14).Clicked() {
				remove = true
			}
		})
		ui.TextArea(c, &lc.Goal).Lines(2, 6).Placeholder(nui.T("What this line should get done")).Label(nui.T("What this line should get done"))
		ui.Row(c).Gap(6).Wrap().Children(func() {
			progs, models, devices := lineOptions(w, lc)
			was := lc.Agent
			if nui.Dropdown(c, &lc.Agent, progs, nui.DropdownOpts{Label: nui.T("Agent"), Small: true}).Changed() && lc.Agent != was {
				lc.Why = ""
			}
			nui.Dropdown(c, &lc.Model, models, nui.DropdownOpts{Label: nui.T("Model"), Small: true})
			nui.Dropdown(c, &lc.Device, devices, nui.DropdownOpts{Label: nui.T("Machine"), Small: true, Placeholder: nui.T("Same machine")})
		})
		if lc.Why != "" {
			ui.Row(c).Gap(4).AlignItems(ui.Start).Children(func() {
				nui.Icon(c, "suggest", 12).TextColor(k.Text3)
				nui.Faint(c, lc.Why).Shrink(1)
			})
		}
		t := ui.ButtonBase(c).Height(26).Gap(6).Justify(ui.Start).TextColor(k.Text2).Expanded(lc.open).Label(nui.T("Context pack"))
		t.Children(func() {
			icon := "chevron.right"
			if lc.open {
				icon = "chevron.down"
			}
			nui.Icon(c, icon, 12)
			ui.Text(c, nui.T("Context pack")).FontSize(nui.FSSm).FontWeight(500)
			if lc.Pack != nil {
				nui.Faint(c, nui.T("{0} excerpts · about {1} tokens", len(lc.Pack.Excerpts), lc.Pack.Tokens))
			}
		})
		if t.Clicked() {
			lc.open = !lc.open
		}
		if lc.open {
			packView(c, lc, d)
		}
		switch {
		case remove:
			sp.act = func() { sp.cards = append(sp.cards[:i:i], sp.cards[i+1:]...) }
		case merge:
			sp.act = func() { sp.mergeNext(i) }
		case up:
			sp.act = func() { sp.move(i, i-1) }
		}
	})
}

// lineOptions are a line's choices of agent, model and device.
func lineOptions(w *client.Workspace, lc *lineCard) (progs, models, devices []nui.Option) {
	seen := map[string]bool{}
	if w != nil {
		for _, pr := range w.Programs {
			if pr.Installed && !seen[pr.ID] {
				seen[pr.ID] = true
				progs = append(progs, nui.Option{Value: pr.ID, Label: pr.Name, Logo: pr.Icon})
			}
		}
	}
	if !seen[lc.Agent] {
		progs = append(progs, nui.Option{Value: lc.Agent, Label: lc.Agent})
	}
	models = []nui.Option{{Value: "", Label: nui.T("Agent's own default")}}
	found := lc.Model == ""
	if w != nil {
		for _, m := range client.RunnableModels(w, lc.Agent) {
			o := nui.Option{Value: m.ID, Label: m.ID, Logo: m.Icon}
			if m.Group {
				o.Logo, o.Icon = "", "arrow.triangle.branch"
			}
			models = append(models, o)
			found = found || m.ID == lc.Model
		}
	}
	if !found {
		models = append(models, nui.Option{Value: lc.Model, Label: lc.Model})
	}
	found = lc.Device == ""
	if w != nil {
		for _, dv := range w.Devices {
			if dv.Kind == "phone" || dv.Perm != "" {
				continue
			}
			o := nui.Option{Value: dv.Name, Label: dv.Name}
			if !dv.Online {
				o.Hint = nui.T("Offline")
			}
			devices = append(devices, o)
			found = found || dv.Name == lc.Device
		}
	}
	if !found {
		devices = append(devices, nui.Option{Value: lc.Device, Label: lc.Device})
	}
	return
}

var spaces = regexp.MustCompile(`\s+`)

// packView is a line's context pack, editable: its excerpts (removable,
// more added from the conversation), its decisions, files and open
// questions.
func packView(c *ui.Context, lc *lineCard, d *client.SessionDetail) {
	k := nui.Tok(c)
	if lc.Pack == nil {
		lc.Pack = &client.ContextPack{Goal: lc.Goal, Tokens: 120, Files: lc.Files}
	}
	pk := lc.Pack
	ui.Column(c).Gap(6).Padding(8, 12, 12, 12).Radius(nui.RTile).Background(k.Well).Children(func() {
		sect(c, nui.T("Excerpts"))
		drop := -1
		for j, e := range pk.Excerpts {
			ui.Row(c.Key(fmt.Sprint(j, e.Item))).Gap(6).AlignItems(ui.Start).Children(func() {
				nui.Icon(c, "quote", 12).TextColor(k.Text3).MarginTop(2)
				role := nui.T("Note")
				switch e.Role {
				case "user":
					role = nui.T("You")
				case "agent":
					role = nui.T("Agent")
				}
				ui.RichText(c, ui.Span{Text: role + "  ", Weight: 600, Color: k.Text}, ui.Span{Text: e.Text, Color: k.Text2}).FontSize(nui.FSSm).LineHeight(1.45).Grow(1).Shrink(1)
				if nui.IconBtn(c, "xmark", nui.T("Remove"), 11).Clicked() {
					drop = j
				}
			})
		}
		if drop >= 0 {
			pk.Excerpts = append(pk.Excerpts[:drop:drop], pk.Excerpts[drop+1:]...)
		}
		if len(pk.Excerpts) == 0 {
			nui.Faint(c, nui.T("No excerpts. The line starts from its goal."))
		}
		var addable []nui.Option
		for _, it := range d.Items {
			if (it.Kind != "user" && it.Kind != "agent") || it.Text == "" {
				continue
			}
			in := false
			for _, e := range pk.Excerpts {
				in = in || e.Item == it.ID
			}
			if in {
				continue
			}
			label := spaces.ReplaceAllString(it.Text, " ")
			if r := []rune(label); len(r) > 70 {
				label = string(r[:70])
			}
			if it.Kind == "user" {
				label = nui.T("You") + ": " + label
			}
			addable = append(addable, nui.Option{Value: it.ID, Label: label})
		}
		if len(addable) > 0 {
			v := ""
			if nui.Dropdown(c, &v, addable, nui.DropdownOpts{Small: true, Placeholder: nui.T("Add an excerpt…")}).Changed() {
				for _, it := range d.Items {
					if it.ID == v {
						t := it.Text
						if r := []rune(t); len(r) > 280 {
							t = string(r[:280])
						}
						pk.Excerpts = append(pk.Excerpts, client.Excerpt{Item: it.ID, Role: it.Kind, Text: t})
					}
				}
			}
		}
		listEdit(c, "dec", nui.T("Decisions and constraints"), &pk.Decisions, &lc.addDec, nui.T("Add a decision…"), false)
		if pk.Files == nil {
			pk.Files = append([]string(nil), lc.Files...)
		}
		listEdit(c, "files", nui.T("Files"), &pk.Files, &lc.addFile, nui.T("Add a file…"), true)
		listEdit(c, "open", nui.T("Open questions"), &pk.Open, &lc.addOpen, nui.T("Add a question…"), false)
	})
}

func sect(c *ui.Context, s string) {
	ui.Text(c, s).FontSize(nui.FSXs).FontWeight(600).TextColor(nui.Tok(c).Text3).PaddingTop(4)
}

// listEdit is a list of short texts, each removable, and a field adding
// one with Enter.
func listEdit(c *ui.Context, key, title string, list *[]string, add *string, placeholder string, mono bool) {
	k := nui.Tok(c)
	c = c.Key(key)
	sect(c, title)
	drop := -1
	for j, s := range *list {
		ui.Row(c.Key(j)).Gap(6).Children(func() {
			t := ui.Text(c, s).FontSize(nui.FSSm).TextColor(k.Text2).Grow(1).Shrink(1)
			if mono {
				t.Font(nui.Mono).FontSize(nui.FSXs)
			}
			if nui.IconBtn(c, "xmark", nui.T("Remove"), 11).Clicked() {
				drop = j
			}
		})
	}
	if drop >= 0 {
		*list = append((*list)[:drop:drop], (*list)[drop+1:]...)
	}
	in := ui.TextInput(c, add).Placeholder(placeholder).FontSize(nui.FSSm).Label(placeholder)
	if in.Submitted() && strings.TrimSpace(*add) != "" {
		*list = append(*list, strings.TrimSpace(*add))
		*add = ""
	}
}

// ── Joining back ────────────────────────────────────────────

// rejoinDialog is the Join back dialog's state.
type rejoinDialog struct {
	pick         map[string]bool // nil: the lines that reported back
	code, digest bool
	busy         bool
	err          string
	open         bool
}

func openRejoin(p *nui.Page, st *state) {
	st.rejoin = &rejoinDialog{code: true, digest: true, open: true}
	p.App.Reload("split:" + st.id)
}

// rejoinView is the Join lines back dialog: which lines, whether their
// code is merged and whether a digest of their conversations joins this
// one.
func rejoinView(c *ui.Context, p *nui.Page, st *state) {
	k := nui.Tok(c)
	rj := st.rejoin
	ss := splitState(p, st.id)
	var outs []client.SplitOut
	if ss != nil {
		for _, o := range ss.Outs {
			if !o.Rejoined {
				outs = append(outs, o)
			}
		}
	}
	if rj.pick == nil && ss != nil {
		rj.pick = map[string]bool{}
		for _, o := range outs {
			if o.Result != nil {
				rj.pick[o.Session] = true
			}
		}
	}
	chosen := 0
	for _, o := range outs {
		if rj.pick[o.Session] {
			chosen++
		}
	}
	nui.GuardDialog(c, &rj.open, nil, func(backdrop, panel ui.Element, _ *bool) {
		backdrop.Background(k.Scrim)
		panel.Width(500).Radius(nui.RCard).Clip().Background(k.SheetBG).Border(1, k.GlassBorder).Shadow(0, 8, 32, 0, k.GlassShadow).Label(nui.T("Join lines back"))
		panel.Children(func() {
			ui.Text(c, nui.T("Join lines back")).FontSize(16).FontWeight(600).TextColor(k.Text).Padding(18, 20, 8, 20)
			ui.Column(c).Padding(0, 20).Gap(6).Children(func() {
				switch {
				case ss == nil:
					nui.Faint(c, nui.T("Loading…"))
				case len(outs) == 0:
					nui.Faint(c, nui.T("No lines to join back."))
				}
				for _, o := range outs {
					o := o
					on := rj.pick[o.Session]
					b := ui.ButtonBase(c.Key(o.Session)).Padding(8, 10).Gap(10).Radius(nui.RTile).Justify(ui.Start).Border(1, k.Hairline).Label(o.Name).Checked(on)
					if on {
						b.Background(k.AccentSoft).BorderColor(k.AccentLine)
					} else if b.Hovered() {
						b.Background(k.Hover)
					}
					if b.Clicked() {
						rj.pick[o.Session] = !on
					}
					b.Children(func() {
						check(c, on)
						nui.Mark(c, o.Icon, o.Program, 22)
						ui.Column(c).Grow(1).MinWidth(0).Gap(1).Children(func() {
							ui.Text(c, o.Name).FontWeight(600).TextColor(k.Text).SingleLine()
							sub := o.Goal
							if o.Result != nil {
								sub = o.Result.Summary
							}
							nui.Faint(c, sub).SingleLine()
						})
						nui.Status(c, o.Status, "")
					})
				}
			})
			ui.Column(c).Padding(14, 20).Gap(2).Children(func() {
				nui.SettingRow(c, nui.T("Merge the code"), nui.T("The lead compares the branches and merges them"), func() { nui.Toggle(c, &rj.code) }).Padding(8, 0)
				nui.SettingRow(c, nui.T("Add a digest of the conversations"), nui.T("A merged summary joins this conversation."), func() { nui.Toggle(c, &rj.digest) }).Padding(8, 0)
				if rj.err != "" {
					nui.ErrorText(c, rj.err)
				}
			})
			ui.Row(c).Gap(8).Padding(12, 20, 18, 20).BorderWidth(1, 0, 0, 0).BorderColor(k.Hairline).Children(func() {
				if nui.Btn(c, nui.T("Cancel"), "", nui.BtnDefault, nui.BtnMd).Clicked() {
					rj.open = false
				}
				ui.Spacer(c)
				ok := !rj.busy && chosen > 0 && (rj.code || rj.digest)
				b := nui.Btn(c, nui.T("Join back"), "rejoin", nui.BtnPrimary, nui.BtnMd).Disabled(!ok)
				if !ok {
					b.Opacity(.45)
				}
				if b.Clicked() && ok {
					var lines []string
					for _, o := range outs {
						if rj.pick[o.Session] {
							lines = append(lines, o.Session)
						}
					}
					rejoin(p, st, rj, client.RejoinInput{Lines: lines, Code: rj.code, Digest: rj.digest})
				}
			})
		})
	})
	if !rj.open {
		st.rejoin = nil
	}
}

func rejoin(p *nui.Page, st *state, rj *rejoinDialog, in client.RejoinInput) {
	rj.busy, rj.err = true, ""
	id := st.id
	src := p.App.Backend().Source()
	run := func() {
		ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
		s, err := splitter(src)
		if err == nil {
			_, err = s.Rejoin(ctx, id, in)
		}
		cancel()
		p.App.Update(func() {
			rj.busy = false
			if err != nil {
				rj.err = failText(err)
				return
			}
			rj.open = false
			st.rejoin = nil
			p.App.Reload("split:" + id)
			p.App.Reload("session:" + id)
			p.App.Refresh()
		})
	}
	if nui.SyncReads {
		run()
		return
	}
	go run()
}

// check is a check box's look.
func check(c *ui.Context, on bool) {
	k := nui.Tok(c)
	b := ui.Box(c).Size(16, 16).Radius(4).Border(1, k.BtnBorder).Center().Shrink(0)
	if on {
		b.Background(k.Accent).BorderColor(k.Accent).TextColor(k.AccentFG)
	}
	b.Children(func() {
		if on {
			nui.Icon(c, "check", 12)
		}
	})
}
