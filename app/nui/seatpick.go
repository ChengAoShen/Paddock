package nui

import (
	"context"
	"math"
	"slices"
	"sort"
	"strings"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"paddock/app/client"
)

// The seat picker: a place's program and its model, two choices side by
// side ("Program [Claude Code ▾]  Model [Opus 5.5 ▾]"), the same control
// in a conversation's composer, the Graph's node panel and a workflow
// step's settings. The place stays (name, role, parent, children, queue,
// goal, folder); what changes is the program and the model sitting in it.
//
//	nui.SeatPicker(p, seat, nui.SeatOpts{}, func(ch nui.SeatChange) { nui.ApplySeat(p.App, id, ch) })
//
// The decisions are plain functions, tested apart (seatpick_test.go):
// SeatModels lists the model menu, SeatPickModel and SeatPickProgram say
// what a choice does. A model the program runs in place is set in place;
// any other choice is a hand-off, a new session taking the place. While
// the agent works, a change waits for its turn to end (SeatWaiting), and
// "Switch now" applies it at once.

// Seat is what the picker changes.
type Seat struct {
	Agent client.Agent         // Program, Model, Status, Direct, Only, Driver
	Own   []client.ModelOption // the session's own model rows (SessionDetail.Models); nil when not known
	Busy  bool                 // a turn is running
	// Step: a workflow step's settings, no session: a choice is written
	// into the step (SeatWrite), nothing runs.
	Step bool
}

// SeatModel is a row of the model menu.
type SeatModel struct {
	ID, Name, Icon string
	Hint           string // an automatic group's: what it picks (English)
	Pool           bool   // a pool's model, not the program's own
	Program        string // the program a choice of it runs on
	// Other: Program is not the seat's: choosing it changes the program
	// too ("needs another program").
	Other bool
	// Fresh: a new session takes the place (said on the row, before the
	// click); else the model is set in place.
	Fresh bool
	// Some is how many of the vendor's accounts may use it, when not all.
	Some int
}

// SeatAction is what a choice does.
type SeatAction int

const (
	SeatNothing SeatAction = iota // the seat has it already
	SeatSet                       // the running session switches model in place
	SeatHandoff                   // a new session of Program on Model takes the place
	SeatWrite                     // a step: Program and Model are written into it
)

// SeatChange is a choice's effect.
type SeatChange struct {
	Action         SeatAction
	Program, Model string
	How            string // a hand-off's: full (same program) or history (another)
	// Note says, in a line, that the program could not run the model
	// and falls back to its default (translated).
	Note string
	// Now: apply at once although the agent works (SeatPicker's "Switch
	// now"); else ApplySeat waits for its turn to end.
	Now bool
}

// seatRuns reports whether a session of status is there to switch.
func seatRuns(st client.Status) bool {
	switch st {
	case client.StatusStopped, client.StatusError, client.StatusDone, client.StatusQueued:
		return false
	}
	return true
}

func (s Seat) pooled() bool { return !s.Agent.Direct && s.Agent.Only == "" }

// runnable is what a new session of program runs in the seat: a hand-off
// keeps the seat's way to its models (agentd's FollowMeta), so through the
// pool what program takes of it, on its own sign-in what it reported.
func (s Seat) runnable(w *client.Workspace, program string) []client.ModelInfo {
	if s.pooled() {
		return client.RunnableModels(w, program)
	}
	return client.OwnModels(w, program)
}

// SeatInPlace reports whether running session a switches to model in
// place: a row of its own, the row that runs one of the pool's models
// (client.ModelRowFor), or any pool model for Claude Code and Codex
// through the pool (client.PoolModelInPlace). Any other model is a
// hand-off.
func SeatInPlace(a client.Agent, own []client.ModelOption, model string) bool {
	if !seatRuns(a.Status) {
		return false
	}
	for _, m := range own {
		if m.Value == model {
			return true
		}
	}
	if _, ok := client.ModelRowFor(own, model); ok {
		return true
	}
	if _, ok := client.SameModelRow(own, model); ok && client.PoolModelInPlace(a) {
		return true
	}
	if client.RouteMoves(a, model) {
		return true // started again the other way, the conversation kept
	}
	return client.PoolRef(a.Program, model) && client.PoolModelInPlace(a)
}

// SeatIsCurrent reports whether model is the seat's: its model, or its own
// row of the pool model it runs (claude/claude-opus-5-5 is the opus row).
func SeatIsCurrent(a client.Agent, own []client.ModelOption, model string) bool {
	if model == a.Model {
		return true
	}
	row, ok := client.SameModelRow(own, a.Model)
	return ok && row == model
}

