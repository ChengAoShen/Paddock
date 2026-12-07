package hotupdate

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"testing/fstest"
	"time"
)

func keys(t *testing.T) (ed25519.PublicKey, ed25519.PrivateKey) {
	t.Helper()
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	return pub, priv
}

// site writes a built page bundle of version v into a temp dir.
func site(t *testing.T, v string) string {
	t.Helper()
	dir := t.TempDir()
	must(t, os.WriteFile(filepath.Join(dir, "index.html"), []byte("<h1>pages "+v+"</h1>"), 0o644))
	must(t, os.MkdirAll(filepath.Join(dir, "assets"), 0o755))
	must(t, os.WriteFile(filepath.Join(dir, "assets", "app.js"), []byte("console.log('"+v+"')"), 0o644))
	return dir
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

var builtin = fstest.MapFS{"index.html": {Data: []byte("<h1>pages 1.0.0</h1>")}}

func newUpdater(t *testing.T, root, feed string, pub ed25519.PublicKey, timeout time.Duration) *Updater {
	t.Helper()
	u, err := New(Options{Root: root, PublicKey: pub, ShellVersion: "1.0.0", FeedURL: feed,
		Builtin: builtin, BuiltinVersion: "1.0.0", ReadyTimeout: timeout})
	must(t, err)
	return u
}

func get(t *testing.T, u *Updater, p string) (string, string) {
	t.Helper()
	rec := httptest.NewRecorder()
	u.Handler().ServeHTTP(rec, httptest.NewRequest("GET", "mygo://localhost"+p, nil))
	return rec.Body.String(), rec.Header().Get("X-Paddock-Pages")
}

func TestVersionCompare(t *testing.T) {
	cases := []struct {
		a, b string
		want int
	}{
		{"1.0.0", "1.0.0", 0},
		{"1.0.1", "1.0.0", 1},
		{"1.10.0", "1.9.9", 1},
		{"v2.0.0", "1.99.99", 1},
		{"1.0.0-beta.1", "1.0.0", -1},
		{"1.0.0-beta.2", "1.0.0-beta.10", -1},
		{"1.0.0-alpha", "1.0.0-beta", -1},
		{"1.0.0-beta", "1.0.0-beta.1", -1},
		{"1.0.0+build.5", "1.0.0", 0},
	}
	for _, c := range cases {
		if got := CompareVersions(c.a, c.b); got != c.want {
			t.Errorf("Compare(%s, %s) = %d, want %d", c.a, c.b, got, c.want)
		}
	}
	for _, bad := range []string{"", "1", "1.2", "1.2.x", "1.2.3-"} {
		if _, err := ParseVersion(bad); err == nil {
			t.Errorf("ParseVersion(%q) succeeded", bad)
		}
	}
}

func TestManifestSignature(t *testing.T) {
	pub, priv := keys(t)
	_, m, err := Pack(site(t, "1.1.0"), Manifest{Version: "1.1.0", MinShell: "1.0.0", Channel: "stable"}, priv)
	must(t, err)
	must(t, m.Verify(pub))

	other, _ := keys(t)
	if err := m.Verify(other); !errors.Is(err, ErrSignature) {
		t.Fatalf("verify with another key: %v", err)
	}
	for name, edit := range map[string]func(*Manifest){
		"version":   func(m *Manifest) { m.Version = "9.9.9" },
		"min_shell": func(m *Manifest) { m.MinShell = "0.0.1" },
		"channel":   func(m *Manifest) { m.Channel = "beta" },
		"sha256":    func(m *Manifest) { m.SHA256 = strings.Repeat("0", 64) },
		"size":      func(m *Manifest) { m.Size++ },
	} {
		mm := m
		edit(&mm)
		if err := mm.Verify(pub); err == nil {
			t.Errorf("tampered %s still verifies", name)
		}
	}
	// Notes and URL are not covered: changing them keeps the signature.
	mm := m
	mm.Notes = "edited"
	must(t, mm.Verify(pub))
}

func TestKeyParsing(t *testing.T) {
	pub, priv := keys(t)
	enc := func(b []byte) string { return base64Std(b) }
	p, err := ParsePublicKey(enc(pub))
	must(t, err)
	if !p.Equal(pub) {
		t.Fatal("public key round trip")
	}
	k, err := ParsePrivateKey(enc(priv.Seed()))
	must(t, err)
	if !k.Equal(priv) {
		t.Fatal("seed round trip")
	}
	if _, err := ParsePublicKey("nope"); err == nil {
		t.Fatal("bad public key accepted")
	}
}

// feedServer serves a directory as a feed and counts requests.
func feedServer(t *testing.T, dir string) (*httptest.Server, *atomic.Int64) {
	var n atomic.Int64
	fs := http.FileServer(http.Dir(dir))
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n.Add(1)
		fs.ServeHTTP(w, r)
	}))
	t.Cleanup(srv.Close)
	return srv, &n
}

