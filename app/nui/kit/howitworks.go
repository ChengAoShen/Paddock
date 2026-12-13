package kit

import (
	"github.com/egoist/mygo/ui"

	"paddock/app/nui"
)

// HowItWorks puts a dialog's explanations behind one quiet "How it works"
// button; they float in a popover by it (SPEC §0.3), the dialog under it
// staying as it is. Warnings stay outside it. lines are shown one a row.
func HowItWorks(c *ui.Context, lines ...string) {
	k := nui.Tok(c)
	key := "how-it-works"
	if len(lines) > 0 {
		key += ":" + lines[0] // each its own, though at the same place
	}
	row := ui.Row(c.Key(key)).AlignSelf(ui.Start)
	open := ui.Local(row, "open", func() bool { return false })
	row.Children(func() {
		label := nui.T("How it works")
		b := ui.ButtonBase(c.Key("toggle")).Height(24).Gap(4).Justify(ui.Start).Label(label)
		b.Children(func() {
			nui.Icon(c, "suggest", 12).TextColor(k.Text3)
			ui.Text(c, label).FontSize(nui.FSXs).TextColor(k.Text2)
		})
		if b.Clicked() {
			*open = !*open
		}
		Popover(c, b, open, PopoverOpts{Width: 340}, func() {
			for _, l := range lines {
				ui.Text(c, l).FontSize(nui.FSXs).LineHeight(1.45).TextColor(k.Text2).Wrap()
			}
		})
	})
}
