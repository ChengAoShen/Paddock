package selfupdate

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"paddock/internal/nodes"
)

var (
	buildOnce sync.Once
	builtDir  string
	buildErr  error
)

// fakes builds fakepaddock as 0.0.6, 0.0.7 and a 0.0.7 that does not
// start, once for the package's tests.
func fakes(t *testing.T) (old, good, broken string) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("the fake services stop on SIGTERM")
	}
	buildOnce.Do(func() {
		builtDir, buildErr = os.MkdirTemp("", "paddock-selfupdate-fakes-")
		if buildErr != nil {
			return
		}
		for name, flags := range map[string]string{
			"old":    "-X main.version=0.0.6",
			"good":   "-X main.version=0.0.7",
			"broken": "-X main.version=0.0.7 -X main.broken=1",
		} {
			out, err := exec.Command("go", "build", "-ldflags", flags, "-o", filepath.Join(builtDir, name), "./testdata/fakepaddock").CombinedOutput()
			if err != nil {
				buildErr = fmt.Errorf("%v: %s", err, out)
				return
			}
		}
	})
	if buildErr != nil {
		t.Fatal(buildErr)
	}
	return filepath.Join(builtDir, "old"), filepath.Join(builtDir, "good"), filepath.Join(builtDir, "broken")
}

// release is a release server: /latest.json, /v<version>/SHA256SUMS, its
// signature and the CLI.
type release struct {
	*httptest.Server
	version string
	bin     []byte
	sig     string // "" serves none
	sum     string // overrides the CLI's line
	asked   []string
	mu      sync.Mutex
}

func newRelease(t *testing.T, key ed25519.PrivateKey, version string, bin []byte) *release {
	r := &release{version: version, bin: bin}
	asset := nodes.CLIAsset(version, runtime.GOOS, runtime.GOARCH)
	sums := func() []byte {
		s := sha256.Sum256(r.bin)
		h := hex.EncodeToString(s[:])
		if r.sum != "" {
			h = r.sum
		}
		return []byte(strings.Repeat("0", 64) + "  paddock-" + version + "-mac-arm64.dmg\n" + h + "  " + asset + "\n")
	}
	r.sig = SignSums(key, sums())
	r.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
		r.mu.Lock()
		r.asked = append(r.asked, q.URL.Path)
		r.mu.Unlock()
		switch q.URL.Path {
		case "/latest.json":
			fmt.Fprintf(w, `{"version":%q}`, r.version)
		case "/v" + version + "/SHA256SUMS":
			w.Write(sums())
		case "/v" + version + "/SHA256SUMS.sig":
			if r.sig == "" {
				http.NotFound(w, q)
				return
			}
			w.Write([]byte(r.sig + "\n"))
		case "/v" + version + "/" + asset:
			w.Write(r.bin)
		default:
			http.NotFound(w, q)
		}
	}))
	t.Cleanup(r.Close)
	return r
}

func freePort(t *testing.T) int {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	return ln.Addr().(*net.TCPAddr).Port
}

// hubMachine is a Hub's machine: the CLI installed at exe (the old
// release) and its three services running from it.
type hubMachine struct {
	home, exe string
	ports     map[string]int
}

func newHubMachine(t *testing.T, old string) *hubMachine {
	t.Helper()
	dir := t.TempDir()
	m := &hubMachine{home: filepath.Join(dir, "home"), exe: filepath.Join(dir, "bin", "paddock"), ports: map[string]int{}}
	os.MkdirAll(filepath.Dir(m.exe), 0o755)
	os.MkdirAll(m.home, 0o700)
	copyFile(t, old, m.exe)
	t.Setenv("PADDOCK_HOME", m.home)
	for _, n := range ServiceOrder {
		m.ports[n] = freePort(t)
		cmd := exec.Command(m.exe, "svc", n, fmt.Sprint(m.ports[n]))
		cmd.Dir = m.home
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		go cmd.Wait()
	}
	t.Cleanup(func() {
		for _, n := range ServiceOrder {
			if s, ok := readRecord(m.home, n); ok && alive(s.PID) {
				stopProcess(s.PID, 2*time.Second)
			}
		}
	})
	deadline := time.Now().Add(10 * time.Second)
	for len(Running(m.home)) < 3 {
		if time.Now().After(deadline) {
			t.Fatalf("the services did not start: %v", Running(m.home))
		}
		time.Sleep(20 * time.Millisecond)
	}
	return m
}