// SeatSameAsRow reports whether an own row is a pool model's name for
// another of the session's own rows (the row Claude Code lists for the
// model it was launched on): the menu shows that model once.
func SeatSameAsRow(own []client.ModelOption, value string) bool {
	row, ok := client.SameModelRow(own, value)
	return ok && row != value
}

// SeatPrograms are the programs a seat can change to: those installed on
// its machine (all installed ones when the machine says nothing), once
// each, the seat's own first.
func SeatPrograms(w *client.Workspace, s Seat) []client.Program {
	if w == nil {
		return nil
	}
	var on map[string]bool
	for _, d := range w.Devices {
		if d.Name == s.Agent.Device && len(d.Programs) > 0 {
			on = map[string]bool{}
			for _, id := range d.Programs {
				on[id] = true
			}
		}
	}
	var out []client.Program
	seen := map[string]bool{}
	for _, p := range w.Programs {
		if !p.Installed || seen[p.ID] || (on != nil && !on[p.ID] && p.ID != s.Agent.Program) {
			continue
		}
		seen[p.ID] = true
		out = append(out, p)
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].ID == s.Agent.Program && out[j].ID != s.Agent.Program })
	return out
}

// SeatProgramLabel is a program's row in the seat's program menu: its
// name, marked when its approvals are not yet tested through the pool.
func SeatProgramLabel(p client.Program) string {
	if client.Experimental(p.ID) {
		return p.Name + " · " + T("Unverified")
	}
	return p.Name
}

// SeatProgramName is a program's name ("Codex" for codex).
func SeatProgramName(w *client.Workspace, id string) string {
	if w != nil {
		for _, p := range w.Programs {
			if p.ID == id && p.Name != "" {
				return p.Name
			}
		}
	}
	return id
}

func programIcon(w *client.Workspace, id string) string {
	if w != nil {
		for _, p := range w.Programs {
			if p.ID == id {
				return p.Icon
			}
		}
	}
	return id
}

// mine is the models the seat's own program runs: a session's own rows
// and the pool's models it takes; a step's every model its program runs.
func (s Seat) mine(w *client.Workspace) []SeatModel {
	a := s.Agent
	var out []SeatModel
	seen := map[string]bool{}
	add := func(m SeatModel) {
		if m.ID == "" || seen[m.ID] {
			return
		}
		seen[m.ID] = true
		m.Program = a.Program
		if !s.Step {
			m.Fresh = !SeatIsCurrent(a, s.Own, m.ID) && !SeatInPlace(a, s.Own, m.ID)
		}
		if n, of := client.ModelAccounts(w, m.ID); n > 0 && n < of {
			m.Some = n
		}
		out = append(out, m)
	}
	iconOf := func(id string) string {
		if w != nil {
			for _, m := range w.Models {
				if m.ID == id {
					return m.Icon
				}
			}
		}
		return ""
	}
	if s.Step {
		for _, m := range client.RunnableModels(w, a.Program) {
			add(SeatModel{ID: m.ID, Name: m.ID, Icon: m.Icon, Hint: m.Hint, Pool: m.Group})
		}
		return out
	}
	for _, m := range s.Own {
		pool := strings.HasPrefix(m.Value, "group/")
		if pool && !s.pooled() || SeatSameAsRow(s.Own, m.Value) {
			continue
		}
		name := ProgramModelName(m.Name)
		if name == "" {
			name = m.Value
		}
		icon := iconOf(m.Value)
		if icon == "" && !pool {
			icon = a.Icon
		}
		add(SeatModel{ID: m.Value, Name: name, Icon: icon, Hint: client.AutomaticHints[m.Value], Pool: pool})
	}
	for _, m := range client.PoolModelsFor(w, a.Program, s.pooled() || client.RoutesByModel(a.Program)) {
		if _, same := client.SameModelRow(s.Own, m.ID); same {
			continue // its own row of that model is the one choice (F1)
		}
		add(SeatModel{ID: m.ID, Name: m.ID, Icon: m.Icon, Hint: m.Hint, Pool: m.Group})
	}
	return out
}

// SeatRuns reports whether program can run model in the seat: the seat's
// own program what SeatModels lists first, another what it runs for a new
// session (client.RunnableModels). "" (a program's own default) any.
func SeatRuns(w *client.Workspace, s Seat, program, model string) bool {
	if model == "" {
		return true
	}
	if program == s.Agent.Program {
		if SeatIsCurrent(s.Agent, s.Own, model) {
			return true
		}
		for _, m := range s.mine(w) {
			if m.ID == model {
				return true
			}
		}
		return false
	}
	for _, m := range s.runnable(w, program) {
		if m.ID == model {
			return true
		}
	}
	return false
}

