package session

import (
	"cmp"
	"context"
	"math"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
)

// ── The pills ───────────────────────────────────────────────

// pill is the composer's pill button (.pillpick): 28 high, round, a
// hairline rim.
func pill(a *nui.App, c *ui.Context, label string, gold bool) ui.Element {
	k := nui.Tok(c)
	b := ui.ButtonBase(c).Height(28).Padding(0, 10).Gap(6).Radius(14).Border(1, k.Hairline).TextColor(k.Text2).
		MinWidth(0).MaxWidth(280).Shrink(1).Label(label)
	col := k.Hairline
	if gold {
		col = k.Gold.Alpha(.6)
		b.BorderColor(col).TextColor(k.GoldFG)
	}
	if b.Hovered() {
		b.Background(k.Hover).TextColor(k.Text)
	}
	if pageStateOf(a).pillPhone {
		// Tighter inside, so that the model's short name fits beside
		// the mode and effort pills in a phone's width.
		b.Padding(0, 8).Gap(4)
		touchPill(b, col, 28)
	}
	return b
}

// pillPhone is whether the composer is a phone's: its pills take a finger's
// height.

// pillLevel is how many of the composer's pills show their icon alone, by
// the composer's width, in the order their text goes: the program's, the
// mode's, the effort's, then the model's. pillNarrow is level 3 and up
// (the effort's icon alone; options.go).

// pillFold is how many of a phone's pills are in the "…" menu instead of
// the row, from the right: the effort's, then the mode's. A phone's pills
// keep their own width (they are a finger's target each), so a row too
// short for them all, as beside Queue and its chevron while the agent
// works, has fewer rather than pills over each other.

// pillWide is each pill's own width as last laid out, by agent and pill
// ("mode", "effort"): what phoneFold counts with.

// modelLeast is the least of the model's name a phone's row shows before
// a pill folds for it: about five letters.
const modelLeast = 36

// modelRoom is the least width of a phone's program and model pills: the
// logo's pill (47), 6, and the model's (33 around its name; 46 by its
// icon alone, level 4).
func modelRoom(c *ui.Context, p *nui.Page, d *client.SessionDetail, level int) float32 {
	if level >= 4 {
		return 47 + 6 + 46
	}
	_, model := nui.SeatNames(p.App.Workspace(), nui.Seat{Agent: d.Agent, Own: d.Models})
	tw, _ := c.MeasureText(0, ui.Span{Text: model, Size: nui.FSSm})
	return 47 + 6 + 33 + min(tw, modelLeast)
}

// phoneFold is how many pills fold into "…" and the model pill's level
// in a phone's row with room for the pills (0 or less: not laid out yet,
// nothing folds). The model's name shortens first (to modelLeast), then
// the effort folds, then the name goes (the mode is worth more in the row
// than a few letters of it), then the mode folds.
func phoneFold(c *ui.Context, p *nui.Page, d *client.SessionDetail, room float32) (fold, level int) {
	if room <= 0 {
		return 0, 3
	}
	id := d.Agent.ID
	wide := func(name string, guess float32) float32 {
		if w := pageStateOf(p.App).pillWide[id+"/"+name]; w > 0 {
			return w
		}
		return guess
	}
	_, hasEffort := effortText(p, d)
	others := len(client.OtherOptions(d.Options)) > 0
	tries := [][2]int{{0, 3}, {1, 3}, {1, 4}, {2, 4}}
	if bypassOn(p, d) {
		tries = tries[:3] // bypass's pill never folds: the one sign of it
	}
	for _, try := range tries {
		fold, level = try[0], try[1]
		need := modelRoom(c, p, d, level)
		if fold < 2 {
			need += 4 + wide("mode", 45)
		}
		if hasEffort && fold < 1 {
			need += 4 + wide("effort", 45)
		}
		if others || fold >= 2 || fold >= 1 && hasEffort {
			need += 4 + 36 // 44 to touch, 4 of it over the gap either side
		}
		if need <= room {
			break
		}
	}
	return fold, level
}

// pillAt keeps a phone pill at its own width and notes it (pillWide).
func pillAt(a *nui.App, b ui.Element, id, name string) {
	b.Shrink(0)
	if w := b.LayoutBounds().W; w > 0 {
		pageStateOf(a).pillWide[id+"/"+name] = w
	}
}

// pillsCut is whether a composer's row of pills had text cut last frame,
// by agent (for tests: pillsFor leaves none).

