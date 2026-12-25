package graph

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"paddock/app/nui/nuitest"
)

// 打开文件夹 opens straight on the folder browser: the trail, the 输入路径
// row and the primary 选这个文件夹.
func TestOpenFolderOpensTheBrowser(t *testing.T) {
	_, _, tt, _ := newAdvisorApp(t)
	tt.Key(0, ui.KeyN)
	nuitest.Settle(tt)
	nuitest.Click(t, tt, "Open a folder…")
	nuitest.Settle(tt)
	nuitest.Want(t, tt, "Choose this folder", "Type a path", "Cancel")
}