// SeatModels is the model menu: first what the seat's program runs, then
// (Other) what only another program runs, each with the program a choice
// of it moves to.
func SeatModels(w *client.Workspace, s Seat) []SeatModel {
	out := s.mine(w)
	seen := map[string]bool{}
	for _, m := range out {
		seen[m.ID] = true
	}
	progs := SeatPrograms(w, s)
	others := func(id string) []client.ModelInfo { return s.runnable(w, id) }
	runs := map[string]map[string]bool{}
	can := func(prog, id string) bool {
		if runs[prog] == nil {
			runs[prog] = map[string]bool{}
			for _, m := range others(prog) {
				runs[prog][m.ID] = true
			}
		}
		return runs[prog][id]
	}
	// The program a model moves to: the one of its vendor, else the
	// first that runs it.
	progFor := func(m client.ModelInfo) string {
		for _, p := range progs {
			if p.ID != s.Agent.Program && p.Icon == m.Icon && can(p.ID, m.ID) {
				return p.ID
			}
		}
		for _, p := range progs {
			if p.ID != s.Agent.Program && can(p.ID, m.ID) {
				return p.ID
			}
		}
		return ""
	}
	addOther := func(m client.ModelInfo, prog string) {
		if prog == "" || seen[m.ID] || strings.HasPrefix(m.ID, "group/") {
			return // a pool's group is a way of routing, no model to move for
		}
		if _, same := client.SameModelRow(s.Own, m.ID); same && !s.Step {
			return
		}
		seen[m.ID] = true
		out = append(out, SeatModel{ID: m.ID, Name: m.ID, Icon: m.Icon, Hint: m.Hint, Pool: m.Group, Program: prog, Other: true, Fresh: !s.Step})
	}
	if w != nil {
		for _, m := range w.Models {
			addOther(m, progFor(m))
		}
	}
	for _, p := range progs {
		if p.ID == s.Agent.Program {
			continue
		}
		for _, m := range client.OwnModels(w, p.ID) {
			if can(p.ID, m.ID) {
				addOther(m, p.ID)
			}
		}
	}
	return out
}

// SeatPickModel is what choosing m does.
func SeatPickModel(s Seat, m SeatModel) SeatChange {
	a := s.Agent
	prog := m.Program
	if prog == "" {
		prog = a.Program
	}
	if s.Step {
		if prog == a.Program && m.ID == a.Model {
			return SeatChange{}
		}
		return SeatChange{Action: SeatWrite, Program: prog, Model: m.ID}
	}
	if prog == a.Program && SeatIsCurrent(a, s.Own, m.ID) {
		return SeatChange{}
	}
	if prog == a.Program && SeatInPlace(a, s.Own, m.ID) {
		return SeatChange{Action: SeatSet, Program: prog, Model: m.ID}
	}
	how := "full"
	if prog != a.Program {
		// Another program gets the conversation as context, no summary
		// written by a model: a hand-off spends no request (F6).
		how = "history"
	}
	return SeatChange{Action: SeatHandoff, Program: prog, Model: m.ID, How: how}
}

// SeatPickProgram is what choosing program prog does: its model stays when
// prog runs it (by the pool's name of an own row too), else prog starts on
// its default, and Note says so.
func SeatPickProgram(w *client.Workspace, s Seat, prog string) SeatChange {
	a := s.Agent
	if prog == "" || prog == a.Program {
		return SeatChange{}
	}
	ch := SeatChange{Action: SeatHandoff, Program: prog, How: "history"}
	if s.Step {
		ch = SeatChange{Action: SeatWrite, Program: prog}
	}
	keep := ""
	if SeatRuns(w, s, prog, a.Model) {
		keep = a.Model
	} else if ref := seatPoolRef(w, a.Program, s.Own, a.Model); ref != "" && SeatRuns(w, s, prog, ref) {
		keep = ref
	}
	if keep != "" || a.Model == "" {
		ch.Model = keep
		return ch
	}
	if w != nil {
		ch.Model = w.Defaults[prog].Model
	}
	def := ch.Model
	if def == "" {
		def = T("agent's own model")
	}
	ch.Note = T("{0} cannot run {1}: it starts on {2}.", SeatProgramName(w, prog), client.ModelLabel(s.Own, a.Model), def)
	return ch
}

// seatPoolRef is the pool's name of an own row ("claude/claude-opus-5-5"
// for Claude Code's opus row), which other programs may run.
func seatPoolRef(w *client.Workspace, program string, own []client.ModelOption, model string) string {
	if w == nil || model == "" || client.PoolRef(program, model) {
		return ""
	}
	for _, m := range w.Models {
		if row, ok := client.SameModelRow(own, m.ID); ok && row == model {
			return m.ID
		}
	}
	return ""
}

// ── Waiting for the turn to end ─────────────────────────────

// seatWait is a change waiting for its session's turn to end.
type seatWait struct {
	app *App
	ch  SeatChange
}

