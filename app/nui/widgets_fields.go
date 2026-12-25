package nui

import (
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// The base controls a form is made of, beside widgets.go's Btn, Seg,
// Dropdown and Toggle: text fields, check boxes, the time field, the
// search field, the dropdown choosing several, a label beside its
// control. They know nothing of the workspace. A text field edits a
// *ui.Signal[string]; the others take what they show and what a change
// does, as widgets.go's. What a page shows of the workspace (states,
// quotas, paths, the agent tree) is in widgets_board.go, widgets_lists.go
// and widgets_resources.go, and the words for numbers and times are in
// format.go.

// CodeBox is a command or a path to copy (.cmd): monospaced, on the well,
// wrapping anywhere.
func CodeBox[V ui.StringValue](text V) ui.Element {
	return ui.Text(text).Style(style.Font(Mono), style.FontSize(FSSm), style.TextColor(tokens.Text), style.Background(tokens.Well), style.Padding(6, 8), style.Radius(RTab)).Selectable()
}

// fieldLook is a text field's material (.input), with the accent's ring
// while it has the keyboard.
var fieldLook = style.Of(style.Radius(RBtn), style.Background(tokens.FieldBG), style.BorderWidth(1), style.BorderColor(tokens.FieldBorder),
	style.TextColor(tokens.Text), style.PlaceholderColor(tokens.Text3), style.CaretColor(tokens.Accent),
	style.Focused(style.BorderColor(tokens.Accent), style.Shadow(style.BoxShadow{Spread: 3, Color: tokens.AccentSoft})))

// TextBox is the pages' text field (.input): 32 high, the field's
// material, the accent's ring when focused. Its own methods (OnSubmit,
// Password…) come before Style.
func TextBox[V ui.StringValue](value *ui.Signal[string], placeholder V) *ui.TextInputElement {
	in := ui.TextInput(value).Placeholder(placeholder)
	in.Label(placeholder).Style(fieldLook, style.MinHeight(32), style.Padding(0, 10), style.FontSize(FS))
	return in
}

// TextAreaBox is a text area of the field's material (textarea.input).
func TextAreaBox[V ui.StringValue](value *ui.Signal[string], placeholder V) *ui.TextAreaElement {
	in := ui.TextArea(value).Placeholder(placeholder)
	in.Label(placeholder).Style(fieldLook, style.Padding(8, 10), style.FontSize(FSSm))
	return in
}

var checkLook = style.Of(style.Width(16), style.Height(16), style.Radius(4), style.NoShrink(true), style.Align(style.Center), style.Justify(style.Center),
	style.Background(tokens.FieldBG), style.BorderWidth(1), style.BorderColor(tokens.BtnBorder), style.TextColor(tokens.AccentFG),
	style.Checked(style.Background(tokens.Accent), style.BorderWidth(0)), style.Disabled(style.Opacity(.4*.5)))

// CheckBox is the pages' checkbox: 16 square, the accent when on. set runs
// as it is ticked or cleared (nil: on is a *ui.Signal[bool], which it
// sets).
func CheckBox[V ui.BoolValue, W ui.StringValue](on V, label W, set func(bool)) ui.Element {
	sig, changed := controlled(on, BoolOf(on), set)
	return ui.CheckboxBase(sig).Style(checkLook).Label(label).OnChange(changed).Children(func() {
		ui.Show(sig, func() { Icon("check", 12) })
	})
}

// CheckRow is a CheckBox with its words beside it, both ticking it.
func CheckRow(on func() bool, label string, set func(bool)) ui.Element {
	return ui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
		CheckBox(on, label, set)
		ui.Text(label).Style(style.FontSize(FSSm), style.TextColor(tokens.Text), style.Cursor(style.CursorPointer)).OnClick(func() { set(!on()) })
	})
}

