package nui

import "github.com/egoist/mygo/ui"

// HowItWorks folds a dialog's explanations behind one quiet "How it
// works" line; warnings stay outside it. lines are shown, one per row,
// once it is opened.
func HowItWorks(c *ui.Context, lines ...string) {
	k := Tok(c)
	key := "how-it-works"
	if len(lines) > 0 {
		key += ":" + lines[0] // each fold its own, though at the same place
	}
	col := ui.Column(c.Key(key)).Gap(6)
	open := ui.Local(col, "open", func() bool { return false })
	col.Children(func() {
		label := T("How it works")
		b := ui.ButtonBase(c.Key("toggle")).Height(24).Gap(4).Justify(ui.Start).Label(label)
		b.Children(func() {
			icon := "chevron.right"
			if *open {
				icon = "chevron.down"
			}
			Icon(c, icon, 10).TextColor(k.Text3)
			ui.Text(c, label).FontSize(FSXs).TextColor(k.Text2)
		})
		if b.Clicked() {
			*open = !*open
		}
		if *open {
			for _, l := range lines {
				ui.Text(c, l).FontSize(FSXs).LineHeight(1.45).TextColor(k.Text3).Wrap()
			}
		}
	})
}