// seatWaits are by session id; seatWaitsN is told of each change of them.
var (
	seatWaits  = map[string]seatWait{}
	seatWaitsN = ui.NewSignal(0)
)

func setSeatWait(id string, x seatWait) {
	seatWaits[id] = x
	seatWaitsN.Update(func(n int) int { return n + 1 })
}

// SeatWaiting is the change waiting for session id's turn to end, if any.
// Followed in a binding.
func SeatWaiting(id string) (SeatChange, bool) {
	seatWaitsN.Get()
	x, ok := seatWaits[id]
	return x.ch, ok
}

// CancelSeatWait drops session id's waiting change.
func CancelSeatWait(id string) {
	if _, ok := seatWaits[id]; ok {
		delete(seatWaits, id)
		seatWaitsN.Update(func(n int) int { return n + 1 })
	}
}

func init() {
	OnWorkspace(func(a *App, w *client.Workspace) {
		for id, x := range seatWaits {
			if x.app != a {
				continue
			}
			var st client.Status
			found := false
			for _, ag := range w.Agents {
				if ag.ID == id {
					st, found = ag.Status, true
				}
			}
			if found && (st == client.StatusRunning || st == client.StatusStarting || st == client.StatusWaiting) {
				continue // its turn goes on
			}
			CancelSeatWait(id)
			if found {
				x.ch.Now = true
				ApplySeat(a, id, x.ch)
			}
		}
	})
}

// seatWorking reports whether the seat's agent is in a turn.
func seatWorking(s Seat) bool {
	st := s.Agent.Status
	return s.Busy || st == client.StatusRunning || st == client.StatusStarting
}

// ApplySeat makes change ch of session id: in place, or a hand-off whose
// new session takes the place (the window showing the old one goes to
// it). A change made while the agent works waits for its turn to end
// unless ch.Now. Nothing for SeatNothing and SeatWrite (the caller's).
func ApplySeat(a *App, id string, ch SeatChange) {
	if ch.Action != SeatSet && ch.Action != SeatHandoff {
		return
	}
	if ch.Note != "" {
		a.Toast(ch.Note)
	}
	var from client.Agent
	if w := a.Workspace(); w != nil {
		for _, ag := range w.Agents {
			if ag.ID == id {
				from = ag
			}
		}
	}
	if !ch.Now {
		working := false
		if w := a.Workspace(); w != nil {
			for _, ag := range w.Agents {
				if ag.ID == id {
					working = seatWorking(Seat{Agent: ag})
				}
			}
		}
		if working {
			setSeatWait(id, seatWait{app: a, ch: ch})
			return
		}
	}
	CancelSeatWait(id)
	switch ch.Action {
	case SeatSet:
		a.Do(func(ctx context.Context, s client.Source) error {
			co, ok := s.(client.SessionAPI)
			if !ok {
				return client.ErrUnsupported
			}
			return co.SetConfig(ctx, id, "model", ch.Model)
		}, func() { a.Reload("session:" + id) })
	case SeatHandoff:
		var nid string
		a.Do(func(ctx context.Context, s client.Source) error {
			t, ok := s.(client.TeamAPI)
			if !ok {
				return client.ErrUnsupported
			}
			var err error
			nid, err = t.Handoff(ctx, id, client.HandoffInput{Agent: ch.Program, Model: ch.Model, How: ch.How})
			return err
		}, func() {
			// The place's new session where the old one showed.
			if nid != "" && a.Router.Path() == "/session/"+id {
				a.Router.Replace("/session/" + nid)
			}
			if nid != "" {
				a.Toast(SeatHandoffSaid(a.Workspace(), from, ch))
			}
		})
	}
}

// SeatHandoffSaid is what a person is told once a hand-off of session
// from is made, three things in one line: who has the conversation now
// (the program, and its model when one was chosen), how much of it went
// along (the whole of it, or its transcript as context), and where the
// session they were in went (stopped, kept under the new one to read).
func SeatHandoffSaid(w *client.Workspace, from client.Agent, ch SeatChange) string {
	prog := ch.Program
	if prog == "" {
		prog = from.Program
	}
	to := SeatProgramName(w, prog)
	if ch.Model != "" {
		to = T("{0}, model {1}", to, client.ModelLabel(nil, ch.Model))
	}
	carried := T("the whole conversation went along")
	if ch.How == "history" || prog != from.Program {
		// Another program cannot load this one's conversation: it gets
		// the transcript as context with the next message.
		carried = T("the transcript went along as context, without a summary")
	} else if ch.How == "summary" {
		carried = T("a summary of the conversation went along")
	}
	return T("Handed to {0}: {1}. The earlier session is stopped and kept under the new one as history.", to, carried)
}

// ── The control ─────────────────────────────────────────────

