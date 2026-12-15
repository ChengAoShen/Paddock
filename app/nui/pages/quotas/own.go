package quotas

import (
	"github.com/egoist/mygo/ui"

	"paddock/app/nui"
)

// groupLabel is the light label over a group of the list.
func groupLabel(c *ui.Context, s string) {
	nui.SectLabel(c, s).Shrink(0)
}
