package session

import (
	"context"
	"reflect"
	"strings"
	"unicode"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
	"paddock/app/nui/kit"
)

// What the composer offers as the person types: the slash commands matching
// a draft that is only "/…", or the agents and the worktree's files
// matching the "@word" before the caret.

// choice is a row of the menu.
type choice struct {
	key, label string
	cmd        *client.Command
	agent      *client.Agent
	file       string
}

// mention is the "@word" being typed: where it starts and the caret, in
// runes; start -1 with none.
type mention struct {
	start, caret int
	q            string
}

// choosing is the menu while the composer shows.
type choosing struct {
	cv   *convo
	in   *ui.TextAreaElement
	at   *ui.Signal[mention]
	rows *ui.Memo[[]choice]
	sel  *ui.Signal[int]
}

// choices follows what is typed in in and shows the menu over box: a panel
// on the composer's top edge, as wide as the composer, scrolling when its
// rows are more than the room above it (on a phone the keyboard stays under
// the box). A press outside it or Escape closes it for this text.
func (cv *convo) choices(in *ui.TextAreaElement, box ui.Element) *choosing {
	cp := cv.st.comp
	x := &choosing{cv: cv, in: in, at: ui.NewSignal(mention{start: -1}), sel: ui.NewSignal(0)}
	ui.Watch(cp.text.Get, func(text, _ string) {
		_, caret := in.TextSelection()
		start, q := mentionAt(text, caret)
		x.at.Set(mention{start, caret, q})
		x.sel.Set(0)
	})
	files := nui.LoadLatest(cv.p, func() (string, nui.Fetch[[]string]) {
		m := x.at.Get()
		if m.start < 0 || cp.dismissed.Get() == cp.text.Get() {
			return "", nil
		}
		return "files:" + cv.id + ":" + m.q, func(ctx context.Context, src client.Source) ([]string, error) {
			ff, ok := src.(client.SessionAPI)
			if !ok {
				return nil, nil
			}
			list, err := ff.SessionFiles(ctx, cv.id, m.q)
			return list[:min(len(list), maxFileHits)], err
		}
	})
	x.rows = ui.NewMemoFunc(func() []choice {
		text, d := cp.text.Get(), cv.d()
		if text != "" && cp.dismissed.Get() == text {
			return nil
		}
		var out []choice
		for _, c := range slashCommands(text, d.Commands) {
			out = append(out, choice{key: "/" + c.Name, label: "/" + c.Name, cmd: &c})
		}
		m := x.at.Get()
		if len(out) > 0 || m.start < 0 {
			return out
		}
		for _, a := range mentionable(d, m.q) {
			out = append(out, choice{key: a.ID, label: "@" + nui.RoleName(a), agent: &a})
		}
		for _, f := range files.Value() {
			out = append(out, choice{key: "f:" + f, label: "@" + f, file: f})
		}
		return out
	}, func(a, b []choice) bool { return reflect.DeepEqual(a, b) })
	some := func() bool { return len(x.rows.Get()) > 0 }
	ui.Watch(some, func(on, _ bool) { cp.menu.Set(on) })
	ui.Show(some, func() {
		k := nui.Tok()
		size, safe := box.Size(), ui.Current().SafeArea()
		room := func() float32 { return max(88, min(280, box.Bounds().Y-safe.Get().Top-8)) }
		// Opaque: the conversation under it does not show through its rows.
		kit.Fill(ui.Column(), k.FrostBG.Over(k.SheetBG), nui.RCard).Style(s.Position(s.Absolute), s.Attach(s.AnchorTopLeft, s.AnchorBottomLeft), s.ZIndex(20), s.Width(func() float32 { return size.Get().Width }), s.MaxHeight(ui.Untrack(room)),
			s.Overflow(s.Clip), s.BorderWidth(1), s.BorderColor(k.FrostBorder), s.Shadow(s.BoxShadow{Y: 8, Blur: 24, Color: s.RGBA(0, 0, 0, .14)}), s.Margin(0, 0, 6, -1)).
			Label(nui.T("Commands and mentions")).OnPressOutside(func() { cp.dismissed.Set(cp.text.Peek()) }).Children(func() {
			nui.Scroll().Style(s.Shrink(1), s.MinHeight(0)).Children(func() {
				ui.Column().Style(s.Padding(4), s.Gap(1)).Children(func() { ui.For(x.rows, func(c choice) string { return c.key }, x.row) })
			})
		})
	})
	return x
}

// current is the highlighted row's index, followed.
func (x *choosing) current() int {
	if n := len(x.rows.Get()); n > 0 {
		return ((x.sel.Get() % n) + n) % n
	}
	return 0
}

