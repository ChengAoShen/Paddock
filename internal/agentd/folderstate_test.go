package agentd

import (
	"os"
	"path/filepath"
	"testing"
)

// A folder missing because its disk is not connected is "away"; one
// deleted from a disk that is there, or outside the mount roots, "gone".
func TestFolderState(t *testing.T) {
	base := t.TempDir()
	vols, media := filepath.Join(base, "Volumes"), filepath.Join(base, "media")
	for _, d := range []string{filepath.Join(vols, "Extend1", "Projects", "here"), filepath.Join(media, "me", "usb"), filepath.Join(base, "home")} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	old := mountRoots
	mountRoots = []mountRoot{{vols, 1}, {media, 2}}
	defer func() { mountRoots = old }()
	for dir, want := range map[string]string{
		filepath.Join(vols, "Extend1", "Projects", "here"):    "",
		filepath.Join(vols, "Extend1", "Projects", "deleted"): "gone",
		filepath.Join(vols, "Extend2", "Projects", "app"):     "away",
		filepath.Join(media, "me", "usb", "deleted"):          "gone",
		filepath.Join(media, "me", "other", "app"):            "away",
		filepath.Join(media, "you", "disk", "app"):            "away",
		filepath.Join(base, "home", "deleted"):                "gone",
	} {
		if got := folderState(dir); got != want {
			t.Errorf("%s: %q, want %q", dir, got, want)
		}
	}
	list := []Meta{{ID: "a", Dir: filepath.Join(vols, "Extend2", "x")}, {ID: "b", Dir: filepath.Join(base, "home", "gone")}, {ID: "c", Dir: filepath.Join(vols, "Extend2", "x"), Node: "box"}}
	markGone(list)
	if !list[0].DiskAway || list[0].DirGone || !list[1].DirGone || list[1].DiskAway || list[2].DiskAway {
		t.Fatalf("%+v", list)
	}
}
