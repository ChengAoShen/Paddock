package browser

import (
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
)

// Chrome reads one --disable-features: the model downloads stay off and
// the browser's own list joins them.
func TestLaunchArgsOneDisableFeatures(t *testing.T) {
	b := New(t.TempDir())
	b.Args = []string{"--disable-features=Translate", "--lang=en"}
	var off []string
	for _, a := range b.launchArgs() {
		if v, ok := strings.CutPrefix(a, "--disable-features="); ok {
			off = append(off, v)
		}
	}
	if len(off) != 1 || !strings.Contains(off[0], "OptimizationGuideModelDownloading") || !strings.Contains(off[0], "Translate") {
		t.Fatalf("disable-features: %v", off)
	}
}

// The caches Chrome makes again are emptied before a start; sign-ins
// stay; nothing is touched while a Chrome runs on the profile.
func TestTidyProfileKeepsSignIns(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("SingletonLock")
	}
	p := t.TempDir()
	put := func(rel, s string) {
		t.Helper()
		f := filepath.Join(p, rel)
		os.MkdirAll(filepath.Dir(f), 0o700)
		if err := os.WriteFile(f, []byte(s), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	put("Default/Cookies", "c")
	put("Default/Login Data", "l")
	put("Default/Local Storage/leveldb/000003.log", "s")
	put("Default/Cache/Cache_Data/data_0", "page")
	put("Default/Code Cache/js/abc", strings.Repeat("j", 1000))
	put("component_crx_cache/x.crx", strings.Repeat("c", 1000))
	put("optimization_guide_model_store/m/model.tflite", strings.Repeat("m", 1000))

	// a Chrome runs on it (this test's pid stands for it)
	host, _ := os.Hostname()
	lock := filepath.Join(p, "SingletonLock")
	if err := os.Symlink(host+"-"+strconv.Itoa(os.Getpid()), lock); err != nil {
		t.Fatal(err)
	}
	if n := TidyProfile(p); n != 0 {
		t.Fatalf("freed %d while in use", n)
	}
	os.Remove(lock)
	// a lock a crashed Chrome left: not in use
	if err := os.Symlink(host+"-999999", lock); err != nil {
		t.Fatal(err)
	}
	if n := TidyProfile(p); n != 3000 {
		t.Fatalf("freed %d", n)
	}
	for _, keep := range []string{"Default/Cookies", "Default/Login Data", "Default/Local Storage/leveldb/000003.log", "Default/Cache/Cache_Data/data_0"} {
		if _, err := os.Stat(filepath.Join(p, keep)); err != nil {
			t.Errorf("%s gone", keep)
		}
	}
	for _, gone := range []string{"Default/Code Cache", "component_crx_cache", "optimization_guide_model_store"} {
		if _, err := os.Stat(filepath.Join(p, gone)); err == nil {
			t.Errorf("%s stayed", gone)
		}
	}
}