// row is a row: a command, an agent or a file.
func (x *choosing) row(c choice) {
	k := nui.Tok()
	on := func() bool { l := x.rows.Get(); i := x.current(); return i < len(l) && l[i].key == c.key }
	ui.ButtonBase().Style(s.Padding(6, 8), s.Gap(8), s.Radius(6), s.Justify(s.Start), s.Hover(s.Background(k.Hover)), s.When(on, s.Background(k.AccentSoft), s.Hover(s.Background(k.AccentSoft)))).
		Label(c.label).KeepFocus().OnClick(func() { x.take(c) }).Children(func() {
		name := ui.Text(c.label).Style(s.FontSize(nui.FSSm), s.TextColor(k.Text), s.NoShrink(true), s.FontWeight(600))
		switch {
		case c.cmd != nil:
			name.Style(s.Font(nui.Mono))
			ui.Text(c.cmd.Description).Style(s.FontSize(nui.FSSm), s.TextColor(k.Text2), s.SingleLine(true), s.Shrink(1))
			if c.cmd.Name == btwCmd { // Paddock's, not the agent's
				kit.Fill(ui.Text("Paddock").Style(s.FontSize(nui.FS2xs), s.TextColor(k.AccentInk), s.Padding(1, 6)), k.AccentSoft, 6).Style(s.NoShrink(true))
			}
		case c.agent != nil:
			ui.Text(c.agent.ProgramName).Style(s.FontSize(nui.FSSm), s.TextColor(k.Text3), s.SingleLine(true), s.Shrink(1))
		default:
			name.Style(s.Font(nui.Mono), s.FontWeight(400), s.SingleLine(true), s.NoShrink(false), s.Shrink(1))
		}
	})
}

// take puts a row's command or mention into the draft.
func (x *choosing) take(c choice) {
	cp := x.cv.st.comp
	if c.cmd != nil {
		text := "/" + c.cmd.Name + " "
		cp.text.Set(text)
		x.in.SetTextSelection(len([]rune(text)), len([]rune(text)))
	} else if m := x.at.Peek(); m.start >= 0 {
		x.in.ReplaceText(m.start, m.caret, c.label+" ")
		if c.file != "" {
			cp.picked = append(cp.picked, c.file)
		}
	}
	x.in.Focus()
}

// key is a key pressed in the draft while the menu shows.
func (x *choosing) key(tk ui.TextKey) bool {
	rows := x.rows.Peek()
	if len(rows) == 0 || tk.Mods != 0 {
		return false
	}
	switch tk.Key {
	case ui.KeyDown:
		x.sel.Set(x.current() + 1)
	case ui.KeyUp:
		x.sel.Set(x.current() - 1)
	case ui.KeyEscape:
		x.cv.st.comp.dismissed.Set(tk.Text())
	case ui.KeyTab, ui.KeyEnter:
		if c := rows[x.current()]; c.cmd != nil {
			tk.SetText("/" + c.cmd.Name + " ")
		} else {
			x.take(c)
		}
	default:
		return false
	}
	return true
}

// slashCommands are the commands matching a draft that is only "/…", eight
// at most: Paddock's /btw first (side.go), then the agent's.
func slashCommands(text string, cmds []client.Command) []client.Command {
	if !strings.HasPrefix(text, "/") || strings.ContainsAny(text, " \n") {
		return nil
	}
	var out []client.Command
	for _, c := range withBtw(cmds) {
		if strings.HasPrefix("/"+c.Name, text) {
			out = append(out, c)
			if len(out) == 8 {
				break
			}
		}
	}
	return out
}

// mentionAt is the "@word" being typed before the caret: its start (in
// runes) and the word, or -1.
func mentionAt(text string, caret int) (int, string) {
	rs := []rune(text)
	if caret > len(rs) {
		caret = len(rs)
	}
	i := caret
	for i > 0 && !unicode.IsSpace(rs[i-1]) && rs[i-1] != '@' {
		i--
	}
	if i == 0 || rs[i-1] != '@' {
		return -1, ""
	}
	if i >= 2 && !unicode.IsSpace(rs[i-2]) {
		return -1, "" // an address, not a mention
	}
	return i - 1, string(rs[i:caret])
}

// maxFileHits is how many files the mention menu offers.
const maxFileHits = 8

// mentionable are the agents of the task a message can mention.
func mentionable(d *client.SessionDetail, q string) []client.Agent {
	var out []client.Agent
	q = strings.ToLower(q)
	for _, a := range d.Team {
		if a.ID == d.Agent.ID || a.Role == client.RoleSubagent {
			continue
		}
		if q == "" || strings.Contains(strings.ToLower(nui.RoleName(a)), q) {
			out = append(out, a)
		}
		if len(out) == 8 {
			break
		}
	}
	return out
}
