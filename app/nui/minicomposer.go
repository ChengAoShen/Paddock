package nui

import (
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// RoundBtn is the send and stop button (.sendbtn): 32 round, the accent.
// The conversation's composer and MiniComposer share it.
func RoundBtn[V, W ui.StringValue](icon V, label W, off func() bool) ui.Element {
	name := StringOf(icon)
	return ui.ButtonBase().Style(s.Width(32), s.Height(32), s.Radius(16), s.Background(tokens.Accent), s.TextColor(tokens.AccentFG), s.Align(s.Center), s.Justify(s.Center), s.NoShrink(true),
		s.Hover(s.Opacity(.9)), s.Disabled(s.Opacity(.35*.5))).Label(label).Disabled(off).Children(func() {
		ui.Show(func() bool { return name() == "stop" }, func() { IconFill("stop", 14) }, func() { Icon(name, 16) })
	})
}

// MiniComposer is a compact composer: what the conversation's composer
// has in common with a widget's line (the draft, attachments, paste, the
// round Send and Stop), without its pills and menus. A page keeps one, in
// its state, and draws it where it shows.
type MiniComposer struct {
	Text *ui.Signal[string]
	Ats  *Attachments
}

// NewMiniComposer makes an empty one.
func NewMiniComposer() *MiniComposer {
	return &MiniComposer{Text: ui.NewSignal(""), Ats: NewAttachments()}
}

// Empty says, followed, that nothing is typed or attached.
func (m *MiniComposer) Empty() bool {
	return len(m.Ats.List.Get()) == 0 && strings.TrimSpace(m.Text.Get()) == ""
}

// Clear drops the draft and its attachments.
func (m *MiniComposer) Clear() {
	m.Text.Set("")
	m.Ats.Clear()
}

// Draw makes the line: attachments over a box with the draft, the
// paperclip and the round button. While working, with nothing typed, the
// button is Stop (stop is called); else it is Send (send is called, also
// on Enter; Shift+Enter breaks the line). busy greys Send out.
func (m *MiniComposer) Draw(p *Page, placeholder string, working, busy func() bool, send, stop func()) ui.Element {
	k := Tok()
	box := Glass(ui.Column()).Style(s.Radius(18), s.Padding(8, 8, 6, 12), s.Gap(4), s.Width(s.Fill), s.MinWidth(0), s.NoShrink(true))
	m.Ats.Drop(p.App, box)
	return box.Children(func() {
		AttachmentsView(m.Ats)
		trySend := func() bool {
			if busy() || m.Empty() {
				return false
			}
			send()
			return true
		}
		in := ui.TextAreaBase(m.Text).Lines(1, 3).Placeholder(placeholder).OnPaste(m.Ats.Paste(p.App)).OnTextKey(func(tk ui.TextKey) bool {
			return tk.Key == ui.KeyEnter && tk.Mods == 0 && trySend()
		})
		in.Style(s.FontSize(FS), s.LineHeight(1.5), s.TextColor(k.Text), s.PlaceholderColor(k.Placeholder), s.CaretColor(k.Accent), s.Width(s.Fill)).Label(placeholder)
		ui.Row().Style(s.Gap(6), s.Align(s.Center), s.MinWidth(0)).Children(func() {
			IconBtn("paperclip", T("Attach images or files"), 16).OnClick(func() { m.Ats.Pick(p.App, false) })
			ui.Spacer()
			ui.Show(func() bool { return working() && m.Empty() }, func() {
				RoundBtn("stop", T("Stop"), func() bool { return false }).OnClick(stop)
			}, func() {
				RoundBtn("arrow.up", T("Send"), func() bool { return busy() || m.Empty() }).OnClick(func() { trySend() })
			})
		})
	})
}
