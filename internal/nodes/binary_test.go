package nodes

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
)

// fakeRelease serves releases as GitHub does: /v<version>/SHA256SUMS and
// /v<version>/paddock-cli-<version>-<os>-<arch>. sums overrides the
// SHA-256 listed for a version's CLI.
type fakeRelease struct {
	*httptest.Server
	bins  map[string][]byte // version -> the CLI for linux/arm64
	sums  map[string]string
	gets  atomic.Int32
	asked []string
}

func newFakeRelease(t *testing.T) *fakeRelease {
	f := &fakeRelease{bins: map[string][]byte{}, sums: map[string]string{}}
	f.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.gets.Add(1)
		f.asked = append(f.asked, r.URL.Path)
		parts := strings.Split(strings.TrimPrefix(r.URL.Path, "/"), "/")
		if len(parts) != 2 {
			http.NotFound(w, r)
			return
		}
		v := strings.TrimPrefix(parts[0], "v")
		bin, ok := f.bins[v]
		if !ok {
			http.NotFound(w, r)
			return
		}
		asset := cliAsset(v, "linux", "arm64")
		switch parts[1] {
		case "SHA256SUMS":
			sum := sha256.Sum256(bin)
			s := hex.EncodeToString(sum[:])
			if o := f.sums[v]; o != "" {
				s = o
			}
			fmt.Fprintf(w, "%s  paddock-%s-linux-arm64.tar.gz\n%s  %s\n", strings.Repeat("0", 64), v, s, asset)
		case asset:
			w.Header().Set("Content-Length", fmt.Sprint(len(bin)))
			w.Write(bin)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(f.Close)
	return f
}

func TestDefaultBinaryDownloads(t *testing.T) {
	t.Setenv("PADDOCK_SRC", "")
	rel := newFakeRelease(t)
	rel.bins["1.2.3"] = []byte(strings.Repeat("paddock 1.2.3 for linux/arm64\n", 4000))
	home := t.TempDir()
	src := BinarySource{Home: home, Version: "1.2.3", Releases: rel.URL}
	var said []string
	path, err := DefaultBinary(src)("linux", "arm64", func(s string) { said = append(said, s) })
	if err != nil {
		t.Fatal(err)
	}
	if want := filepath.Join(home, "bin", "paddock-linux-arm64"); path != want {
		t.Fatalf("path %s, want %s", path, want)
	}
	if b, _ := os.ReadFile(path); string(b) != string(rel.bins["1.2.3"]) {
		t.Fatal("the copy is not the release's CLI")
	}
	if len(said) == 0 || said[0] != "Getting Paddock for linux/arm64…" || !strings.HasSuffix(said[len(said)-1], "100%") {
		t.Fatalf("progress %q", said)
	}
	if runtime.GOOS != "windows" {
		if fi, _ := os.Stat(path); fi.Mode()&0o111 == 0 {
			t.Fatalf("mode %v: not executable", fi.Mode())
		}
	}
	if _, err := os.Stat(path + ".json"); err != nil {
		t.Fatal("no sidecar:", err)
	}

	// kept for the version: asked nothing again
	n := rel.gets.Load()
	if _, err := DefaultBinary(src)("linux", "arm64", nil); err != nil {
		t.Fatal(err)
	}
	if rel.gets.Load() != n {
		t.Fatalf("fetched again: %v", rel.asked)
	}

	// another version of the Hub fetches its own
	rel.bins["1.2.4"] = []byte("paddock 1.2.4")
	src.Version = "1.2.4"
	if _, err := DefaultBinary(src)("linux", "arm64", nil); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(path); string(b) != "paddock 1.2.4" {
		t.Fatalf("still the old copy: %.20q", b)
	}
	if rel.asked[len(rel.asked)-1] != "/v1.2.4/paddock-cli-1.2.4-linux-arm64" {
		t.Fatalf("asked %v", rel.asked)
	}

	// a copy changed since it was fetched is fetched again
	os.WriteFile(path, []byte("changed"), 0o755)
	if _, err := DefaultBinary(src)("linux", "arm64", nil); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(path); string(b) != "paddock 1.2.4" {
		t.Fatalf("kept the changed copy: %q", b)
	}
}

func TestDefaultBinaryRefusesWrongHash(t *testing.T) {
	t.Setenv("PADDOCK_SRC", "")
	rel := newFakeRelease(t)
	rel.bins["1.2.3"] = []byte("not what the sums say")
	rel.sums["1.2.3"] = strings.Repeat("ab", 32)
	home := t.TempDir()
	_, err := DefaultBinary(BinarySource{Home: home, Version: "1.2.3", Releases: rel.URL})("linux", "arm64", nil)
	if err == nil {
		t.Fatal("took a CLI whose SHA-256 is not the release's")
	}
	pre := filepath.Join(home, "bin", "paddock-linux-arm64")
	for _, want := range []string{"Could not get Paddock's agent service for linux/arm64 (v1.2.3)", "SHA256SUMS", "Put it at " + pre + "."} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error %q lacks %q", err, want)
		}
	}
	if left, _ := filepath.Glob(filepath.Join(home, "bin", "*")); len(left) != 0 {
		t.Fatalf("left %v", left)
	}

	// a release without that version says what is missing
	_, err = DefaultBinary(BinarySource{Home: home, Version: "9.9.9", Releases: rel.URL})("linux", "arm64", nil)
	if err == nil || !strings.Contains(err.Error(), "404") {
		t.Fatalf("missing release: %v", err)
	}
}

func TestDefaultBinaryLocalChoices(t *testing.T) {
	t.Setenv("PADDOCK_SRC", "")
	t.Chdir(t.TempDir()) // no Paddock source around
	home := t.TempDir()
	name := "paddock-" + runtime.GOOS + "-" + runtime.GOARCH
	if runtime.GOOS == "windows" {
		name += ".exe"
	}

	// a development build without the source has nowhere to get it
	_, err := DefaultBinary(BinarySource{Home: home, Version: "dev"})(runtime.GOOS, runtime.GOARCH, nil)
	if err == nil || !strings.Contains(err.Error(), "PADDOCK_SRC") || !strings.Contains(err.Error(), "development build") {
		t.Fatalf("dev without source: %v", err)
	}

	// the app's own executable is never taken for the CLI; the CLI
	// shipped with it is
	bundled := filepath.Join(t.TempDir(), "paddock")
	os.WriteFile(bundled, []byte("bundled"), 0o755)
	got, err := DefaultBinary(BinarySource{Home: home, Version: "1.2.3", Bundled: bundled})(runtime.GOOS, runtime.GOARCH, nil)
	if err != nil || got != bundled {
		t.Fatalf("bundled: %s, %v", got, err)
	}

	// one put in home/bin by hand (no sidecar) comes first
	own := filepath.Join(home, "bin", name)
	os.MkdirAll(filepath.Dir(own), 0o755)
	os.WriteFile(own, []byte("mine"), 0o755)
	got, err = DefaultBinary(BinarySource{Home: home, Version: "1.2.3", Bundled: bundled})(runtime.GOOS, runtime.GOARCH, nil)
	if err != nil || got != own {
		t.Fatalf("by hand: %s, %v", got, err)
	}
}