// TimeBox is a time of day typed as 24 hours ("03:00"), whatever the
// system's regional hour cycle: ui.TimeInput follows the system's, not the
// app's language, and showed "3:00 AM" in the Chinese UI. set gets the
// time typed, on tm's date and in its location.
func TimeBox(tm func() time.Time, label string, set func(time.Time)) ui.Element {
	clock := func() string { return tm().Format("15:04") }
	text := ui.NewSignal(ui.Untrack(clock))
	in := TextBox(text, "00:00")
	in.OnChange(func() {
		old := tm()
		if h, m, ok := parseClock(text.Peek()); ok && (h != old.Hour() || m != old.Minute()) {
			y, mo, d := old.Date()
			set(time.Date(y, mo, d, h, m, 0, 0, old.Location()))
		}
	})
	focused := false
	ui.Watch(clock, func(v, _ string) {
		if !focused {
			text.Set(v)
		}
	})
	return in.Label(label).Style(style.Font(Mono), style.Width(76)).OnFocus(func(on bool) {
		if focused = on; !on {
			text.Set(clock())
		}
	})
}

// parseClock reads "3", "03", "3:05", "03:05", "0305" or "3.05".
func parseClock(s string) (h, m int, ok bool) {
	s = strings.TrimSpace(strings.NewReplacer("：", ":", ".", ":").Replace(s))
	hs, ms, colon := strings.Cut(s, ":")
	if !colon && len(s) > 2 {
		hs, ms = s[:len(s)-2], s[len(s)-2:]
	}
	var err error
	if h, err = strconv.Atoi(hs); err != nil || h < 0 || h > 23 {
		return 0, 0, false
	}
	if ms != "" {
		if m, err = strconv.Atoi(ms); err != nil || m < 0 || m > 59 {
			return 0, 0, false
		}
	}
	return h, m, true
}

// SearchField is the pages' search field (.field with a magnifier): an
// input in a well, with a clear button while it holds text.
func SearchField[V ui.StringValue](q *ui.Signal[string], placeholder V) ui.Element {
	return ui.Row().Style(style.Height(32), style.Padding(0, 4, 0, 10), style.Gap(6), style.Radius(RBtn), style.Background(tokens.FieldBG), style.BorderWidth(1), style.BorderColor(tokens.FieldBorder)).Children(func() {
		Icon("magnifyingglass", 14).Style(style.TextColor(tokens.Text3))
		in := ui.TextInput(q).Placeholder(placeholder)
		in.Style(plainField, style.Grow(1)).Label(placeholder)
		ui.Show(func() bool { return q.Get() != "" }, func() {
			IconBtn("xmark", T("Clear"), 11).OnClick(func() { q.Set(""); in.Focus() })
		})
	})
}

// PlainInput is a text input with no box of its own, for a row that is the
// field and holds its label too (kit.Field).
func PlainInput[V ui.StringValue](value *ui.Signal[string], placeholder V) *ui.TextInputElement {
	in := ui.TextInput(value).Placeholder(placeholder)
	in.Style(plainField, style.Grow(1), style.FontSize(FSSm))
	return in
}

// plainField takes a text input's own box away: for one in a field drawn
// around it.
var plainField = style.Of(style.Background(style.Transparent), style.BorderWidth(0), style.Padding(0), style.MinWidth(0), style.CaretColor(tokens.Accent), style.Focused(style.Shadow(style.BoxShadow{})))