func TestCheckDownloadActivateReady(t *testing.T) {
	pub, priv := keys(t)
	feedDir := t.TempDir()
	srv, _ := feedServer(t, feedDir)
	root := t.TempDir()
	u := newUpdater(t, root, srv.URL, pub, time.Second)

	if body, ver := get(t, u, "/"); !strings.Contains(body, "1.0.0") || ver != "1.0.0" {
		t.Fatalf("builtin not served: %q %q", body, ver)
	}
	// Nothing published yet.
	if _, err := u.Check(context.Background()); err == nil {
		t.Fatal("check with no feed succeeded")
	}

	_, err := Publish(site(t, "1.1.0"), feedDir, Manifest{Version: "1.1.0", MinShell: "1.0.0", Notes: "Faster board"}, priv)
	must(t, err)
	m, err := u.Check(context.Background())
	must(t, err)
	if m.Version != "1.1.0" || !strings.HasPrefix(m.URL, srv.URL) {
		t.Fatalf("manifest %+v", m)
	}
	must(t, u.Download(context.Background(), m))
	st := u.Status()
	if st.Pending != "1.1.0" || st.PendingNotes != "Faster board" || st.Serving != "1.0.0" {
		t.Fatalf("after download: %+v", st)
	}
	// Downloaded but not activated: still the builtin, and the same
	// version is not offered again.
	if _, err := u.Check(context.Background()); !errors.Is(err, ErrNoUpdate) {
		t.Fatalf("second check: %v", err)
	}

	var rolled atomic.Value
	switched, err := u.Activate(func(v string) { rolled.Store(v) })
	must(t, err)
	if !switched {
		t.Fatal("not switched")
	}
	if body, ver := get(t, u, "/sessions/abc"); !strings.Contains(body, "1.1.0") || ver != "1.1.0" {
		t.Fatalf("route fallback after switch: %q %q", body, ver)
	}
	if body, _ := get(t, u, "/assets/app.js"); !strings.Contains(body, "1.1.0") {
		t.Fatalf("asset: %q", body)
	}
	if !u.Ready("1.1.0") {
		t.Fatal("ready for the served version returned false")
	}
	time.Sleep(1500 * time.Millisecond)
	if rolled.Load() != nil {
		t.Fatal("rolled back after ready")
	}
	if st := u.Status(); st.Trial || st.Current != "1.1.0" {
		t.Fatalf("after ready: %+v", st)
	}

	// The state survives a restart.
	u2 := newUpdater(t, root, srv.URL, pub, time.Second)
	if _, ver := get(t, u2, "/"); ver != "1.1.0" {
		t.Fatalf("after restart serving %s", ver)
	}
}

