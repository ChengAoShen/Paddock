package graph

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

// 打开文件夹 opens straight on the folder browser: the trail, the 输入路径
// row and the primary 选这个文件夹.
func TestOpenFolderOpensTheBrowser(t *testing.T) {
	_, _, tt, _ := newAdvisorApp(t)
	tt.Key(0, ui.KeyN)
	frames(tt, 3, 16*time.Millisecond)
	if err := tt.Click("Open a folder…"); err != nil {
		t.Fatal(err)
	}
	frames(tt, 8, 16*time.Millisecond)
	shot(t, tt, "folder-browser-1440.png")
	for _, s := range []string{"Choose this folder", "Type a path", "Cancel"} {
		if !tt.HasText(s) {
			t.Errorf("no %q on the folder browser: %q", s, tt.Texts())
		}
	}
}