// MultiDropdown is a Dropdown choosing several (dropdown.tsx multi): the
// button says the placeholder while none is chosen, the one chosen, or
// "3 selected", in the accent once any is; the list has a box at each
// option and a Clear at its foot, and stays open. set runs with the values
// chosen after each change.
func MultiDropdown[L ui.ListValue[Option]](values func() []string, options L, placeholder string, o DropdownOpts, set func([]string)) ui.Element {
	list := ListOf[Option](options)
	names := func() []string {
		var out []string
		for _, v := range values() {
			name := v
			for _, opt := range list() {
				if opt.Value == v {
					name = opt.Label
				}
			}
			out = append(out, name)
		}
		return out
	}
	any := func() bool { return len(values()) > 0 }
	open := ui.NewSignal(false)
	b := o.trigger(ui.ButtonBase(), func() bool { return open.Get() || any() }).Style(style.Padding(0, 8, 0, 12)).
		Label(placeholder).Tooltip(func() string {
		if ns := names(); len(ns) > 1 {
			return strings.Join(ns, ", ")
		}
		return placeholder
	})
	b.Children(func() {
		if o.Icon != "" {
			Icon(o.Icon, 13).Style(style.TextColor(tokens.Text3))
		}
		if o.Label != "" {
			ui.Text(o.Label).Style(style.TextColor(tokens.Text3), style.SingleLine(true))
		}
		t := ui.Text(func() string {
			switch ns := names(); len(ns) {
			case 0:
				return placeholder
			case 1:
				return ns[0]
			default:
				return T("{0} selected", len(ns))
			}
		}).Style(style.SingleLine(true), style.Shrink(1), style.TextColor(tokens.Text), style.When(any, style.TextColor(tokens.AccentInk), style.FontWeight(600)))
		if o.Field {
			t.Style(style.Grow(1), style.MinWidth(0))
		}
		Icon("chevron.down", 12).Style(style.TextColor(tokens.Text3))
	})
	b.OnClick(func() { flip(open) })
	ui.PopoverBase(b, open, func(panel ui.Element) {
		MenuGlass(panel).Style(listPanel, style.MinWidth(200))
		ui.For(options, func(opt Option) string { return opt.Value }, func(opt Option) {
			on := func() bool { return slices.Contains(values(), opt.Value) }
			ui.ButtonBase().Key(opt.Value).Style(listRow, style.When(on, style.FontWeight(600))).Label(opt.Label).Children(func() {
				tickBox(on)
				optionBody(opt)
			}).OnClick(func() {
				vs := slices.Clone(values())
				if i := slices.Index(vs, opt.Value); i >= 0 {
					vs = slices.Delete(vs, i, i+1)
				} else {
					vs = append(vs, opt.Value)
				}
				set(vs)
			})
		})
		ui.Show(any, func() {
			ui.Row().Style(style.Padding(6, 2, 0, 2), style.Margin(6, 0, 0, 0), style.BorderColor(tokens.Hairline), style.BorderWidth(1, 0, 0, 0)).Children(func() {
				Btn(T("Clear"), "", BtnDefault, BtnXs).OnClick(func() { set(nil) })
			})
		})
	}, listPlace)
	return b
}

// tickBox is the check box drawn in a row that is itself the button.
func tickBox(on func() bool) ui.Element {
	return ui.Box().Style(style.Width(16), style.Height(16), style.Radius(4), style.Align(style.Center), style.Justify(style.Center), style.NoShrink(true),
		style.BorderWidth(1.5), style.BorderColor(tokens.Text3), style.TextColor(tokens.AccentFG),
		style.When(on, style.Background(tokens.Accent), style.BorderWidth(0))).Children(func() {
		ui.Show(on, func() { Icon("check", 11) })
	})
}

// FieldRow is a label beside its control (.nt-field): the label in a
// column 88 wide, the control after it.
func FieldRow[V ui.StringValue](label V, control func()) ui.Element {
	// The label stays level with the first line of controls, however
	// many lines they wrap to (it stood centred between two).
	return ui.Row().Style(style.Gap(10), style.MinHeight(30), style.Align(style.Start)).Children(func() {
		ui.Row().Style(style.Width(88), style.NoShrink(true), style.MinHeight(32), style.Align(style.Center)).Children(func() {
			SectLabel(label)
		})
		ui.Row().Style(style.Grow(1), style.MinWidth(0), style.Gap(8), style.Wrap(true), style.Align(style.Center)).Children(control)
	})
}
