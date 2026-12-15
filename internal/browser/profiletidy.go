package browser

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
)

// The browser's profile keeps the person's sign-ins (cookies, saved
// logins, site storage) and, around them, what Chrome downloads or builds
// again by itself. Chrome's page cache is capped (DiskCacheSize); the
// models Chrome downloads for its own suggestions and page hints are not
// downloaded at all (noDownloads), and before Paddock starts the browser
// the caches below are emptied: compiled scripts and shaders, and the
// downloaded copies of Chrome's components (installed already, in their
// own folders). Never while a Chrome runs on the profile.

// rebuiltCaches are the profile's folders Chrome makes again as needed,
// relative to the profile.
var rebuiltCaches = []string{
	filepath.Join("Default", "Code Cache"),
	filepath.Join("Default", "GPUCache"),
	filepath.Join("Default", "DawnGraphiteCache"),
	filepath.Join("Default", "DawnWebGPUCache"),
	"GraphiteDawnCache",
	"GrShaderCache",
	"ShaderCache",
	"component_crx_cache",
	"optimization_guide_model_store",
}

// noDownloads turns off what downloads Chrome's on-device models for its
// suggestions and page hints (tens of MB the browser tool never uses).
var noDownloads = []string{"OptimizationGuideModelDownloading", "OptimizationHintsFetching", "OptimizationTargetPrediction", "OptimizationHints"}

// ProfileCacheBytes is what the profile's rebuilt caches and page cache
// hold now.
func ProfileCacheBytes(profile string) int64 {
	var n int64
	for _, c := range append(rebuiltCaches, filepath.Join("Default", "Cache")) {
		n += dirSize(filepath.Join(profile, c))
	}
	return n
}

// TidyProfile empties the rebuilt caches of profile, unless a Chrome runs
// on it. It returns the bytes freed.
func TidyProfile(profile string) int64 {
	if profileInUse(profile) {
		return 0
	}
	var freed int64
	for _, c := range rebuiltCaches {
		p := filepath.Join(profile, c)
		n := dirSize(p)
		if n == 0 {
			continue
		}
		if err := os.RemoveAll(p); err == nil {
			freed += n
		}
	}
	return freed
}

// profileInUse: a Chrome runs on profile. Chrome holds SingletonLock, a
// link to "<host>-<pid>", on macOS and Linux, and keeps lockfile open on
// Windows. What cannot be told counts as in use.
func profileInUse(profile string) bool {
	if runtime.GOOS == "windows" {
		lock := filepath.Join(profile, "lockfile")
		if _, err := os.Stat(lock); errors.Is(err, fs.ErrNotExist) {
			return false
		}
		return os.Remove(lock) != nil // open in a running Chrome: refused
	}
	t, err := os.Readlink(filepath.Join(profile, "SingletonLock"))
	if errors.Is(err, fs.ErrNotExist) {
		return false
	}
	if err != nil {
		return true
	}
	i := strings.LastIndexByte(t, '-')
	if i < 0 {
		return true
	}
	host, _ := os.Hostname()
	pid, err := strconv.Atoi(t[i+1:])
	if err != nil || t[:i] != host {
		return true // another machine's (a shared folder), or unreadable
	}
	return processRuns(pid)
}

func dirSize(dir string) int64 {
	var n int64
	_ = filepath.WalkDir(dir, func(_ string, d fs.DirEntry, err error) error {
		if err == nil && d.Type().IsRegular() {
			if fi, err := d.Info(); err == nil {
				n += fi.Size()
			}
		}
		return nil
	})
	return n
}