// pillsFor is the pill level that fits the composer's row in width (its
// inside; 0 or less is not laid out yet): the least whose texts all show.
// A phone's is 3: the program's logo, the mode's and effort's icons.
func pillsFor(c *ui.Context, p *nui.Page, d *client.SessionDetail, width float32, stopped, working, draft bool) (level, fold int) {
	if p.Phone {
		return 3, 0
	}
	if width <= 0 {
		return 0, 0
	}
	tw := func(s string) float32 {
		x, _ := c.MeasureText(0, ui.Span{Text: s, Size: nui.FSSm})
		return x
	}
	a := d.Agent
	prog, model := nui.SeatNames(p.App.Workspace(), nui.Seat{Agent: a, Own: d.Models})
	_, mode, _ := modeLook(withPending(p.App, a))
	bypass := bypassOn(p, d)
	// The mode pill at its icon: 53; bypass's keeps its words (modePill).
	modeIcon := float32(53)
	if bypass {
		modeIcon = 59 + tw(mode)
	}
	effort, hasEffort := effortText(p, d)
	// Each pill: 10 in (8 compact), 6 between (4), its rim (2), an icon
	// 13 or the logo 14, the chevron 12 (11). The rest of the row: the
	// clip (30, 6 under), Send (32), the spacer, the gaps between (8); the
	// options (28), Resume.
	rest := float32(24 + 32 + 8*4)
	others := len(client.OtherOptions(d.Options)) > 0
	if others {
		rest += 28 + 8
	}
	if working || bgRuns(d) {
		rest += 6 + 8 // the working line's pulsing dot (its words give way)
	}
	if working && draft {
		// Stop (27, 6 before it) beside the dot, and Queue or Steer with
		// its chevron (26, a hairline) instead of the round Send.
		label := nui.T("Queue")
		if workingDelivery(p, d, false) == client.DeliverSteer {
			label = nui.T("Steer")
		}
		rest += 6 + 27 + tw(label) + 22 + 1 + 26 - 32
	}
	if stopped && a.HandedTo != "" {
		rest += tw(nui.HandedOffText(a.HandedToName)) + 24 + 8
	} else if stopped {
		rest += tw(nui.T("Resume")) + 24 + 8
	}
	for level := 0; level < 4; level++ {
		need := rest + 6 // the program and the model, 6 apart
		if level == 0 {
			need += 59 + tw(prog) + 39 + tw(model)
		} else {
			need += 47 + 33 + tw(model) // compact: 8 in, 4 apart
		}
		if level < 2 {
			need += 59 + tw(mode)
		} else {
			need += modeIcon
		}
		if hasEffort {
			need += 8
			if level < 3 {
				need += 59 + tw(effort)
			} else {
				need += 53
			}
		}
		if need+2 <= width { // and a little to spare
			return level, 0
		}
	}
	// The icons alone do not fit either: the effort, then the mode, go
	// into the "…" menu (optionsPill), as on a phone (phoneFold); bypass's
	// pill never does: it is the one sign that nothing asks.
	most := 2
	if bypass {
		most = 1
	}
	for fold = 0; fold < most; fold++ {
		need := rest + 6 + 47 + 46 // the program's logo and the model's, bare
		if fold < 2 {
			need += 8 + modeIcon
		}
		if hasEffort && fold < 1 {
			need += 8 + 53
		}
		if !others && (fold >= 2 || fold >= 1 && hasEffort) {
			need += 28 + 8
		}
		if need+2 <= width {
			return 4, fold
		}
	}
	if bypass {
		// Not even with the effort folded: bypass's pill stays, its gold
		// icon alone (pillBare).
		return pillBare, most
	}
	return 4, most
}

// pillBare is the level past the icons where bypass's pill, too, is its
// icon alone: the narrowest desktop row, which still never folds it.
const pillBare = 5

// bypassOn is whether the conversation's mode is bypass (with a change
// on its way counted).
func bypassOn(p *nui.Page, d *client.SessionDetail) bool {
	return withPending(p.App, d.Agent).Mode == "bypass"
}

// effortText is the effort pill's label (effortPill), and whether it
// shows.
func effortText(p *nui.Page, d *client.SessionDetail) (string, bool) {
	o, ok := client.EffortOption(d.Options)
	if !ok || len(client.EffortLevels(o)) == 0 {
		return "", false
	}
	def := ""
	if w := p.App.Workspace(); w != nil {
		def = w.Defaults[d.Agent.Program].Effort
	}
	cur, known := client.EffortInForce(o, d.Agent.Effort, def)
	if !known {
		return nui.T("Auto"), true
	}
	return nui.AgentChoice(cur.Value, cur.Name), true
}

