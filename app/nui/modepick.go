package nui

import (
	"github.com/egoist/mygo/ui"

	"paddock/app/client"
)

// The permission an agent starts in, chosen where it is made (the start
// page's rows, the sheet that adds an agent, a rule's new team): Paddock's
// four modes in the words and icons of the conversation's mode pill, the
// same for every program. The Hub puts each program in its own mode for
// it, as a switch in a running conversation does.

// PermMode is one of Paddock's permission modes as the app shows it.
type PermMode struct{ ID, Label, Hint, Icon string }

// PermModes are the modes, by client.Modes' ids (session/pills.go modes
// and BypassWord).
var PermModes = []PermMode{
	{"ask", "Ask before changes", "Reads go ahead; changes ask", "checkmark.shield"},
	{"edits", "Auto-allow edits", "Edits go ahead; commands still ask", "code"},
	{"plan", "Read-only plan", "Reads and plans; changes nothing", "eye"},
	{"bypass", BypassWord, "Everything goes ahead without asking, except dangerous operations.", "bolt"},
}

// PermModeOf is the mode of id (a program's own id read as Paddock's);
// ask when it is none.
func PermModeOf(id string) PermMode {
	id = client.PermMode(id)
	for _, m := range PermModes {
		if m.ID == id {
			return m
		}
	}
	return PermModes[0]
}

// ModeLimits are what a program says about the modes, as its records
// carry them (client.Program NoAsk and Can, as the conversation's mode
// menu says them).
type ModeLimits struct {
	Off  map[string]string // a mode the program cannot take: why
	Hint map[string]string // a mode's line where the program differs
	Note string            // the line above the modes
}

// LimitsOf is what program's agents can be given.
func LimitsOf(w *client.Workspace, program string) ModeLimits {
	var l ModeLimits
	if w == nil {
		return l
	}
	for _, pr := range w.Programs {
		if pr.ID != program {
			continue
		}
		if pr.NoAsk || pr.Can != nil && pr.Can.Sessions && !pr.Can.Approvals {
			l.Note = T("{0} does not ask before changes. Use it only where that is fine.", pr.Name)
			l.Off = map[string]string{"ask": T("Changes files without asking: it has no ask-first mode")}
		} else if pr.ID == "codex" && w.Defaults[pr.ID].Driver != "native" {
			l.Note = T("Codex sometimes says it cannot write instead of asking.")
		}
		if pr.Can != nil && pr.Can.EditsAsk {
			l.Hint = map[string]string{"edits": T("{0} asks before each edit here too.", pr.Name)}
		}
	}
	return l
}

// EffectiveMode is the mode program's agent starts in for mode: ask when
// none is chosen, and the first the program can take when it cannot take
// that one.
func EffectiveMode(w *client.Workspace, program, mode string) string {
	id := PermModeOf(mode).ID
	off := LimitsOf(w, program).Off
	if off[id] == "" {
		return id
	}
	for _, m := range PermModes {
		if off[m.ID] == "" {
			return m.ID
		}
	}
	return id
}

// ModePickOpts shape a ModePicker.
type ModePickOpts struct {
	// Fixed is why the agent's mode is set by what it is (an advisor, a
	// reviewer): the picker shows it, as its tooltip, and cannot change.
	Fixed string
}

// ModePicker is an agent's permission mode: a field showing the mode,
// opening the modes, with what the program cannot take disabled and the
// program's note above them. *mode is a client.Modes id (a program's own
// id is read as one and rewritten); it reports a choice.
func ModePicker(c *ui.Context, w *client.Workspace, program string, mode *string, o ModePickOpts) bool {
	k := Tok(c)
	if o.Fixed == "" {
		*mode = EffectiveMode(w, program, *mode)
	}
	cur := PermModeOf(*mode)
	label := T(cur.Label)
	b := Frost(c, ui.ButtonBase(c).Height(32).Padding(0, 10, 0, 12).Gap(6).Radius(RBtn)).Background(k.FieldBG).BorderColor(k.FieldBorder).
		MinWidth(0).Grow(1).Shrink(1).Label(label)
	gold := cur.ID == "bypass"
	if gold {
		b.BorderColor(k.Gold.Alpha(.6))
	}
	if o.Fixed != "" {
		b.Disabled(true).Tooltip(o.Fixed)
	} else {
		b.Tooltip(T("Permission mode"))
		if b.Hovered() {
			b.Shadow(0, 0, 0, 3, k.AccentGlow)
		}
	}
	b.Children(func() {
		ic := Icon(c, cur.Icon, 13).TextColor(k.Text3)
		t := ui.Text(c, label).FontSize(FS).TextColor(k.Text).SingleLine().Shrink(1).Grow(1).MinWidth(0)
		if gold {
			ic.TextColor(k.GoldFG)
			t.TextColor(k.GoldFG)
		}
		if o.Fixed != "" {
			t.TextColor(k.Text2)
			return
		}
		Icon(c, "chevron.down", 12).TextColor(k.Text3)
	})
	if o.Fixed != "" {
		return false
	}
	lim := LimitsOf(w, program)
	chosen := false
	b.PopoverMenuButton(func(m *ui.Menu) {
		if lim.Note != "" {
			m.Item(lim.Note).Disabled(true)
			m.Separator()
		}
		for _, md := range PermModes {
			if md.ID == "bypass" {
				m.Separator()
			}
			hint := T(md.Hint)
			if h := lim.Hint[md.ID]; h != "" {
				hint = h
			}
			it := m.Item(T(md.Label)).Radio(cur.ID == md.ID)
			if md.ID == "bypass" {
				it.Tooltip(hint) // long: said on rest, as the conversation's menu does
			} else {
				it.Subtitle(hint)
			}
			if why := lim.Off[md.ID]; why != "" {
				// The drawn menu barely greys it: the line says why.
				it.Disabled(true).Subtitle(why).Tooltip(why)
			}
			if it.Chosen() {
				*mode, chosen = md.ID, true
			}
		}
	}, MenuLook(c))
	return chosen
}

// SetAllMenu is the small "Set all ▾" menu over a list of agents: the
// four modes; it reports the one chosen ("" when none).
func SetAllMenu(c *ui.Context) string {
	k := Tok(c)
	label := T("Set all")
	b := ui.ButtonBase(c).Height(24).Padding(0, 6, 0, 8).Gap(4).Radius(RBtn).TextColor(k.Text2).Label(label).
		Tooltip(T("Set every agent's permission"))
	if b.Hovered() {
		b.Background(k.Hover).TextColor(k.Text)
	}
	b.Children(func() {
		ui.Text(c, label).FontSize(FSXs).SingleLine()
		Icon(c, "chevron.down", 10)
	})
	out := ""
	b.PopoverMenuButton(func(m *ui.Menu) {
		for _, md := range PermModes {
			if m.Item(T(md.Label)).Chosen() {
				out = md.ID
			}
		}
	}, MenuLook(c))
	return out
}
