package kit

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"paddock/app/nui"
)

// HowItWorks puts a dialog's explanations behind one quiet "How it works"
// button; they float in a popover by it (SPEC §0.3), the dialog under it
// staying as it is. Warnings stay outside it. lines are shown one a row.
func HowItWorks(lines ...string) {
	k := nui.Tok()
	open := ui.NewSignal(false)
	label := nui.T("How it works")
	b := ui.ButtonBase().Style(s.Height(24), s.Gap(4), s.Justify(s.Start), s.AlignSelf(s.Start)).Label(label).Children(func() {
		nui.Icon("suggest", 12).Style(s.TextColor(k.Text3))
		nui.Faint(label).Style(s.TextColor(k.Text2))
	}).OnClick(func() { open.Set(!open.Peek()) })
	Popover(b, open, PopoverOpts{Width: 340}, func(func()) {
		for _, l := range lines {
			ui.Text(l).Style(s.FontSize(nui.FSXs), s.LineHeight(1.45), s.TextColor(k.Text2))
		}
	})
}