// touchPill gives a 28 high pill a 44 high touch area without making it look
// bigger: the button is 44 high and paints its outline 8 in from the top
// and the bottom; the row takes the extra back with a negative margin.
func touchPill(b ui.Element, outline ui.Color, h float32) {
	b.Height(44).Border(0, outline).Background(ui.Color{}).Margin(-8, 0).
		Draw(func(p *ui.Painter, r ui.Rect) {
			box := ui.Rect{X: r.X + .5, Y: r.Y + (r.H-h)/2 + .5, W: r.W - 1, H: h - 1}
			p.Stroke(box, outline, h/2, 1)
		})
}

// composerTop is where the composer's card starts, in the window.

// pillOpen is whether a pill's menu shows, by the pill's name; one shows at
// a time.

// pillMenu gives the pill b (inside its Children) a menu that opens above
// the whole composer rather than over its input: the menu hangs from a
// point at the card's top edge, over the pill, and the pill's click opens
// it.
func pillMenu(a *nui.App, c *ui.Context, b ui.Element, name string, build func(m *ui.Menu)) {
	open := pageStateOf(a).pillOpen[name]
	if open == nil {
		open = new(bool)
		pageStateOf(a).pillOpen[name] = open
	}
	if b.Clicked() {
		*open = !*open
	}
	y := float32(0)
	if h := b.Bounds().Y - pageStateOf(a).composerTop; pageStateOf(a).composerTop > 0 && h > 0 && h < 400 {
		y = -h
	}
	look := nui.MenuLook(c, ui.PopoverMenuButtonOptions{At: ui.AnchorTopStart, Self: ui.AnchorBottomStart, Open: open})
	ui.Box(c.Key(name+"-menu")).Absolute().Left(0).Top(y).Size(28, 1).PopoverMenuButton(build, look)
}

// buttonMenu gives the round button b (inside its Children) a menu that
// opens right above it, its right edge on the button's (SPEC §4: the ⋯
// Agent options menu), flipping below only where the window has no room.
// It hangs from a line along the drawn circle's top: on a phone the
// button's touch area is taller than the circle it shows.
func buttonMenu(a *nui.App, c *ui.Context, b ui.Element, name string, build func(m *ui.Menu)) {
	open := pageStateOf(a).pillOpen[name]
	if open == nil {
		open = new(bool)
		pageStateOf(a).pillOpen[name] = open
	}
	if b.Clicked() {
		*open = !*open
	}
	inset := float32(0)
	if h := b.Bounds().H; h > 28 {
		inset = (h - 28) / 2
	}
	look := nui.MenuLook(c, ui.PopoverMenuButtonOptions{At: ui.AnchorTopEnd, Self: ui.AnchorBottomEnd, Open: open})
	ui.Box(c.Key(name+"-menu")).Absolute().Left(0).Right(0).Top(inset).Height(1).PopoverMenuButton(build, look)
}

// modes are the permission modes that ask (approvals.tsx modes); auto and
// bypass, which run without asking, follow apart. Plan is a switch over
// any of them (planItem), not a mode of its own.
var modes = [][3]string{
	{"ask", "Ask before changes", "Changes ask"},
	{"edits", "Auto-allow edits", "Commands still ask"},
}

// planLabel is the plan switch's words.
var planLabel = [3]string{"plan", "Read-only plan", "Changes nothing"}

// autoLine is the auto row's line: it names who decides.
func autoLine(program string) string {
	if program == "claude" {
		return "Claude Code decides what is risky"
	}
	return "Only risky steps ask"
}

// modePill is the permission mode; bypass asks for how long.
func modePill(c *ui.Context, p *nui.Page, a client.Agent, may bool) {
	a = withPending(p.App, a)
	cur := a.Mode
	if cur == "" {
		cur = "ask"
	}
	icon, label, tip := modeLook(a)
	// The row has the model to fit: the icon alone; bypass keeps its
	// words on a desktop, and never folds (pillsFor, phoneFold).
	lv := pageStateOf(p.App).pillLevel
	iconOnly := lv >= 2 && (p.Phone || cur != "bypass" || lv >= pillBare)
	if iconOnly && (cur != "bypass" || lv >= pillBare) {
		tip += " · " + label
	}
	if pageStateOf(p.App).pillFold >= 2 && cur != "bypass" {
		return // in the "…" menu (optionsPill)
	}
	b := pill(p.App, c, label, cur == "bypass").Disabled(!may).Tooltip(tip)
	if p.Phone {
		pillAt(p.App, b, a.ID, "mode")
	}
	b.Children(func() {
		nui.Icon(c, icon, 13)
		if !iconOnly {
			ui.Text(c, label).FontSize(nui.FSSm).SingleLine().Shrink(1)
		}
		nui.Icon(c, "chevron.down", 12)
	})
	if !may {
		return
	}
	b.PopoverMenuButton(modeMenu(p, a), nui.MenuLook(c))
}

