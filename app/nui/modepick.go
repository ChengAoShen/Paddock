package nui

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"paddock/app/client"
)

// The permission an agent starts in, chosen where it is made (the start
// page's rows, the sheet that adds an agent, a rule's new team): Paddock's
// modes in the words and icons of the conversation's mode pill, the
// same for every program. The Hub puts each program in its own mode for
// it, as a switch in a running conversation does.

// PermMode is one of Paddock's permission modes as the app shows it.
type PermMode struct{ ID, Label, Hint, Icon string }

// PermModes are the four modes, by client.Modes' ids (session/pills.go
// modes and BypassWord), then plan: a switch over a mode in a running
// conversation, here a start in read-only planning.
var PermModes = []PermMode{
	{"ask", "Ask before changes", "Changes ask", "hand.raised"},
	{"edits", "Auto-allow edits", "Commands still ask", "pencil"},
	{"auto", "Auto", "Only risky steps ask", "brain"},
	{"bypass", BypassWord, "Nothing asks", "lock.open"},
	{"plan", "Read-only plan", "Changes nothing", "eye"},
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
		}
		l.Hint = map[string]string{}
		if pr.Can != nil && pr.Can.EditsAsk {
			l.Hint["edits"] = T("{0} asks before each edit here too.", pr.Name)
		}
		if pr.ID == "claude" {
			l.Hint["auto"] = T("Claude Code decides what is risky")
		}
	}
	return l
}

// EffectiveMode is the mode program's agent starts in for mode: ask when
// none is chosen, and the first the program can take when it cannot take
// that one.
func EffectiveMode(w *client.Workspace, program, mode string) string {
	id := PermModeOf(client.PermModeFor(program, mode)).ID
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
// program's note above them. mode is a client.Modes id (a program's own id
// is read as one); set gets the one chosen.
func ModePicker(src Source, program, mode func() string, o ModePickOpts, set func(id string)) ui.Element {
	k := Tok()
	cur := ui.NewMemo(func() string {
		if o.Fixed != "" {
			return PermModeOf(mode()).ID
		}
		return EffectiveMode(src.Workspace(), program(), mode())
	})
	word := func() string { return T(PermModeOf(cur.Get()).Label) }
	gold := func() bool { return cur.Get() == "bypass" }
	b := Frost(ui.ButtonBase().Style(s.Height(32), s.Padding(0, 10, 0, 12), s.Gap(6), s.Radius(RBtn))).Style(s.Background(k.FieldBG), s.BorderColor(k.FieldBorder), s.MinWidth(0), s.Grow(1), s.Shrink(1),
		s.TextColor(k.Text), s.When(gold, s.BorderColor(k.Gold.Alpha(.6)), s.TextColor(k.GoldFG))).Label(word)
	fixed := o.Fixed != ""
	if fixed {
		b.Disabled(true).Tooltip(o.Fixed).Style(s.TextColor(k.Text2))
	} else {
		b.Tooltip(T("Permission mode")).Style(s.Hover(s.Shadow(s.BoxShadow{Spread: 3, Color: k.AccentGlow})))
	}
	b.Children(func() {
		Icon(func() string { return PermModeOf(cur.Get()).Icon }, 13).Style(s.TextColor(k.Text3), s.When(gold, s.TextColor(k.GoldFG)))
		ui.Text(word).Style(s.FontSize(FS), s.SingleLine(true), s.Shrink(1), s.Grow(1), s.MinWidth(0))
		if !fixed {
			Icon("chevron.down", 12).Style(s.TextColor(k.Text3))
		}
	})
	if fixed {
		return b
	}
	return MenuButton(b, func(m *Menu) {
		lim := LimitsOf(src.Workspace(), program())
		if lim.Note != "" {
			m.Item(lim.Note).Disabled(true)
			m.Separator()
		}
		for _, md := range PermModes {
			if md.ID == "auto" || md.ID == "plan" {
				m.Separator() // the modes that run without asking; the plan switch
			}
			hint := T(md.Hint)
			if h := lim.Hint[md.ID]; h != "" {
				hint = h
			}
			it := m.Item(T(md.Label)).Checked(cur.Peek() == md.ID).Sub(hint).OnClick(func() { set(md.ID) })
			if why := lim.Off[md.ID]; why != "" {
				it.Disabled(true).Sub(why).Tooltip(why) // the line says why
			}
		}
	})
}
