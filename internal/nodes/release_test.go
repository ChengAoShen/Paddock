package nodes

import (
	"context"
	"errors"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func TestReleaseName(t *testing.T) {
	for in, want := range map[string]string{"": "dev", "dev": "dev", "0.0.0": "dev", "v0.0.6": "0.0.6", "0.0.6": "0.0.6"} {
		if got := ReleaseName(in); got != want {
			t.Errorf("ReleaseName(%q) = %q", in, got)
		}
	}
}

// The latest release: the mirror's latest.json, else GitHub's redirect.
func TestLatestRelease(t *testing.T) {
	mirror := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/latest.json" {
			w.Write([]byte(`{"version":"0.0.7","tag":"v0.0.7","assets":[]}`))
			return
		}
		http.NotFound(w, r)
	}))
	defer mirror.Close()
	v, err := BinarySource{Mirror: mirror.URL, Releases: mirror.URL + "/github"}.LatestRelease(context.Background())
	if err != nil || v != "0.0.7" {
		t.Fatalf("mirror: %q %v", v, err)
	}

	gh := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/o/r/releases/latest" {
			http.Redirect(w, r, "https://github.com/o/r/releases/tag/v0.0.8", http.StatusFound)
			return
		}
		http.NotFound(w, r)
	}))
	defer gh.Close()
	v, err = BinarySource{Mirror: gh.URL + "/mirror", Releases: gh.URL + "/o/r/releases/download"}.LatestRelease(context.Background())
	if err != nil || v != "0.0.8" {
		t.Fatalf("github: %q %v", v, err)
	}
	if _, err := (BinarySource{Mirror: gh.URL + "/nothing", Releases: gh.URL + "/nothing"}).LatestRelease(context.Background()); err == nil {
		t.Fatal("no latest release, no error")
	}
}

func TestReleaseFileAndFetchCLI(t *testing.T) {
	rel := newFakeRelease(t)
	rel.bins["1.2.3"] = []byte("the cli")
	src := BinarySource{Mirror: rel.URL, Releases: rel.URL}
	b, err := src.ReleaseFile(context.Background(), "1.2.3", "SHA256SUMS", 1<<20)
	if err != nil || len(b) == 0 {
		t.Fatal(b, err)
	}
	if _, err := src.ReleaseFile(context.Background(), "1.2.3", "SHA256SUMS.sig", 1<<20); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("a missing file: %v", err)
	}
	if _, err := src.ReleaseFile(context.Background(), "1.2.3", "SHA256SUMS", 10); err == nil || errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("too large: %v", err)
	}
	dst := filepath.Join(t.TempDir(), "paddock.new")
	if err := src.FetchCLI("v1.2.3", "linux", "arm64", dst, nil); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(dst); string(got) != "the cli" {
		t.Fatalf("%q", got)
	}
	rel.sums["1.2.3"] = "ff00000000000000000000000000000000000000000000000000000000000000"
	if err := src.FetchCLI("1.2.3", "linux", "arm64", dst+"2", nil); err == nil {
		t.Fatal("a CLI that does not match SHA256SUMS was kept")
	}
	if CLIAsset("v1.2.3", "windows", "amd64") != "paddock-cli-1.2.3-windows-amd64.exe" {
		t.Fatal(CLIAsset("v1.2.3", "windows", "amd64"))
	}
}

// Every machine reports the Paddock release it runs: the Hub, and a node.
func TestInfoReportsRelease(t *testing.T) {
	hub := startHub(t, t.TempDir(), 0)
	if got := hub.h.Statuses()[0].Info.Release; got != "dev" {
		t.Fatalf("a Hub without a version: %q", got)
	}
	hub.h.opts.Version = "0.0.6"
	if got := hub.h.Statuses()[0].Info.Release; got != "0.0.6" {
		t.Fatalf("hub release %q", got)
	}
	n := &Node{m: hub.m, opts: NodeOptions{Release: "v0.0.6"}}
	if got := n.Info().Release; got != "0.0.6" {
		t.Fatalf("node release %q", got)
	}
}