// modeMenu is the permission modes' menu: the mode pill's, and a phone's
// "…" menu's when the pill is folded into it. a is the agent with its
// pending mode (withPending, once a frame: a second pass would take the
// pending mode for the Hub's and forget it).
func modeMenu(p *nui.Page, a client.Agent) func(m *ui.Menu) {
	cur := a.Mode
	if cur == "" {
		cur = "ask"
	}
	noAsk := false
	if w := p.Workspace(); w != nil {
		for _, pr := range w.Programs {
			if pr.ID == a.Program && pr.NoAsk {
				noAsk = true
			}
		}
	}
	// Under the plan switch the radio marks the mode beneath it.
	base := cur
	if cur == "plan" {
		base = cmp.Or(a.PlanOver, "edits")
	}
	return func(m *ui.Menu) {
		// A program with no ask-first mode says so here: the mode would
		// otherwise read as a safeguard it is not.
		if noAsk {
			m.Item(nui.T("{0} does not ask before changes. Use it only where that is fine.", a.ProgramName)).Disabled(true)
			m.Separator()
		} else if codexMayNotAsk(a) {
			m.Item(nui.T("Codex sometimes says it cannot write instead of asking.")).Disabled(true)
			m.Separator()
		}
		for _, md := range modes {
			if m.Item(nui.T(md[1])).Radio(base == md[0]).Subtitle(nui.T(md[2])).Chosen() {
				setMode(p, a.ID, md[0], 0)
			}
		}
		// Auto and bypass run without asking: apart, one press away; a
		// time limit is a choice under bypass, not rows of its own.
		m.Separator()
		if m.Item(nui.T("Auto")).Radio(base == "auto").Subtitle(nui.T(autoLine(a.Program))).Chosen() {
			setMode(p, a.ID, "auto", 0)
		}
		if m.Item(nui.Bypass()).Radio(base == "bypass").Subtitle(nui.T("Nothing asks")).Chosen() {
			setMode(p, a.ID, "bypass", 0)
		}
		m.Submenu(nui.T("Bypass for a while"), func(sm *ui.Menu) {
			for _, o := range []struct {
				label string
				min   int
			}{{"30 minutes", 30}, {"2 hours", 120}} {
				if sm.Item(nui.T(o.label)).Chosen() {
					setMode(p, a.ID, "bypass", o.min)
				}
			}
		})
		if cur == "bypass" {
			m.Separator()
			if m.Item(nui.T("Revoke bypass")).Chosen() {
				revokeMode(p, a.ID)
			}
		}
		// The plan switch: on, the agent only reads and plans; off, it
		// goes back to the mode marked above, without asking.
		m.Separator()
		sub := nui.T(planLabel[2])
		if cur == "plan" {
			sub = nui.T("Turn off to go back to {0}", nui.T(modeName(base)))
		}
		if m.Item(nui.T(planLabel[1])).Checked(cur == "plan").Subtitle(sub).Chosen() {
			if cur == "plan" {
				setMode(p, a.ID, client.PlanOff+base, 0)
			} else {
				setMode(p, a.ID, "plan", 0)
			}
		}
	}
}

// modeLook is the mode pill's icon, label and tooltip.
func modeLook(a client.Agent) (icon, label, tip string) {
	cur := a.Mode
	if cur == "" {
		cur = "ask"
	}
	icon, label = "checkmark.shield", nui.T("Ask before changes")
	switch cur {
	case "plan":
		icon = "eye"
	case "edits":
		icon = "code"
	case "auto":
		icon, label = "brain", nui.T("Auto")
	case "bypass":
		icon = "bolt"
	}
	for _, m := range modes {
		if m[0] == cur {
			label = nui.T(m[1])
		}
	}
	tip = nui.T("Permission mode")
	if cur == "plan" {
		label = nui.T(planLabel[1])
		tip = nui.T("Turn off to go back to {0}", nui.T(modeName(cmp.Or(a.PlanOver, "edits"))))
	}
	if cur == "bypass" {
		// One sign of bypass: the mode's own pill, gold, with the minutes
		// left; its menu revokes it.
		label = nui.Bypass()
		if !a.ModeUntil.IsZero() {
			min := int(math.Max(0, math.Ceil(time.Until(a.ModeUntil).Minutes())))
			label += " · " + nui.T("{0} min left", min)
		}
		tip = nui.T("Everything goes ahead without asking.")
	}
	return icon, label, tip
}