// SeatOpts shape the picker.
type SeatOpts struct {
	// Pill: the composer's pills (28 high, round), the labels left out;
	// Compact as well: the program by its logo alone; Bare too: the model
	// by an icon alone (the composer decides by its width).
	Pill, Compact, Bare bool
	// Fill: the two share the width given (a form's cells); Stack: one
	// above the other, each the width given (a narrow panel).
	Fill, Stack bool
	Disabled    bool
	// ModelOpen, when given, is the model menu's open state (the
	// composer keeps its popups' state).
	ModelOpen *ui.Signal[bool]
}

// SeatPicker draws the program and the model of seat (followed) side by
// side; pick runs with the change chosen, never SeatNothing. For a session
// pass it to ApplySeat; for a step write its Program and Model.
func SeatPicker(p *Page, seat func() Seat, o SeatOpts, pick func(SeatChange)) ui.Element {
	k := Tok()
	open := o.ModelOpen
	if open == nil {
		open = ui.NewSignal(false)
	}
	choose := seatChooser(p, seat, pick)
	names := ui.NewMemo(func() [3]string {
		w, s := p.Workspace(), seat()
		prog, model := SeatNames(w, s)
		icon := s.Agent.Icon
		if icon == "" {
			icon = programIcon(w, s.Agent.Program)
		}
		return [3]string{prog, model, icon}
	})
	prog, model := func() string { return names.Get()[0] }, func() string { return names.Get()[1] }
	button := func() ui.Element {
		b := ui.ButtonBase().Style(style.Gap(6), style.MinWidth(0), style.Shrink(1), style.FontSize(FSSm), style.Hover(style.Background(k.Hover), style.TextColor(k.Text))).Disabled(o.Disabled)
		if o.Pill {
			b.Style(style.Height(28), style.Padding(0, 10), style.Radius(14), style.BorderWidth(1), style.BorderColor(k.Hairline), style.TextColor(k.Text2), style.MaxWidth(240))
			if o.Compact {
				b.Style(style.Padding(0, 8), style.Gap(4))
			}
		} else {
			b.Style(style.Height(32), style.Padding(0, 10), style.Radius(RBtn), style.Background(k.FieldBG), style.BorderWidth(1), style.BorderColor(k.FieldBorder), style.TextColor(k.Text))
		}
		if o.Fill {
			b.Style(style.Grow(1), style.Basis(0), style.Justify(style.Start))
		}
		if o.Stack {
			b.Style(style.Justify(style.Start), style.MaxWidth(1e5))
		}
		return b
	}
	word := func(label string) {
		if !o.Pill {
			ui.Text(label).Style(style.TextColor(k.Text3), style.SingleLine(true), style.NoShrink(true))
		}
	}
	name := func(text func() string) {
		t := ui.Text(text).Style(style.SingleLine(true), style.Shrink(1), style.MinWidth(0))
		if o.Fill || o.Stack {
			t.Style(style.Grow(1))
		}
	}
	chevron := func() { Icon("chevron.down", 11).Style(style.TextColor(k.Text3)) }
	row := ui.Row().Style(style.Gap(6), style.Align(style.Center), style.MinWidth(0))
	if o.Stack {
		row.Style(style.Direction(style.Vertical), style.Align(style.Stretch))
	}
	if o.Fill {
		row.Style(style.Grow(1))
	}
	row.Children(func() {
		// The program: a menu of the programs installed there.
		MenuButton(button().Label(T("Program")).Tooltip(func() string {
			if o.Compact {
				return T("Program") + " · " + prog()
			}
			return T("Program")
		}).Children(func() {
			word(T("Program"))
			ui.DynamicOn(func() [2]string { n := names.Get(); return [2]string{n[2], n[0]} }, func(n [2]string) { Logo(n[0], n[1], 14) })
			if !o.Compact {
				name(prog)
			}
			chevron()
		}), func(m *Menu) {
			SeatProgramItems(p, m, seat, pick)
		})
		// The model: what the program runs, then what needs another.
		tip := func() string {
			if o.Pill {
				return prog() + " · " + model() // the seat in full, for reading aloud
			}
			return T("Model")
		}
		mb := button().Label(tip).Tooltip(tip).Style(style.When(open, style.Background(k.Hover))).Children(func() {
			word(T("Model"))
			if o.Bare {
				Icon("cpu", 13)
			} else {
				name(model)
			}
			chevron()
		}).OnClick(func() { flip(open) })
		ui.PopoverBase(mb, open, func(panel ui.Element) {
			MenuGlass(panel).Style(style.Width(340), style.MaxHeight(480), style.Padding(6), style.Gap(2))
			SeatMenu(p.Workspace, seat, func(m SeatModel) {
				open.Set(false)
				choose(SeatPickModel(seat(), m))
			})
		}, ui.Placement{Offset: 6, EdgeMargin: popEdge})
	})
	SeatWaitRow(p, seat)
	return row
}

