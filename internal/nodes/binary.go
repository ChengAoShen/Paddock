package nodes

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"
)

// BinaryFinder returns the path of the `paddock` CLI for a platform, which
// a Hub uploads to an SSH node to run its agentd. What takes a while (a
// download) it reports through progress, which may be nil.
type BinaryFinder func(goos, goarch string, progress func(string)) (string, error)

// DefaultReleases is where Paddock's releases keep their files:
// <DefaultReleases>/v<version>/<name> (updates.github in app/mygo.json).
const DefaultReleases = "https://github.com/ChengAoShen/Paddock/releases/download"

// BinarySource says where a Hub gets the CLI for its nodes.
type BinarySource struct {
	// Home is the Hub's Paddock directory: copies fetched or built are
	// kept in home/bin as paddock-GOOS-GOARCH[.exe], each with a sidecar
	// (.json: the version and SHA-256 it was fetched for).
	Home string
	// Version is this Paddock's release version (0.0.5); "" or "dev" is a
	// build from source, which has no release to fetch from.
	Version string
	// Self: this executable is the CLI (cmd/paddock, run as the Hub from a
	// terminal), the one for its own platform. Never the desktop app's,
	// which is the app, not the CLI, and which macOS kills once taken out
	// of its signed bundle.
	Self bool
	// Bundled is the CLI shipped with the app for this machine's platform
	// (bin/paddock among its resources); "" or missing when none.
	Bundled string
	// Releases replaces DefaultReleases (tests).
	Releases string
	// HTTP downloads; nil means a client with a 10-minute timeout.
	HTTP *http.Client
}

// sidecar records what a copy in home/bin is.
type sidecar struct {
	Version string `json:"version"`
	SHA256  string `json:"sha256"`
}

// cliAsset is the name of a release's CLI for a platform.
func cliAsset(version, goos, goarch string) string {
	name := "paddock-cli-" + version + "-" + goos + "-" + goarch
	if goos == "windows" {
		name += ".exe"
	}
	return name
}

func (s BinarySource) dev() bool {
	return s.Version == "" || s.Version == "dev" || s.Version == "0.0.0"
}

func (s BinarySource) shownVersion() string {
	if s.dev() {
		return "development build"
	}
	return "v" + strings.TrimPrefix(s.Version, "v")
}

var buildMu sync.Mutex

// DefaultBinary finds the CLI for a node, the first of:
//
//  1. home/bin/paddock-GOOS-GOARCH[.exe] put there by hand (no sidecar),
//     or fetched or built for this version (its sidecar says so);
//  2. this executable, when it is the CLI (Self) and the node's platform
//     is this machine's;
//  3. the CLI shipped with the app (Bundled), for this machine's platform;
//  4. built from Paddock's source (PADDOCK_SRC, or, in a development
//     build, the module around the working directory) with GOOS/GOARCH
//     and CGO_ENABLED=0;
//  5. downloaded from the release of this version, checked against the
//     release's SHA256SUMS.
//
// What it fetches or builds it keeps in home/bin, with its sidecar.
func DefaultBinary(src BinarySource) BinaryFinder {
	return func(goos, goarch string, progress func(string)) (string, error) {
		if progress == nil {
			progress = func(string) {}
		}
		name := "paddock-" + goos + "-" + goarch
		if goos == "windows" {
			name += ".exe"
		}
		pre := filepath.Join(src.Home, "bin", name)
		fail := func(err error) error {
			return fmt.Errorf("Could not get Paddock's agent service for %s/%s (%s): %v. Put it at %s.", goos, goarch, src.shownVersion(), err, pre)
		}
		if src.cached(pre) {
			return pre, nil
		}
		local := goos == runtime.GOOS && goarch == runtime.GOARCH
		if src.Self && local {
			if exe, err := os.Executable(); err == nil && !strings.HasSuffix(strings.TrimSuffix(exe, ".exe"), ".test") {
				return exe, nil
			}
		}
		if src.Bundled != "" && local {
			if fi, err := os.Stat(src.Bundled); err == nil && fi.Mode().IsRegular() {
				return src.Bundled, nil
			}
		}
		code := os.Getenv("PADDOCK_SRC")
		if code == "" && src.dev() {
			code = findModule()
		}
		buildMu.Lock()
		defer buildMu.Unlock()
		if src.cached(pre) {
			return pre, nil
		}
		if err := os.MkdirAll(filepath.Dir(pre), 0o755); err != nil {
			return "", fail(err)
		}
		switch {
		case code != "":
			progress(fmt.Sprintf("Building Paddock for %s/%s…", goos, goarch))
			if err := build(code, goos, goarch, pre); err != nil {
				return "", fail(err)
			}
		case src.dev():
			return "", fail(errors.New("a development build has no release to download it from; set PADDOCK_SRC to Paddock's source to build it"))
		default:
			if err := src.fetch(goos, goarch, pre, progress); err != nil {
				return "", fail(err)
			}
		}
		if err := src.record(pre); err != nil {
			return "", fail(err)
		}
		return pre, nil
	}
}

