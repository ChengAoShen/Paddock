package agentd

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

// A project folder that is not there was either deleted or is on a disk
// that is not connected now (the owner keeps projects on an external
// disk). The first is gone for good; the second comes back when the disk
// does, so its project stays listed.

// mountRoot is a folder disks are mounted under: a disk is the folder
// Depth levels below it (macOS /Volumes/<disk>; Linux /media/<user>/<disk>
// or /media/<disk>, so up to 2).
type mountRoot struct {
	Dir   string
	Depth int
}

// mountRoots are this system's (a test replaces them).
var mountRoots = func() []mountRoot {
	switch runtime.GOOS {
	case "darwin":
		return []mountRoot{{"/Volumes", 1}}
	case "linux", "freebsd", "openbsd", "netbsd":
		return []mountRoot{{"/run/media", 2}, {"/media", 2}, {"/mnt", 1}}
	}
	return nil
}()

// folderState says whether dir is there, deleted ("gone") or on a disk
// that is not connected ("away").
func folderState(dir string) string {
	_, err := os.Stat(dir)
	if !errors.Is(err, fs.ErrNotExist) {
		return ""
	}
	if diskAway(dir) {
		return "away"
	}
	return "gone"
}

// diskAway: the missing folder's disk is what is missing. On Windows, its
// drive or network share; elsewhere, the first missing folder on its way
// down is a disk's under a mount root.
func diskAway(dir string) bool {
	if v := filepath.VolumeName(dir); v != "" {
		_, err := os.Stat(v + string(filepath.Separator))
		return err != nil
	}
	dir = filepath.Clean(dir)
	for _, r := range mountRoots {
		rel, err := filepath.Rel(r.Dir, dir)
		if err != nil || rel == "." || strings.HasPrefix(rel, "..") {
			continue
		}
		parts := strings.Split(rel, string(filepath.Separator))
		at := r.Dir
		for i, p := range parts {
			at = filepath.Join(at, p)
			if _, err := os.Stat(at); errors.Is(err, fs.ErrNotExist) {
				return i < r.Depth
			}
		}
		return false
	}
	return false
}

// markGone sets DirGone (deleted) or DiskAway (its disk not connected) on
// this machine's sessions whose project folder is not there, looking at
// each folder once.
func markGone(list []Meta) {
	state := map[string]string{}
	for i, x := range list {
		if x.Node != "" && !IsLocalNode(x.Node) {
			continue
		}
		d := firstOf(x.Repo, x.Dir)
		if d == "" || !filepath.IsAbs(d) {
			continue
		}
		s, ok := state[d]
		if !ok {
			s = folderState(d)
			state[d] = s
		}
		list[i].DirGone, list[i].DiskAway = s == "gone", s == "away"
	}
}