func copyFile(t *testing.T, from, to string) {
	b, err := os.ReadFile(from)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(to, b, 0o755); err != nil {
		t.Fatal(err)
	}
}

func sameFile(t *testing.T, a, b string) bool {
	x, _ := os.ReadFile(a)
	y, _ := os.ReadFile(b)
	return len(x) > 0 && string(x) == string(y)
}

func (m *hubMachine) releases(t *testing.T) map[string]string {
	out := map[string]string{}
	for _, s := range Running(m.home) {
		if serving(m.ports[s.Name]) {
			out[s.Name] = s.Release
		}
	}
	return out
}

// The whole update: a signed release is fetched and checked, the binary
// replaced, and the three services come back on it.
func TestCLIUpdateRestarts(t *testing.T) {
	old, good, _ := fakes(t)
	pub, priv, _ := ed25519.GenerateKey(rand.Reader)
	bin, _ := os.ReadFile(good)
	rel := newRelease(t, priv, "0.0.7", bin)
	m := newHubMachine(t, old)

	c := &CLI{Home: m.home, Version: "0.0.6", Exe: m.exe, Source: nodes.BinarySource{Mirror: rel.URL, Releases: rel.URL}, Key: pub, StartWait: 20 * time.Second}
	ctx := context.Background()
	p, err := c.Check(ctx)
	if err != nil || !p.Available || p.Latest != "0.0.7" || p.Current != "0.0.6" || p.Manual != "" {
		t.Fatalf("check %+v %v", p, err)
	}
	var steps []string
	staged, err := c.Download(ctx, p, func(s string, pct int) { steps = append(steps, s) })
	if err != nil {
		t.Fatal(err)
	}
	if !sameFile(t, staged, good) || !strings.Contains(strings.Join(steps, ","), "downloading") || steps[len(steps)-1] != "verifying" {
		t.Fatalf("staged %s, steps %v", staged, steps)
	}
	before := Running(m.home)
	if err := finish(c.finishPlan(p, staged, "MacBook", before), nil); err != nil {
		t.Fatal(err)
	}
	r := LastResult(m.home)
	if r == nil || !r.OK || r.From != "0.0.6" || r.To != "0.0.7" || r.By != "MacBook" {
		t.Fatalf("result %+v", r)
	}
	if !sameFile(t, m.exe, good) || !sameFile(t, m.exe+".old", old) {
		t.Fatal("the binary was not replaced, or the old one not kept")
	}
	got := m.releases(t)
	for _, n := range ServiceOrder {
		if got[n] != "0.0.7" {
			t.Fatalf("services after the update: %v", got)
		}
	}
	for _, s := range before {
		if alive(s.PID) {
			t.Fatalf("%s of the old release still runs", s)
		}
	}
}

// A release whose services do not start: the old binary goes back and the
// services come back on it; the result says why.
func TestCLIUpdateRollsBack(t *testing.T) {
	old, _, broken := fakes(t)
	pub, priv, _ := ed25519.GenerateKey(rand.Reader)
	bin, _ := os.ReadFile(broken)
	rel := newRelease(t, priv, "0.0.7", bin)
	m := newHubMachine(t, old)
	c := &CLI{Home: m.home, Version: "0.0.6", Exe: m.exe, Source: nodes.BinarySource{Mirror: rel.URL, Releases: rel.URL}, Key: pub, StartWait: 4 * time.Second}
	ctx := context.Background()
	p, _ := c.Check(ctx)
	staged, err := c.Download(ctx, p, nil)
	if err != nil {
		t.Fatal(err)
	}
	err = finish(c.finishPlan(p, staged, "MacBook", Running(m.home)), nil)
	if err == nil || !strings.Contains(err.Error(), "rolled back to 0.0.6") {
		t.Fatalf("finish: %v", err)
	}
	if r := LastResult(m.home); r == nil || r.OK || !strings.Contains(r.Error, "did not start on 0.0.7") {
		t.Fatalf("result %+v", r)
	}
	if !sameFile(t, m.exe, old) {
		t.Fatal("the old binary is not back")
	}
	got := m.releases(t)
	for _, n := range ServiceOrder {
		if got[n] != "0.0.6" {
			t.Fatalf("services after the rollback: %v", got)
		}
	}
}

