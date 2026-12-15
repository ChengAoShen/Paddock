package agentcfg

import (
	"fmt"
	"os"
	"regexp"
	"strconv"
	"strings"
	"sync"
)

// A program's own version, read once and kept: a launch must not run
// `--version` every time. The key is the binary's path with its size and
// modification time, so an update of the program is seen at once.
var (
	versionMu    sync.Mutex
	versionCache = map[string]string{}
)

var versionNums = regexp.MustCompile(`\d+(?:\.\d+)*`)

// parseVersion reads the first dotted number in s ("v2.1.3", "2.1.3 (Claude
// Code)", "1.0.0-beta.2"): its numbers, and whether a pre-release suffix
// ("-beta") follows. ok is false when s has no number.
func parseVersion(s string) (nums []int, pre bool, ok bool) {
	loc := versionNums.FindStringIndex(s)
	if loc == nil {
		return nil, false, false
	}
	for _, p := range strings.Split(s[loc[0]:loc[1]], ".") {
		n, err := strconv.Atoi(p)
		if err != nil {
			return nil, false, false
		}
		nums = append(nums, n)
	}
	rest := s[loc[1]:]
	return nums, strings.HasPrefix(rest, "-") && len(rest) > 1 && rest[1] != ' ', true
}

// CompareVersions orders two versions: -1, 0 or 1, and ok false when either
// has no number in it. Missing parts count as zero (2.1 is 2.1.0), and a
// pre-release ("-beta") is older than the same numbers without one. Build
// suffixes ("+abc") and text around the number are ignored.
func CompareVersions(a, b string) (int, bool) {
	x, xp, ok1 := parseVersion(a)
	y, yp, ok2 := parseVersion(b)
	if !ok1 || !ok2 {
		return 0, false
	}
	for i := 0; i < max(len(x), len(y)); i++ {
		var m, n int
		if i < len(x) {
			m = x[i]
		}
		if i < len(y) {
			n = y[i]
		}
		if m != n {
			if m < n {
				return -1, true
			}
			return 1, true
		}
	}
	switch {
	case xp && !yp:
		return -1, true
	case !xp && yp:
		return 1, true
	}
	return 0, true
}

// TooOld says whether version is older than the program's minimum. A
// program with no minimum, and a version that cannot be read, are never
// too old: an unknown version does not block.
func (a *Agent) TooOld(version string) bool {
	min := a.minimum(version)
	if min == "" {
		return false
	}
	c, ok := CompareVersions(version, min)
	return ok && c < 0
}

// minimum is the program's oldest version for the release line of
// version: Min, else MinVersion, whose comma-separated entries are told
// apart by their first number (Cursor's 2.x and 2026.x).
func (a *Agent) minimum(version string) string {
	if a == nil {
		return ""
	}
	if a.Min != "" {
		return a.Min
	}
	list := strings.Split(a.MinVersion, ",")
	if len(list) == 1 {
		return strings.TrimSpace(list[0])
	}
	major := func(v string) string {
		v = strings.TrimPrefix(strings.TrimSpace(v), "v")
		if i := strings.IndexAny(v, ".-+ "); i >= 0 {
			return v[:i]
		}
		return v
	}
	for _, m := range list {
		if major(m) == major(version) {
			return strings.TrimSpace(m)
		}
	}
	return ""
}

// UpdateMessage is what a launch on a too old version says.
func (a *Agent) UpdateMessage(version string) string {
	return fmt.Sprintf("Please update %s to %s or later (installed: %s).", a.Name, a.minimum(version), version)
}

// CheckVersion is nil when a session of the program may start: it has no
// minimum, it is not installed here (the launch says so itself), its
// version cannot be read, or the version is not older than the minimum.
// The version is asked of the program once per binary.
func CheckVersion(e Env, a *Agent) error {
	if a == nil || a.Min == "" && a.MinVersion == "" {
		return nil
	}
	p, err := e.look(a.Bin)
	if err != nil {
		return nil
	}
	if v := cachedVersion(e, p, a); a.TooOld(v) {
		return fmt.Errorf("%s", a.UpdateMessage(v))
	}
	return nil
}

func cachedVersion(e Env, path string, a *Agent) string {
	key := path
	if fi, err := os.Stat(path); err == nil {
		key = fmt.Sprintf("%s|%d|%d", path, fi.Size(), fi.ModTime().UnixNano())
	}
	versionMu.Lock()
	v, ok := versionCache[key]
	versionMu.Unlock()
	if ok {
		return v
	}
	v = e.version(path, a)
	if v != "" { // a failed ask is tried again next time
		versionMu.Lock()
		versionCache[key] = v
		versionMu.Unlock()
	}
	return v
}
