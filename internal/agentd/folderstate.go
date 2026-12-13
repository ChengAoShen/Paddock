package agentd

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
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
// drive or network share. On Linux, by the mount table first: the nearest
// folder on its way down that is there is a mount point with nothing
// mounted (a disk in /etc/fstab leaves its mount point when unplugged), or
// has a disk mounted, which is there (the folder was deleted from it).
// Then, and on macOS, the first missing folder on its way down is a disk's
// under a mount root.
func diskAway(dir string) bool {
	if v := filepath.VolumeName(dir); v != "" {
		_, err := os.Stat(v + string(filepath.Separator))
		return err != nil
	}
	dir = filepath.Clean(dir)
	if mt := readMounts(); mt != nil {
		at := dir
		for {
			if _, err := os.Stat(at); err == nil || filepath.Dir(at) == at {
				break
			}
			at = filepath.Dir(at)
		}
		switch {
		case mt.mounted[at]:
			return false
		case mt.declared[at]:
			return true
		}
	}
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

// mounts are this machine's mount points: those with a disk mounted now
// (/proc/self/mountinfo) and those declared (/etc/fstab).
type mounts struct {
	mounted, declared map[string]bool
}

// mountInfo and fstab are where the mount table is read (Linux; a test
// gives its own). No mount table elsewhere.
var mountInfo, fstab = func() (string, string) {
	if runtime.GOOS == "linux" {
		return "/proc/self/mountinfo", "/etc/fstab"
	}
	return "", ""
}()

// readMounts reads the mount table; nil when there is none.
func readMounts() *mounts {
	if mountInfo == "" {
		return nil
	}
	b, err := os.ReadFile(mountInfo)
	if err != nil {
		return nil
	}
	mt := &mounts{mounted: map[string]bool{}, declared: map[string]bool{}}
	for _, line := range strings.Split(string(b), "\n") {
		// id parent major:minor root mountpoint options …
		if f := strings.Fields(line); len(f) >= 5 {
			mt.mounted[filepath.Clean(unescapeMount(f[4]))] = true
		}
	}
	if b, err := os.ReadFile(fstab); err == nil {
		for _, line := range strings.Split(string(b), "\n") {
			// device mountpoint type options …
			if f := strings.Fields(line); len(f) >= 2 && !strings.HasPrefix(f[0], "#") && strings.HasPrefix(f[1], "/") {
				mt.declared[filepath.Clean(unescapeMount(f[1]))] = true
			}
		}
	}
	return mt
}

// unescapeMount undoes the mount table's octal escapes (\040 a space).
func unescapeMount(s string) string {
	if !strings.Contains(s, "\\") {
		return s
	}
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] == '\\' && i+4 <= len(s) {
			if n, err := strconv.ParseUint(s[i+1:i+4], 8, 8); err == nil {
				b.WriteByte(byte(n))
				i += 3
				continue
			}
		}
		b.WriteByte(s[i])
	}
	return b.String()
}

// markGone sets DirGone (deleted) or DiskAway (its disk not connected) on
// this machine's sessions whose project folder is not there, looking at
// each folder once. The project folder is the repository's, not the
// session's own worktree: housekeeping removes a worktree once its branch
// is merged, and that must not make the project count as deleted.
func markGone(list []Meta) {
	state := map[string]string{}
	for i, x := range list {
		if x.Node != "" && !IsLocalNode(x.Node) {
			continue
		}
		d := projectFolder(x)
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

// projectFolder is the folder of the project a session belongs to: its
// repository (or main checkout) rather than the worktree it works in.
func projectFolder(x Meta) string {
	if d := firstOf(x.Repo, x.Checkout); d != "" {
		return d
	}
	sep := string(filepath.Separator)
	if i := strings.LastIndex(x.Dir, sep+".paddock"+sep+"worktrees"+sep); i > 0 {
		return x.Dir[:i]
	}
	return x.Dir
}
