package nui

import (
	"strings"

	"github.com/egoist/mygo/ui"
)

// RoundBtn is the send and stop button (.sendbtn): 32 round, the accent.
// The conversation's composer and MiniComposer share it.
func RoundBtn(c *ui.Context, icon, label string, off bool) ui.Element {
	k := Tok(c)
	b := ui.ButtonBase(c).Size(32, 32).Radius(16).Background(k.Accent).TextColor(k.AccentFG).Center().Shrink(0).Label(label).Disabled(off)
	if off {
		b.Opacity(.35)
	} else if b.Hovered() {
		b.Opacity(.9)
	}
	return b.Children(func() {
		if icon == "stop" {
			IconFill(c, "stop", 14)
		} else {
			Icon(c, icon, 16)
		}
	})
}

// MiniComposer is a compact composer: what the conversation's composer
// has in common with a widget's line (the draft, attachments, paste, the
// round Send and Stop), without its pills and menus. A page keeps one
// and calls Draw each frame.
type MiniComposer struct {
	Text string
	Ats  Attachments
}

// Empty says nothing is typed or attached.
func (m *MiniComposer) Empty() bool {
	return len(m.Ats.List) == 0 && strings.TrimSpace(m.Text) == ""
}

// Clear drops the draft and its attachments.
func (m *MiniComposer) Clear() { m.Text, m.Ats = "", Attachments{} }

// Draw draws the line: attachments over a box with the draft, the
// paperclip and the round button. With working set and nothing typed the
// button is Stop (stop is called); else it is Send (send is called, also
// on Enter; Shift+Enter breaks the line). busy greys Send out.
func (m *MiniComposer) Draw(c *ui.Context, p *Page, key, placeholder string, working, busy bool, send, stop func()) {
	k := Tok(c)
	Glass(c, ui.Column(c)).Radius(18).Padding(8, 8, 6, 12).Gap(4).FillWidth().MinWidth(0).Shrink(0).Children(func() {
		AttachmentsView(c, &m.Ats)
		in := ui.TextAreaBase(c.Key(key), &m.Text).Lines(1, 3).FontSize(FS).LineHeight(1.5).TextColor(k.Text).
			Placeholder(placeholder).PlaceholderColor(k.Placeholder).Label(placeholder).FillWidth()
		Vertical(in, nil)
		in.OnPaste(m.Ats.Paste(c, p.App))
		in.OnTextKey(func(tk ui.TextKey) bool {
			if tk.Key == ui.KeyEnter && tk.Mods == 0 && !busy && !m.Empty() {
				send()
				return true
			}
			return false
		})
		ui.Row(c).Gap(6).AlignItems(ui.Center).MinWidth(0).Children(func() {
			if IconBtn(c, "paperclip", T("Attach images or files"), 16).Clicked() {
				m.Ats.Pick(p.App, false)
			}
			ui.Spacer(c)
			if working && m.Empty() {
				if RoundBtn(c, "stop", T("Stop"), false).Clicked() {
					stop()
				}
				return
			}
			if RoundBtn(c, "arrow.up", T("Send"), busy || m.Empty()).Clicked() && !busy && !m.Empty() {
				send()
			}
		})
	})
}
