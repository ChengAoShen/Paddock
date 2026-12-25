package session

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"paddock/app/nui"
)

// openSelect opens a reply's text to select part of it: a finger cannot
// extend a selection in the conversation's list or the side question's
// (mygo gives a read-only Selectable container no handles and swallows the
// held finger's moves, docs/upstream/mygo-touch-selection-handles.md), but
// it can in a text input. The text is taken as it opens, so a reply still
// streaming does not change under the finger. On a touch screen the input
// is editable, as mygo gives a read-only one no handles: what is typed is
// thrown away, and the dialog says so.
func openSelect(p *nui.Page, text string) {
	touch := touchInput(p)
	p.App.OpenDialog(func(open *ui.Signal[bool]) {
		k := nui.Tok()
		size := ui.Current().Size()
		buf := ui.NewSignal(text)
		ui.Watch(buf.Get, func(v, _ string) {
			if v != text {
				buf.Set(text) // typed or pasted: the reply comes back
			}
		})
		nui.Modal(open, nui.T("Select text"), 560, func(func()) {
			nui.Faint(nui.T("Hold a word, then drag the ends; changes are not kept")).Style(s.FontSize(nui.FSXs))
			in := ui.TextAreaBase(buf)
			if touch {
				in.Autocorrect(false).Capitalize(ui.CapitalizeNone).Autofill(ui.AutofillNone).
					OnPaste(func(string) bool { return true }).
					OnTextKey(func(tk ui.TextKey) bool { // the keys that change it; copying and moving still work
						return tk.Key == ui.KeyEnter || tk.Key == ui.KeyBackspace || tk.Key == ui.KeyDelete || tk.Key == ui.KeyTab
					})
			} else {
				in.ReadOnly(true)
			}
			in.Style(s.FontSize(nui.FS), s.LineHeight(1.5), s.TextColor(k.Text), s.Width(s.Fill), s.Height(func() float32 { return size.Get().Height * .55 })).Label(nui.T("Reply text"))
		}, func(func()) {
			nui.Btn(nui.T("Copy all"), "copy", nui.BtnDefault, nui.BtnMd).OnClick(func() { copyText(p, text) })
		})
	})
}

// touchInput is whether the views take fingers: a phone's tab, or a phone
// or tablet running the desktop layout.
func touchInput(p *nui.Page) bool {
	os := p.App.Platform().OS
	return p.Phone || os == "ios" || os == "android"
}
