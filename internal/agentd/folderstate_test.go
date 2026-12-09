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
	oi, of := mountInfo, fstab
	mountInfo, fstab = "", "" // macOS: no mount table
	defer func() { mountRoots, mountInfo, fstab = old, oi, of }()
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
	t.Run("linux mount table", func(t *testing.T) {
		data, usb := filepath.Join(base, "data"), filepath.Join(media, "usb")
		for _, d := range []string{filepath.Join(data, "disk"), filepath.Join(data, "my disk"), filepath.Join(data, "big", "here"), filepath.Join(usb, "here")} {
			if err := os.MkdirAll(d, 0o755); err != nil {
				t.Fatal(err)
			}
		}
		info, tab := filepath.Join(base, "mountinfo"), filepath.Join(base, "fstab")
		if err := os.WriteFile(info, []byte("22 1 8:1 / / rw - ext4 /dev/sda1 rw\n"+
			"40 22 8:17 / "+filepath.Join(data, "big")+" rw - ext4 /dev/sdb1 rw\n"+
			"41 22 8:33 / "+usb+" rw - vfat /dev/sdc1 rw\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(tab, []byte("# a comment\nUUID=1 / ext4 defaults 0 1\n"+
			"UUID=2 "+filepath.Join(data, "disk")+" ext4 nofail 0 2\n"+
			"UUID=3 "+filepath.Join(data, `my\040disk`)+" ext4 nofail 0 2\n"+
			"UUID=4 "+filepath.Join(data, "big")+" ext4 nofail 0 2\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		mi, mf := mountInfo, fstab
		mountInfo, fstab = info, tab
		defer func() { mountInfo, fstab = mi, mf }()
		for dir, want := range map[string]string{
			filepath.Join(data, "disk", "Projects", "app"):     "away", // in fstab, unplugged: its mount point is there, empty
			filepath.Join(data, "my disk", "app"):              "away",
			filepath.Join(data, "big", "deleted"):              "gone", // mounted: deleted from it
			filepath.Join(usb, "deleted"):                      "gone", // a disk mounted straight under /media
			filepath.Join(media, "me", "other", "app"):         "away", // the desktop's mount point, taken away with the disk
			filepath.Join(base, "home", "deleted"):             "gone",
			filepath.Join(vols, "Extend1", "Projects", "gone"): "gone",
		} {
			if got := folderState(dir); got != want {
				t.Errorf("%s: %q, want %q", dir, got, want)
			}
		}
	})
	list := []Meta{{ID: "a", Dir: filepath.Join(vols, "Extend2", "x")}, {ID: "b", Dir: filepath.Join(base, "home", "gone")}, {ID: "c", Dir: filepath.Join(vols, "Extend2", "x"), Node: "box"}}
	markGone(list)
	if !list[0].DiskAway || list[0].DirGone || !list[1].DirGone || list[1].DiskAway || list[2].DiskAway {
		t.Fatalf("%+v", list)
	}
}