// seatChooser is what runs with a change chosen: pick, never with
// SeatNothing, and what the person is told of it.
func seatChooser(p *Page, seat func() Seat, pick func(SeatChange)) func(SeatChange) {
	return func(ch SeatChange) {
		s := seat()
		switch {
		case ch.Action == SeatNothing:
			return
		case ch.Action == SeatWrite:
			if ch.Note != "" {
				p.App.Toast(ch.Note)
			}
		}
		pick(ch)
		if (ch.Action == SeatHandoff || ch.Action == SeatSet) && seatWorking(s) {
			// It applies when the turn ends (ApplySeat), unless now.
			p.App.ToastAction(T("Switches when this turn ends."), T("Switch now"), func() {
				ch.Now = true
				ApplySeat(p.App, s.Agent.ID, ch)
			})
		}
	}
}

// SeatProgramItems are the programs installed where seat runs, as a menu's
// items.
func SeatProgramItems(p *Page, m *Menu, seat func() Seat, pick func(SeatChange)) {
	w, s := p.Workspace(), seat()
	for _, pr := range SeatPrograms(w, s) {
		m.Item(SeatProgramLabel(pr)).Checked(pr.ID == s.Agent.Program).OnClick(func() { seatChooser(p, seat, pick)(SeatPickProgram(p.Workspace(), seat(), pr.ID)) })
	}
}

// SeatModelSheet is the model menu as a phone's sheet, while open.
func SeatModelSheet(p *Page, open *ui.Signal[bool], seat func() Seat, pick func(SeatChange)) {
	size := ui.Current().Size()
	GuardDialog(open, func(backdrop, panel ui.Element, done func()) {
		panel.Label(T("Model"))
		PhoneSheet(backdrop, panel)
		SheetHandle()
		SheetHead(func() string { return T("Model") }, done)
		ui.Column().Style(style.Padding(0, 12, 12, 12), style.Gap(4), style.MinHeight(0), style.Height(func() float32 { return size.Get().Height * .6 }), style.Shrink(1)).Children(func() {
			SeatMenu(p.Workspace, seat, func(m SeatModel) {
				done()
				seatChooser(p, seat, pick)(SeatPickModel(seat(), m))
			})
		})
	})
}

// SeatWaitRow says the change of a session's seat that waits for its turn to
// end; nothing while none does.
func SeatWaitRow(p *Page, seat func() Seat) {
	ui.DynamicOn(func() SeatChange {
		if s := seat(); !s.Step && s.Agent.ID != "" {
			ch, _ := SeatWaiting(s.Agent.ID)
			return ch
		}
		return SeatChange{}
	}, func(ch SeatChange) {
		if ch.Action != SeatNothing {
			seatWaitLine(p, ui.Untrack(seat).Agent.ID, ch)
		}
	})
}

// SeatNames are the names the picker shows for seat s: its program's and
// its model's.
func SeatNames(w *client.Workspace, s Seat) (prog, model string) {
	a := s.Agent
	prog = a.ProgramName
	if prog == "" {
		prog = SeatProgramName(w, a.Program)
	}
	if prog == "" {
		prog = T("Agent program")
	}
	model = ProgramModelName(client.ModelLabel(s.Own, a.Model))
	if model == "" {
		model = T("agent's own model")
	}
	return prog, model
}

// seatWaitLine says what waits for the turn to end, with Switch now and
// Cancel.
func seatWaitLine(p *Page, id string, ch SeatChange) {
	what := SeatProgramName(p.App.ws.Peek(), ch.Program)
	if ch.Model != "" {
		what += " · " + client.ModelLabel(nil, ch.Model)
	}
	btn := func(label string) ui.Element {
		b := Btn(label, "", BtnGhost, BtnXs)
		if p.Phone {
			b.Style(style.Height(PhoneTap))
		}
		return b
	}
	ui.Row().Style(style.Gap(6), style.Align(style.Center), style.MinWidth(0)).Children(func() {
		Faint(T("After this turn: {0}", what)).Style(style.SingleLine(true), style.Shrink(1), style.MinWidth(0))
		btn(T("Switch now")).OnClick(func() {
			ch.Now = true
			ApplySeat(p.App, id, ch)
		})
		btn(T("Cancel")).OnClick(func() { CancelSeatWait(id) })
	})
}

// seatRow is a row of the model menu: a group's head, or a model.
type seatRow struct {
	Key, Head, Right string
	SeatModel
	Icon2, Line string // its icon's key; the small line under it
	On, Pooled  bool
}

