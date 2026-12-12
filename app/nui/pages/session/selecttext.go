package session

import (
	"github.com/egoist/mygo/ui"

	"paddock/app/nui"
)

// selectState is a reply opened to select part of it (selectSheet): a
// finger cannot extend a selection in the conversation's list or the side
// question's (mygo gives a read-only Selectable container no handles and
// swallows the held finger's moves, docs/upstream/mygo-touch-selection-handles.md),
// but it can in a text input. text is taken as it opens, so a reply still
// streaming does not change under the finger.
type selectState struct {
	open bool
	text string // the reply, as Copy copies it
	buf  string // what the input holds: the reply, put back if it changes
}

// openSelect opens the reply's text to select from.
func openSelect(st *state, text string) {
	st.sel = selectState{open: true, text: text, buf: text}
}

// touchInput is whether the views take fingers: a phone's tab, or a phone
// or tablet running the desktop layout.
func touchInput(p *nui.Page) bool {
	os := p.App.Platform().OS
	return p.Phone || os == "ios" || os == "android"
}

// selectSheet shows a reply in a text input whose selection a finger can
// drag. On a touch screen the input is editable, as mygo gives a read-only
// one no handles: what is typed is thrown away, and the sheet says so.
func selectSheet(c *ui.Context, p *nui.Page, st *state) {
	if !st.sel.open {
		return
	}
	k := nui.Tok(c)
	s := &st.sel
	touch := touchInput(p)
	nui.GuardDialog(c, &s.open, nil, func(backdrop, panel ui.Element, closed *bool) {
		backdrop.Background(k.ScrimSoft)
		_, h := c.Size()
		if p.Phone {
			nui.PhoneSheet(c, backdrop, panel)
			panel.Height(h * .8)
		} else {
			panel.Width(560).Height(h * .7).Radius(nui.RPanel)
		}
		panel.Clip().Background(k.SheetBG).Border(1, k.GlassBorder).Shadow(0, 8, 32, 0, k.GlassShadow).Label(nui.T("Select text"))
		panel.Children(func() {
			ui.Row(c).Padding(12, 12, 8, 16).Gap(8).Shrink(0).BorderWidth(0, 0, 1, 0).BorderColor(k.Hairline).Children(func() {
				ui.Column(c).Gap(2).Grow(1).MinWidth(0).Children(func() {
					ui.Text(c, nui.T("Select text")).FontSize(nui.FS).FontWeight(600).TextColor(k.Text).SingleLine()
					ui.Text(c, nui.T("Hold a word, then drag the ends; changes are not kept")).FontSize(nui.FSXs).TextColor(k.Text3).Shrink(1)
				})
				if nui.Btn(c, nui.T("Copy all"), "copy", nui.BtnGhost, nui.BtnSm).Clicked() {
					copyText(c, p, s.text)
				}
				if nui.IconBtn(c, "xmark", nui.T("Close"), 12).Clicked() {
					*closed = true
				}
			})
			if s.buf != s.text {
				s.buf = s.text // typed or pasted: the reply comes back
			}
			in := ui.TextAreaBase(c.Key("select:text"), &s.buf).FontSize(nui.FS).LineHeight(1.5).TextColor(k.Text).
				Label(nui.T("Reply text")).Padding(12, 16).Grow(1).MinHeight(0).FillWidth()
			if touch {
				in.Autocorrect(false).Capitalize(ui.CapitalizeNone).Autofill(ui.AutofillNone).
					OnPaste(func(string) bool { return true }).
					OnTextKey(func(tk ui.TextKey) bool { // the keys that change it; copying and moving still work
						return tk.Key == ui.KeyEnter || tk.Key == ui.KeyBackspace || tk.Key == ui.KeyDelete || tk.Key == ui.KeyTab
					})
			} else {
				in.ReadOnly(true)
			}
		})
	})
}