// revokeMode ends a time-boxed mode (back to the mode before it), or a
// bypass until revoked (back to ask).
func revokeMode(p *nui.Page, id string) {
	p.App.Do(func(ctx context.Context, s client.Source) error {
		ap, ok := s.(client.SessionAPI)
		if !ok {
			return client.ErrUnsupported
		}
		return ap.RevokeMode(ctx, id)
	}, func() { p.App.Reload("session:" + id) })
}

// pendingMode is a mode chosen in the pill's menu that the Hub has not
// confirmed yet: the pill shows it at once, as the workspace is read
// again only after the Hub answered (seconds over a relay).
type pendingMode struct {
	mode  string
	until time.Time
	at    time.Time
}

// pendingModes are the modes chosen, by session (main thread only).

// withPending is a with the mode chosen for it while the Hub has not
// shown it yet; once it does, or after a while, a is as it was read.
func withPending(app *nui.App, a client.Agent) client.Agent {
	pm, ok := pageStateOf(app).pendingModes[a.ID]
	if !ok {
		return a
	}
	cur := cmp.Or(a.Mode, "ask")
	same := cur == pm.mode && a.ModeUntil.IsZero() == pm.until.IsZero() &&
		(pm.until.IsZero() || a.ModeUntil.Sub(pm.until).Abs() < time.Minute)
	if same || time.Since(pm.at) > 20*time.Second {
		delete(pageStateOf(app).pendingModes, a.ID)
		return a
	}
	a.Mode, a.ModeUntil = pm.mode, pm.until
	return a
}

// modeName is a mode's words.
func modeName(mode string) string {
	switch mode {
	case "auto":
		return "Auto"
	case "bypass":
		return nui.BypassWord
	case "plan":
		return planLabel[1]
	}
	for _, m := range modes {
		if m[0] == mode {
			return m[1]
		}
	}
	return modes[0][1]
}

func setMode(p *nui.Page, id, mode string, minutes int) {
	shown := mode
	if base, ok := strings.CutPrefix(mode, client.PlanOff); ok {
		shown = base // plan off: the mode beneath shows at once
	}
	pm := pendingMode{mode: shown, at: time.Now()}
	if minutes > 0 {
		pm.until = pm.at.Add(time.Duration(minutes) * time.Minute)
	}
	pageStateOf(p.App).pendingModes[id] = pm
	p.App.Do(func(ctx context.Context, s client.Source) error {
		ap, ok := s.(client.SessionAPI)
		if !ok {
			return client.ErrUnsupported
		}
		err := ap.SetMode(ctx, id, mode, minutes)
		if err != nil {
			p.App.Update(func() { delete(pageStateOf(p.App).pendingModes, id) }) // the pill goes back
		}
		return err
	}, func() { p.App.Reload("session:" + id) })
}

// ── The model pill ──────────────────────────────────────────

// modelPill is the agent and its model; it opens the models grouped by
// vendor, with search, each vendor's quota left, and whether a model comes
// from a subscription or a pool. Choosing one of the agent's own models
// switches it in place; any other continues the conversation there (the
// same agent with the full history, or another agent with a summary).
func modelPill(c *ui.Context, p *nui.Page, st *state, d *client.SessionDetail, w *client.Workspace) {
	// The place's program and model, the control the Graph's panel and a
	// workflow step share (nui.SeatPicker).
	if p.Phone {
		// The name shortens to its least and no further (phoneFold
		// makes that room).
		ui.Row(c).MinWidth(modelRoom(c, p, d, pageStateOf(p.App).pillLevel)).Shrink(1).Children(func() { modelSeat(c, p, st, d, w) })
		return
	}
	modelSeat(c, p, st, d, w)
}

func modelSeat(c *ui.Context, p *nui.Page, st *state, d *client.SessionDetail, w *client.Workspace) {
	ch := nui.SeatPicker(c, p, nui.Seat{Agent: d.Agent, Own: d.Models, Busy: d.Busy}, nui.SeatOpts{Pill: true, Compact: pageStateOf(p.App).pillLevel >= 1, Bare: pageStateOf(p.App).pillLevel >= 4,
		Disabled: !nui.Can(w, "full") || handedOff(d), ModelOpen: &st.comp.modelOpen})
	nui.ApplySeat(p.App, d.Agent.ID, ch)
}

// codexMayNotAsk: Codex through its ACP adapter, whose ask-first mode is
// its read-only preset. There a model may run a write in the sandbox and
// say it was denied rather than ask (seen with small models); the
// adapter takes no setting that asks before every command. Paddock's own
// driver asks first (internal/native/codex).
func codexMayNotAsk(a client.Agent) bool { return a.Program == "codex" && a.Driver != "native" }