// cached reports whether path is a copy to use: one put there by hand
// (no sidecar) or one kept for this version whose contents are unchanged.
func (s BinarySource) cached(path string) bool {
	if fi, err := os.Stat(path); err != nil || !fi.Mode().IsRegular() {
		return false
	}
	b, err := os.ReadFile(path + ".json")
	if errors.Is(err, os.ErrNotExist) {
		return true
	}
	var sc sidecar
	if err != nil || json.Unmarshal(b, &sc) != nil || sc.Version != s.wantVersion() {
		return false
	}
	sum, err := fileSHA256(path)
	return err == nil && sum == sc.SHA256
}

func (s BinarySource) wantVersion() string {
	if s.dev() {
		return "dev"
	}
	return strings.TrimPrefix(s.Version, "v")
}

// record writes path's sidecar.
func (s BinarySource) record(path string) error {
	sum, err := fileSHA256(path)
	if err != nil {
		return err
	}
	b, _ := json.Marshal(sidecar{Version: s.wantVersion(), SHA256: sum})
	return os.WriteFile(path+".json", b, 0o644)
}

func build(src, goos, goarch, dst string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, "go", "build", "-trimpath", "-ldflags=-s -w", "-o", dst+".tmp", "./cmd/paddock")
	cmd.Dir = src
	cmd.Env = append(os.Environ(), "GOOS="+goos, "GOARCH="+goarch, "CGO_ENABLED=0")
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("go build in %s: %v: %s", src, err, strings.TrimSpace(string(out)))
	}
	return os.Rename(dst+".tmp", dst)
}

// fetch downloads the release's CLI for the platform to dst, refusing one
// whose SHA-256 is not the one the release's SHA256SUMS lists.
func (s BinarySource) fetch(goos, goarch, dst string, progress func(string)) error {
	v := strings.TrimPrefix(s.Version, "v")
	base := s.Releases
	if base == "" {
		base = DefaultReleases
	}
	base = strings.TrimSuffix(base, "/") + "/v" + v + "/"
	hc := s.HTTP
	if hc == nil {
		hc = &http.Client{Timeout: 10 * time.Minute}
	}
	asset := cliAsset(v, goos, goarch)
	what := fmt.Sprintf("Getting Paddock for %s/%s…", goos, goarch)
	progress(what)

	resp, err := hc.Get(base + "SHA256SUMS")
	if err != nil {
		return fmt.Errorf("download SHA256SUMS: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("download %sSHA256SUMS: %s", base, resp.Status)
	}
	want := ""
	sc := bufio.NewScanner(io.LimitReader(resp.Body, 1<<20))
	for sc.Scan() {
		f := strings.Fields(sc.Text())
		if len(f) == 2 && strings.TrimPrefix(f[1], "*") == asset {
			want = strings.ToLower(f[0])
		}
	}
	if want == "" {
		return fmt.Errorf("the release's SHA256SUMS does not list %s", asset)
	}

	resp, err = hc.Get(base + asset)
	if err != nil {
		return fmt.Errorf("download %s: %w", asset, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("download %s%s: %s", base, asset, resp.Status)
	}
	tmp, err := os.CreateTemp(filepath.Dir(dst), filepath.Base(dst)+".*.part")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	h := sha256.New()
	pw := &progressWriter{total: resp.ContentLength, report: func(pct int) { progress(fmt.Sprintf("%s %d%%", what, pct)) }}
	_, err = io.Copy(io.MultiWriter(tmp, h, pw), resp.Body)
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return fmt.Errorf("download %s: %w", asset, err)
	}
	if got := hex.EncodeToString(h.Sum(nil)); got != want {
		return fmt.Errorf("%s does not match the release's SHA256SUMS (got %s, want %s)", asset, got[:12], want[:min(12, len(want))])
	}
	if err := os.Chmod(tmp.Name(), 0o755); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), dst)
}

// progressWriter reports a download's percentage when it changes by 5.
type progressWriter struct {
	total, n int64
	last     int
	report   func(pct int)
}

func (p *progressWriter) Write(b []byte) (int, error) {
	p.n += int64(len(b))
	if p.total > 0 {
		if pct := int(p.n * 100 / p.total); pct >= p.last+5 {
			p.last = pct - pct%5
			p.report(p.last)
		}
	}
	return len(b), nil
}

func fileSHA256(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}