// seatRows are the menu's rows for the query q: what the program runs, by
// vendor (its own first, the pools after), each with its quota left; then
// what needs another program, under a quiet label. One list: Claude Code
// and Codex reach every model through the pool (0.0.23).
func seatRows(w *client.Workspace, s Seat, q string) []seatRow {
	a := s.Agent
	type group struct {
		key   string
		items []SeatModel
	}
	var groups []*group
	byKey := map[string]*group{}
	var other []SeatModel
	for _, m := range SeatModels(w, s) {
		if !seatMatch(q, m.Name, m.ID, client.ModelLabel(nil, m.ID), seatVendor(w, m.Icon), SeatProgramName(w, m.Program)) {
			continue
		}
		if m.Other {
			other = append(other, m)
			continue
		}
		key := m.Icon
		switch {
		case client.IsAutomaticGroup(m.ID) || m.Hint != "":
			key = "automatic"
		case m.Pool:
			key = "group"
		case key == "":
			key = "other"
		}
		g := byKey[key]
		if g == nil {
			g = &group{key: key}
			byKey[key] = g
			groups = append(groups, g)
		}
		g.items = append(g.items, m)
	}
	first := a.ModelIcon
	if first == "" {
		first = a.Icon
	}
	rank := func(g *group) int {
		switch g.key {
		case "automatic":
			return -1
		case first:
			return 0
		case "group":
			return 2
		}
		return 1
	}
	sort.SliceStable(groups, func(i, j int) bool { return rank(groups[i]) < rank(groups[j]) })
	var rows []seatRow
	add := func(key string, m SeatModel) {
		r := seatRow{Key: key, SeatModel: m, On: !m.Other && SeatIsCurrent(a, s.Own, m.ID), Pooled: m.Pool || client.PoolRef(m.Program, m.ID)}
		switch {
		case m.Other:
			r.Icon2 = programIcon(w, m.Program)
		case !m.Pool:
			r.Icon2 = m.Icon
		}
		if m.Hint != "" {
			r.Line = T(m.Hint)
		}
		if m.Fresh {
			r.Line = seatFreshHint(w, m.Program, a.Program)
		}
		rows = append(rows, r)
	}
	for _, g := range groups {
		head := seatRow{Key: "h:" + g.key, Head: seatVendor(w, g.key)}
		switch g.key {
		case "group":
			head.Head = T("Pools")
		case "automatic":
			head.Head = T("Automatic")
		default:
			head.Right = seatQuota(w, g.key)
		}
		rows = append(rows, head)
		for _, m := range g.items {
			add(g.key+"/"+m.ID, m)
		}
	}
	if len(other) > 0 {
		rows = append(rows, seatRow{Key: "h:other-programs", Head: T("Needs another program")})
		for _, m := range other {
			add("o/"+m.Program+"/"+m.ID, m)
		}
	}
	return rows
}

// SeatMenu is the model menu's content: a search box over the rows; pick
// runs with the one chosen.
func SeatMenu(ws func() *client.Workspace, seat func() Seat, pick func(SeatModel)) {
	k := Tok()
	query := ui.NewSignal("")
	// A finger's sizes on a phone, whose keyboard waits to be asked for.
	phone := ui.Untrack(PhoneWidth())
	h, fs := float32(32), float32(FSSm)
	if phone {
		h, fs = PhoneTap, 15
	}
	ui.Row().Style(style.Height(h), style.Padding(0, 8), style.Gap(6), style.Radius(RBtn), style.Background(k.Well), style.NoShrink(true)).Children(func() {
		Icon("search", 13).Style(style.TextColor(k.Text3))
		in := ui.TextInputBase(query).Placeholder(T("Search models"))
		if !phone {
			in.AutoFocus()
		}
		in.Style(style.Grow(1), style.FontSize(fs), style.CaretColor(k.Accent)).Label(T("Search models"))
	})
	rows := ui.NewMemoFunc(func() []seatRow { return seatRows(ws(), seat(), strings.ToLower(strings.TrimSpace(query.Get()))) }, slices.Equal[[]seatRow])
	Scroll().Style(style.Shrink(1), style.MinHeight(0)).Children(func() {
		ui.For(rows, func(r seatRow) string { return r.Key }, func(r seatRow) {
			if r.Head != "" {
				ui.Row().Style(style.Padding(8, 10, 4, 10), style.FontSize(FSXs), style.TextColor(k.Text3)).Children(func() {
					ui.Text(r.Head).Style(style.FontWeight(600), style.Grow(1))
					ui.Text(r.Right)
				})
				return
			}
			ui.ButtonBase().Style(listRow, style.When(phone, style.MinHeight(PhoneTap), style.FontSize(fs)), style.When(r.On, style.FontWeight(600))).Label(r.Name).Children(func() {
				ui.Box().Style(style.Width(16), style.NoShrink(true), style.TextColor(k.AccentInk)).Children(func() {
					if r.On {
						Icon("check", 13)
					}
				})
				if r.Pool && !r.Other {
					Icon("people", 14)
				} else {
					Logo(r.Icon2, "", 14)
				}
				ui.Column().Style(style.Grow(1), style.Shrink(1), style.MinWidth(0)).Children(func() {
					ui.Text(r.Name).Style(style.SingleLine(true))
					if r.Line != "" {
						ui.Text(r.Line).Style(style.FontSize(FS2xs), style.FontWeight(400), style.TextColor(k.Text3), style.SingleLine(true))
					}
				})
				from, fg, bg := T("Subscription"), k.Text3, k.Well
				if r.Pooled {
					from, fg, bg = T("Pool"), k.AccentInk, k.AccentSoft
				}
				switch {
				case r.Some == 1:
					from = T("1 account has it")
				case r.Some > 1:
					from = T("{0} accounts have it", r.Some)
				}
				ui.Text(from).Style(style.FontSize(FS2xs), style.FontWeight(400), style.TextColor(fg), style.Padding(1, 6), style.Radius(6), style.Background(bg), style.NoShrink(true))
			}).OnClick(func() { pick(r.SeatModel) })
		})
		ui.Show(func() bool { return len(rows.Get()) == 0 }, func() {
			ui.Text(T("No matches")).Style(style.FontSize(FSSm), style.TextColor(k.Text3), style.Padding(10))
		})
	})
}