// The helper is the running release, not the new one: a new release that
// does not run at all is rolled back too.
func TestCLIInstallRollsBackThroughTheRunningRelease(t *testing.T) {
	old, _, broken := fakes(t)
	pub, priv, _ := ed25519.GenerateKey(rand.Reader)
	bin, _ := os.ReadFile(broken)
	rel := newRelease(t, priv, "0.0.7", bin)
	m := newHubMachine(t, old)
	c := &CLI{Home: m.home, Version: "0.0.6", Exe: m.exe, Source: nodes.BinarySource{Mirror: rel.URL, Releases: rel.URL}, Key: pub, StartWait: 3 * time.Second}
	ctx := context.Background()
	p, _ := c.Check(ctx)
	staged, err := c.Download(ctx, p, nil)
	if err != nil {
		t.Fatal(err)
	}
	restarting, err := c.Install(ctx, p, staged, "MacBook")
	if err != nil || !restarting {
		t.Fatalf("install: %v %v", restarting, err)
	}
	deadline := time.Now().Add(60 * time.Second)
	var r *Result
	for r == nil && time.Now().Before(deadline) {
		time.Sleep(200 * time.Millisecond)
		r = LastResult(m.home)
	}
	if r == nil || r.OK || !strings.Contains(r.Error, "rolled back to 0.0.6") || r.By != "MacBook" {
		b, _ := os.ReadFile(filepath.Join(m.home, "update.log"))
		t.Fatalf("result %+v; log %s", r, b)
	}
	if !sameFile(t, m.exe, old) {
		t.Fatal("the old binary is not back")
	}
	for _, n := range ServiceOrder {
		if got := m.releases(t); got[n] != "0.0.6" {
			t.Fatalf("services after the rollback: %v", got)
		}
	}
}

// Nothing is taken that the release key did not sign: no signature (a
// release before 0.0.6), another key's, or a CLI that is not the one
// SHA256SUMS lists. The binary stays as it was.
func TestCLIUpdateRefusesUnverified(t *testing.T) {
	pub, priv, _ := ed25519.GenerateKey(rand.Reader)
	_, otherKey, _ := ed25519.GenerateKey(rand.Reader)
	dir := t.TempDir()
	exe := filepath.Join(dir, "paddock")
	os.WriteFile(exe, []byte("the old cli"), 0o755)
	ctx := context.Background()

	for name, set := range map[string]func(r *release){
		"no signature":       func(r *release) { r.sig = "" },
		"another key":        func(r *release) { r.sig = SignSums(otherKey, []byte("x")) },
		"signature of other": func(r *release) { r.sig = SignSums(priv, []byte("other sums")) },
		// SHA256SUMS genuine and signed (below), the CLI served not the one it lists
		"bad checksum": func(r *release) { r.sum = strings.Repeat("ab", 32) },
	} {
		t.Run(name, func(t *testing.T) {
			rel := newRelease(t, priv, "0.0.7", []byte("a new cli"))
			set(rel)
			if name == "bad checksum" {
				// sign the SHA256SUMS that lists another CLI
				resp, err := http.Get(rel.URL + "/v0.0.7/SHA256SUMS")
				if err != nil {
					t.Fatal(err)
				}
				b := make([]byte, 4096)
				n, _ := resp.Body.Read(b)
				resp.Body.Close()
				rel.sig = SignSums(priv, b[:n])
			}
			c := &CLI{Home: t.TempDir(), Version: "0.0.6", Exe: exe, Source: nodes.BinarySource{Mirror: rel.URL, Releases: rel.URL}, Key: pub}
			p, err := c.Check(ctx)
			if err != nil || !p.Available {
				t.Fatal(p, err)
			}
			_, err = c.Download(ctx, p, nil)
			switch name {
			case "no signature":
				if !errors.Is(err, ErrUnsigned) {
					t.Fatalf("%v", err)
				}
			case "bad checksum":
				if err == nil || !strings.Contains(err.Error(), "SHA256SUMS") {
					t.Fatalf("%v", err)
				}
			default:
				if !errors.Is(err, ErrBadSignature) {
					t.Fatalf("%v", err)
				}
			}
			if b, _ := os.ReadFile(exe); string(b) != "the old cli" {
				t.Fatal("the binary changed")
			}
			if _, err := os.Stat(exe + ".new"); err == nil {
				t.Fatal("an unverified download was left")
			}
			// the CLI itself is not fetched before SHA256SUMS is verified
			if name != "bad checksum" {
				for _, a := range rel.asked {
					if strings.Contains(a, "paddock-cli-") {
						t.Fatalf("fetched %s before the signature was checked", a)
					}
				}
			}
		})
	}
}

