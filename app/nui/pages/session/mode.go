package session

import (
	"cmp"
	"context"
	"maps"
	"math"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
)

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

// codexMayNotAsk: Codex through its ACP adapter, whose ask-first mode is
// its read-only preset. There a model may run a write in the sandbox and
// say it was denied rather than ask (seen with small models); the
// adapter takes no setting that asks before every command. Paddock's own
// driver asks first (internal/native/codex).
func codexMayNotAsk(a client.Agent) bool { return a.Program == "codex" && a.Driver != "native" }

// pendingMode is a mode chosen in the pill's menu that the Hub has not
// confirmed yet: the pill shows it at once, as the workspace is read
// again only after the Hub answered (seconds over a relay).
type pendingMode struct {
	mode  string
	until time.Time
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

// modeLook is the mode pill's icon, label and tooltip.
func modeLook(a client.Agent) (icon, label, tip string) {
	cur := a.Mode
	if cur == "" {
		cur = "ask"
	}
	// The start pickers' icons (nui.PermModes): a raised hand for ask, an
	// open lock for bypass (not a bolt, which reads as a fast mode).
	pm := nui.PermModeOf(cur)
	icon, label = pm.Icon, nui.T("Ask before changes")
	if cur == "auto" {
		label = nui.T("Auto")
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

// modeAgent is the conversation's agent with the mode chosen for it while
// the Hub has not shown it yet, followed.
func (cv *convo) modeAgent() client.Agent { return withPending(cv.app, cv.d().Agent) }

// withPending is a with the mode chosen for it (followed), as the workspace
// is read again only after the Hub answered (seconds over a relay).
func withPending(app *nui.App, a client.Agent) client.Agent {
	if pm, ok := pageStateOf(app).pending.Get()[a.ID]; ok {
		a.Mode, a.ModeUntil = pm.mode, pm.until
	}
	return a
}

// shows says that the Hub's a has the mode chosen now.
func (pm pendingMode) shows(a client.Agent) bool {
	return cmp.Or(a.Mode, "ask") == pm.mode && a.ModeUntil.IsZero() == pm.until.IsZero() &&
		(pm.until.IsZero() || a.ModeUntil.Sub(pm.until).Abs() < time.Minute)
}

// setPending notes the mode chosen for session id, or forgets it (nil).
func setPending(app *nui.App, id string, pm *pendingMode) {
	pageStateOf(app).pending.Update(func(m map[string]pendingMode) map[string]pendingMode {
		m = maps.Clone(m)
		if pm == nil {
			delete(m, id)
		} else {
			m[id] = *pm
		}
		return m
	})
}

// modePill is the permission mode; its menu has the modes, bypass for a
// while, and the plan switch.
func (cv *convo) modePill(look *ui.Memo[pillLook]) {
	type face struct {
		icon, label, tip string
		gold, short      bool
	}
	// Once the Hub shows the mode chosen, its word is the one said.
	ui.Watch(func() bool {
		pm, ok := pageStateOf(cv.app).pending.Get()[cv.id]
		return ok && pm.shows(cv.d().Agent)
	}, func(on, _ bool) {
		if on {
			setPending(cv.app, cv.id, nil)
		}
	})
	ui.DynamicOn(func() face {
		l, a := look.Get(), cv.modeAgent()
		if l.noMode {
			return face{}
		}
		icon, label, tip := modeLook(a)
		if l.mode {
			tip += " · " + label
		}
		return face{icon, label, tip, a.Mode == "bypass", l.mode}
	}, func(f face) {
		if f.icon == "" {
			return // in the "…" menu (optionsPill)
		}
		nui.MenuButton(cv.pill(f.label, f.gold).Tooltip(f.tip).Children(pillFace(f.icon, f.label, f.short)), cv.modeMenu)
	})
}

// modeMenu is the permission modes' menu: the mode pill's, and the "…"
// menu's when the pill is folded into it.
func (cv *convo) modeMenu(m *nui.Menu) {
	a := cv.modeAgent()
	cur := cmp.Or(a.Mode, "ask")
	noAsk := false
	if w := cv.w(); w != nil {
		noAsk = slices.ContainsFunc(w.Programs, func(pr client.Program) bool { return pr.ID == a.Program && pr.NoAsk })
	}
	// Under the plan switch the radio marks the mode beneath it.
	base := cur
	if cur == "plan" {
		base = cmp.Or(a.PlanOver, "edits")
	}
	// A program with no ask-first mode says so here: the mode would
	// otherwise read as a safeguard it is not.
	switch {
	case noAsk:
		m.Item(nui.T("{0} does not ask before changes. Use it only where that is fine.", a.ProgramName)).Disabled(true)
		m.Separator()
	case codexMayNotAsk(a):
		m.Item(nui.T("Codex sometimes says it cannot write instead of asking.")).Disabled(true)
		m.Separator()
	}
	item := func(m *nui.Menu, id, label, sub string) {
		m.Item(label).Checked(base == id).Sub(sub).OnClick(func() { cv.setMode(id, 0) })
	}
	for _, md := range modes {
		item(m, md[0], nui.T(md[1]), nui.T(md[2]))
	}
	// Auto and bypass run without asking: apart, one press away; a time
	// limit is a choice under bypass, not rows of its own.
	m.Separator()
	item(m, "auto", nui.T("Auto"), nui.T(autoLine(a.Program)))
	item(m, "bypass", nui.Bypass(), nui.T("Nothing asks"))
	m.Submenu(nui.T("Bypass for a while"), func(m *nui.Menu) {
		m.Item(nui.T("30 minutes")).OnClick(func() { cv.setMode("bypass", 30) })
		m.Item(nui.T("2 hours")).OnClick(func() { cv.setMode("bypass", 120) })
	})
	if cur == "bypass" {
		m.Separator()
		// Back to the mode before it, or to ask.
		m.Item(nui.T("Revoke bypass")).OnClick(func() {
			setPending(cv.app, cv.id, nil)
			cv.session(func(ctx context.Context, api client.SessionAPI) error { return api.RevokeMode(ctx, cv.id) })
		})
	}
	// The plan switch: on, the agent only reads and plans; off, it goes back
	// to the mode marked above, without asking.
	m.Separator()
	sub, to := nui.T(planLabel[2]), "plan"
	if cur == "plan" {
		sub, to = nui.T("Turn off to go back to {0}", nui.T(modeName(base))), client.PlanOff+base
	}
	m.Item(nui.T(planLabel[1])).Checked(cur == "plan").Sub(sub).OnClick(func() { cv.setMode(to, 0) })
}

// setMode sets the permission mode, for minutes when given: the pill shows
// it at once.
func (cv *convo) setMode(mode string, minutes int) {
	pm := pendingMode{mode: strings.TrimPrefix(mode, client.PlanOff)} // plan off: the mode beneath shows at once
	if minutes > 0 {
		pm.until = time.Now().Add(time.Duration(minutes) * time.Minute)
	}
	setPending(cv.app, cv.id, &pm)
	forget := func() {
		if cur, ok := pageStateOf(cv.app).pending.Peek()[cv.id]; ok && cur == pm {
			setPending(cv.app, cv.id, nil) // the pill goes back to what the Hub says
		}
	}
	c := ui.Current()
	cv.app.DoErr(func(ctx context.Context, src client.Source) error {
		api, ok := src.(client.SessionAPI)
		if !ok {
			return client.ErrUnsupported
		}
		return api.SetMode(ctx, cv.id, mode, minutes)
	}, func(err error) {
		if err != nil {
			forget()
			return
		}
		c.After(20*time.Second, forget)
		cv.reload()
	})
}