// seatMatch reports whether every word of the query q starts a word of
// the row's texts, the separators of model ids (- _ . / :) and the case aside:
// "Sonnet 4.6" finds claude/claude-sonnet-4-6 as well as a program's own
// "Claude Sonnet 4.6", "gpt 6" every gpt-6 the pool has. An empty q
// matches all.
func seatMatch(q string, texts ...string) bool {
	words := seatWords(q)
	if len(words) == 0 {
		return true
	}
	hay := " " + strings.Join(seatWords(strings.Join(texts, " ")), " ") + " "
	for _, w := range words {
		// A word in Chinese (no spaces between words) may sit anywhere:
		// "池" finds "团队池", as the search did before.
		if !strings.Contains(hay, " "+w) && (!seatWide(w) || !strings.Contains(hay, w)) {
			return false
		}
	}
	return true
}

// seatWide reports whether w has a letter outside ASCII (Chinese, say).
func seatWide(w string) bool {
	for _, r := range w {
		if r > 0x7f {
			return true
		}
	}
	return false
}

// seatWords is s in lower case, split at spaces and the separators of
// model ids.
func seatWords(s string) []string {
	return strings.FieldsFunc(strings.ToLower(s), func(r rune) bool {
		return r == ' ' || r == '-' || r == '_' || r == '.' || r == '/' || r == ':' || r == '(' || r == ')' || r == '·' || r == '\t'
	})
}

// seatFreshHint is the small print of a model row that needs a new
// session: on the same program, or on the one that runs the model.
func seatFreshHint(w *client.Workspace, prog, own string) string {
	if prog != own && prog != "" {
		return T("New {0} conversation takes over", SeatProgramName(w, prog))
	}
	return T("New conversation takes over")
}

// modelVendors are the vendors' names as they write them, by icon key.
var modelVendors = map[string]string{"claude": "Claude", "openai": "OpenAI", "deepseek": "DeepSeek", "minimax": "MiniMax",
	"gemini": "Gemini", "kimi": "Kimi", "moonshot": "Moonshot", "qwen": "Qwen", "zhipu": "Zhipu", "xai": "xAI", "grok": "Grok"}

// seatVendor names a vendor's icon key: a program's name, else an
// account's provider.
func seatVendor(w *client.Workspace, icon string) string {
	if w != nil {
		for _, pr := range w.Programs {
			if pr.Icon == icon {
				return pr.Name
			}
		}
	}
	if n, ok := modelVendors[icon]; ok {
		return n
	}
	if w != nil {
		for _, ac := range w.Accounts {
			if ac.Icon == icon && ac.Provider != "" {
				icon = ac.Provider
			}
		}
	}
	if icon == "other" {
		return T("Other")
	}
	if icon != "" {
		return strings.ToUpper(icon[:1]) + icon[1:]
	}
	return icon
}

// seatQuota is what is left of a vendor's accounts: the best window.
func seatQuota(w *client.Workspace, icon string) string {
	if w == nil {
		return ""
	}
	left, any := 0.0, false
	for _, ac := range w.Accounts {
		if ac.Icon != icon || len(ac.Windows) == 0 {
			continue
		}
		used := 0.0
		for _, wd := range ac.Windows {
			used = math.Max(used, wd.UsedPercent)
		}
		left, any = math.Max(left, 100-used), true
	}
	if !any {
		return ""
	}
	return T("{0}% left", int(math.Max(0, math.Round(left))))
}