// What the Hub decides: nothing newer, a development build, a place this
// user cannot write.
func TestCLICheck(t *testing.T) {
	_, priv, _ := ed25519.GenerateKey(rand.Reader)
	rel := newRelease(t, priv, "0.0.7", []byte("x"))
	dir := t.TempDir()
	exe := filepath.Join(dir, "paddock")
	os.WriteFile(exe, []byte("x"), 0o755)
	ctx := context.Background()
	c := &CLI{Home: t.TempDir(), Version: "0.0.7", Exe: exe, Source: nodes.BinarySource{Mirror: rel.URL, Releases: rel.URL}}
	if p, err := c.Check(ctx); err != nil || p.Available {
		t.Fatalf("up to date: %+v %v", p, err)
	}
	c.Version = "0.0.8"
	if p, _ := c.Check(ctx); p.Available {
		t.Fatal("newer than the latest offered an older one")
	}
	c.Version = "dev"
	if p, _ := c.Check(ctx); p.Available || p.Manual == "" {
		t.Fatalf("dev: %+v", p)
	}
	if runtime.GOOS != "windows" && os.Getuid() != 0 {
		c.Version = "0.0.6"
		os.Chmod(dir, 0o555)
		defer os.Chmod(dir, 0o755)
		if p, _ := c.Check(ctx); !p.Available || !strings.Contains(p.Manual, "cannot write") {
			t.Fatalf("read-only: %+v", p)
		}
	}
}

// Records: a live service that is still that program; a stale record is
// not one.
func TestServiceRecords(t *testing.T) {
	home := t.TempDir()
	if err := RecordService(home, "hub", 3537, "0.0.6"); err != nil {
		t.Fatal(err)
	}
	if rs := Running(home); len(rs) != 1 || rs[0].Name != "hub" || rs[0].PID != os.Getpid() || rs[0].Release != "0.0.6" {
		t.Fatalf("%+v", rs)
	}
	writeRecord(home, Service{Name: "gateway", PID: os.Getpid(), Exe: "/somewhere/else", Started: time.Now()})
	if rs := Running(home); len(rs) != 1 {
		t.Fatalf("a record of another program counted: %+v", rs)
	}
	s := Service{Name: "gateway", Exe: "/x/.paddock-node/bin/paddock-abc"}
	if got := logFor(home, s); got != "/x/.paddock-node/hub-gateway.log" {
		t.Fatal(got)
	}
	if got := logFor(home, Service{Name: "hub", Exe: s.Exe}); got != "/x/.paddock-node/hub.log" {
		t.Fatal(got)
	}
	if got := logFor(home, Service{Name: "agentd", Exe: s.Exe}); got != filepath.Join(home, "agentd.log") {
		t.Fatal(got)
	}
}