func TestRollbackWhenNotReady(t *testing.T) {
	pub, priv := keys(t)
	feedDir := t.TempDir()
	srv, _ := feedServer(t, feedDir)
	u := newUpdater(t, t.TempDir(), srv.URL, pub, 300*time.Millisecond)

	install := func(v string) {
		t.Helper()
		_, err := Publish(site(t, v), feedDir, Manifest{Version: v}, priv)
		must(t, err)
		m, err := u.Check(context.Background())
		must(t, err)
		must(t, u.Download(context.Background(), m))
	}

	install("1.1.0")
	_, err := u.Activate(nil)
	must(t, err)
	u.Ready("1.1.0")

	install("1.2.0")
	done := make(chan string, 1)
	_, err = u.Activate(func(v string) { done <- v })
	must(t, err)
	if _, ver := get(t, u, "/"); ver != "1.2.0" {
		t.Fatalf("serving %s", ver)
	}
	// Ready from the wrong version does not count.
	if u.Ready("1.1.0") {
		t.Fatal("ready from a version not served")
	}
	select {
	case v := <-done:
		if v != "1.2.0" {
			t.Fatalf("rolled back %s", v)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("no rollback")
	}
	st := u.Status()
	if st.Serving != "1.1.0" || st.Current != "1.1.0" || st.LastRolledBack != "1.2.0" || len(st.Failed) != 1 {
		t.Fatalf("after rollback: %+v", st)
	}
	// The failed version is never offered again.
	if _, err := u.Check(context.Background()); !errors.Is(err, ErrNoUpdate) {
		t.Fatalf("failed version offered again: %v", err)
	}
	if _, err := os.Stat(u.versionDir("1.2.0")); !os.IsNotExist(err) {
		t.Fatal("failed version kept on disk")
	}
	// A fixed release after it is.
	install("1.2.1")
}

func TestCrashDuringTrialRollsBackOnStart(t *testing.T) {
	pub, priv := keys(t)
	feedDir := t.TempDir()
	srv, _ := feedServer(t, feedDir)
	root := t.TempDir()
	u := newUpdater(t, root, srv.URL, pub, time.Hour)
	_, err := Publish(site(t, "1.1.0"), feedDir, Manifest{Version: "1.1.0"}, priv)
	must(t, err)
	m, err := u.Check(context.Background())
	must(t, err)
	must(t, u.Download(context.Background(), m))
	_, err = u.Activate(nil)
	must(t, err)
	// The app dies before the pages report ready; the next start rolls
	// back to the builtin.
	u2 := newUpdater(t, root, srv.URL, pub, time.Hour)
	st := u2.Status()
	if st.Serving != "1.0.0" || st.Current != "" || len(st.Failed) != 1 {
		t.Fatalf("after crash: %+v", st)
	}
}

func TestRejectsBadBundles(t *testing.T) {
	pub, priv := keys(t)
	ctx := context.Background()

	t.Run("hash", func(t *testing.T) {
		feedDir := t.TempDir()
		srv, _ := feedServer(t, feedDir)
		u := newUpdater(t, t.TempDir(), srv.URL, pub, time.Second)
		m, err := Publish(site(t, "1.1.0"), feedDir, Manifest{Version: "1.1.0"}, priv)
		must(t, err)
		// Swap the zip for another of the same size.
		zipPath := filepath.Join(feedDir, m.URL)
		b, _ := os.ReadFile(zipPath)
		b[len(b)/2] ^= 0xff
		must(t, os.WriteFile(zipPath, b, 0o644))
		mm, err := u.Check(ctx)
		must(t, err)
		if err := u.Download(ctx, mm); err == nil || !strings.Contains(err.Error(), "sha256") {
			t.Fatalf("tampered zip: %v", err)
		}
		if u.Status().Pending != "" {
			t.Fatal("tampered bundle pending")
		}
	})

	t.Run("signature", func(t *testing.T) {
		feedDir := t.TempDir()
		srv, _ := feedServer(t, feedDir)
		u := newUpdater(t, t.TempDir(), srv.URL, pub, time.Second)
		_, evil := keys(t)
		_, err := Publish(site(t, "1.1.0"), feedDir, Manifest{Version: "1.1.0"}, evil)
		must(t, err)
		if _, err := u.Check(ctx); !errors.Is(err, ErrSignature) {
			t.Fatalf("foreign signature: %v", err)
		}
	})

	t.Run("min shell", func(t *testing.T) {
		feedDir := t.TempDir()
		srv, _ := feedServer(t, feedDir)
		u := newUpdater(t, t.TempDir(), srv.URL, pub, time.Second)
		_, err := Publish(site(t, "2.0.0"), feedDir, Manifest{Version: "2.0.0", MinShell: "2.0.0"}, priv)
		must(t, err)
		if _, err := u.Check(ctx); !errors.Is(err, ErrNoUpdate) || !strings.Contains(err.Error(), "needs shell") {
			t.Fatalf("too new for the shell: %v", err)
		}
	})

	t.Run("not newer", func(t *testing.T) {
		feedDir := t.TempDir()
		srv, _ := feedServer(t, feedDir)
		u := newUpdater(t, t.TempDir(), srv.URL, pub, time.Second)
		_, err := Publish(site(t, "0.9.0"), feedDir, Manifest{Version: "0.9.0"}, priv)
		must(t, err)
		if _, err := u.Check(ctx); !errors.Is(err, ErrNoUpdate) {
			t.Fatalf("older than builtin: %v", err)
		}
	})

	t.Run("channel", func(t *testing.T) {
		feedDir := t.TempDir()
		srv, _ := feedServer(t, feedDir)
		u := newUpdater(t, t.TempDir(), srv.URL, pub, time.Second)
		_, err := Publish(site(t, "1.2.0-beta.1"), feedDir, Manifest{Version: "1.2.0-beta.1", Channel: "beta"}, priv)
		must(t, err)
		if _, err := u.Check(ctx); err == nil {
			t.Fatal("stable read the beta feed")
		}
		must(t, u.SetChannel("beta"))
		m, err := u.Check(ctx)
		must(t, err)
		if m.Version != "1.2.0-beta.1" {
			t.Fatalf("beta: %+v", m)
		}
	})

	t.Run("zip slip", func(t *testing.T) {
		var buf bytes.Buffer
		zw := zip.NewWriter(&buf)
		w, _ := zw.Create("../evil.html")
		_, _ = io.WriteString(w, "x")
		w, _ = zw.Create("index.html")
		_, _ = io.WriteString(w, "x")
		must(t, zw.Close())
		dir := filepath.Join(t.TempDir(), "out")
		if err := unzip(buf.Bytes(), dir); err == nil {
			t.Fatal("path escaping the bundle accepted")
		}
	})

	t.Run("no index", func(t *testing.T) {
		u := newUpdater(t, t.TempDir(), "", pub, time.Second)
		var buf bytes.Buffer
		zw := zip.NewWriter(&buf)
		w, _ := zw.Create("app.js")
		_, _ = io.WriteString(w, "x")
		must(t, zw.Close())
		if err := u.install(&Manifest{Version: "1.1.0"}, buf.Bytes()); err == nil {
			t.Fatal("bundle without index.html installed")
		}
	})
}

func TestManualRollbackAndPrune(t *testing.T) {
	pub, priv := keys(t)
	feedDir := t.TempDir()
	srv, _ := feedServer(t, feedDir)
	u := newUpdater(t, t.TempDir(), srv.URL, pub, time.Hour)
	if err := u.Rollback(); err == nil {
		t.Fatal("rollback from the builtin succeeded")
	}
	for _, v := range []string{"1.1.0", "1.2.0", "1.3.0"} {
		_, err := Publish(site(t, v), feedDir, Manifest{Version: v}, priv)
		must(t, err)
		m, err := u.Check(context.Background())
		must(t, err)
		must(t, u.Download(context.Background(), m))
		_, err = u.Activate(nil)
		must(t, err)
		u.Ready(v)
	}
	entries, _ := os.ReadDir(filepath.Join(u.opt.Root, "versions"))
	if len(entries) != 2 {
		t.Fatalf("kept %d versions, want current and previous", len(entries))
	}
	must(t, u.Rollback())
	if st := u.Status(); st.Serving != "1.2.0" || st.Previous != "" {
		t.Fatalf("after manual rollback: %+v", st)
	}
	b, _ := os.ReadFile(u.statePath())
	var st State
	must(t, json.Unmarshal(b, &st))
	if st.Current != "1.2.0" {
		t.Fatalf("state on disk: %+v", st)
	}
}

func base64Std(b []byte) string { return base64.StdEncoding.EncodeToString(b) }

// TestTwoBundlesAndNoIdleWrites: a pending download replaces the
// previous bundle (two on disk at most), and checks that find nothing
// leave state.json alone.
func TestTwoBundlesAndNoIdleWrites(t *testing.T) {
	pub, priv := keys(t)
	feedDir := t.TempDir()
	srv, _ := feedServer(t, feedDir)
	u := newUpdater(t, t.TempDir(), srv.URL, pub, time.Hour)
	for _, v := range []string{"1.1.0", "1.2.0"} {
		_, err := Publish(site(t, v), feedDir, Manifest{Version: v}, priv)
		must(t, err)
		m, err := u.Check(context.Background())
		must(t, err)
		must(t, u.Download(context.Background(), m))
		_, err = u.Activate(nil)
		must(t, err)
		u.Ready(v)
	}
	_, err := Publish(site(t, "1.3.0"), feedDir, Manifest{Version: "1.3.0"}, priv)
	must(t, err)
	m, err := u.Check(context.Background())
	must(t, err)
	must(t, u.Download(context.Background(), m))
	entries, _ := os.ReadDir(filepath.Join(u.opt.Root, "versions"))
	if len(entries) != 2 {
		t.Fatalf("kept %d versions with one pending, want 2", len(entries))
	}
	if st := u.Status(); st.Current != "1.2.0" || st.Pending != "1.3.0" || st.Previous != "" {
		t.Fatalf("status: %+v", st)
	}
	_, err = u.Activate(nil)
	must(t, err)
	u.Ready("1.3.0")
	fi, err := os.Stat(u.statePath())
	must(t, err)
	for range 3 {
		if _, err := u.Check(context.Background()); !errors.Is(err, ErrNoUpdate) {
			t.Fatalf("check: %v", err)
		}
	}
	u.Ready("1.3.0")
	fi2, err := os.Stat(u.statePath())
	must(t, err)
	if !fi2.ModTime().Equal(fi.ModTime()) || !os.SameFile(fi, fi2) {
		t.Fatal("state.json was rewritten by checks that found nothing")
	}
}
