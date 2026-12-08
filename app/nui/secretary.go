package nui

import (
	"github.com/egoist/mygo/ui"

	"paddock/app/shellicons"
)

// SecretaryIcon is the Secretary Bot's avatar key: Paddock's own mark
// (shellicons/logos/paddock.svg, drawn in one color).
const SecretaryIcon = "paddock"

// SecretaryAvatar is the Secretary Bot as a participant: Paddock's mark on
// a round tile, the accent's ink on its soft tint (legible light and dark).
// The agent program it runs on is never its avatar.
func SecretaryAvatar(c *ui.Context, size float32) ui.Element {
	k := Tok(c)
	return ui.Box(c).Size(size, size).Shrink(0).Radius(size / 2).Background(k.AccentSoft).Center().Label(T("Secretary Bot")).Children(func() {
		if s := shellicons.Logo(SecretaryIcon); s != nil {
			in := size * 0.62
			ui.Icon(c, s).Size(in, in).TextColor(k.AccentInk)
		}
	})
}
