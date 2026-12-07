package hotupdate

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"
)

// DefaultReadyTimeout is how long a newly switched-to bundle has to report
// ready before it is rolled back.
const DefaultReadyTimeout = 10 * time.Second

// MaxBundle bounds a bundle's zip and its unpacked size.
const MaxBundle = 64 << 20

// Options configure an Updater.
type Options struct {
	// Root is the directory the updater owns: state.json and versions/.
	Root string
	// PublicKey verifies manifests.
	PublicKey ed25519.PublicKey
	// ShellVersion is the running shell's version, compared with
	// Manifest.MinShell.
	ShellVersion string
	// Channel is the feed to follow: "stable" (default) or "beta".
	Channel string
	// FeedURL is the base URL of the feeds: <FeedURL>/<channel>.json.
	FeedURL string
	// Builtin is the bundle compiled into the shell, served when no
	// downloaded bundle is active, and BuiltinVersion its version.
	Builtin        fs.FS
	BuiltinVersion string
	// HTTP makes the requests; http.DefaultClient when nil.
	HTTP *http.Client
	// ReadyTimeout is DefaultReadyTimeout when zero.
	ReadyTimeout time.Duration
	// Logf logs; nothing when nil.
	Logf func(format string, args ...any)
}

// State is what the updater keeps in state.json.
type State struct {
	Channel string `json:"channel,omitempty"`
	// Current is the active downloaded version; "" serves the builtin.
	Current string `json:"current,omitempty"`
	// Previous is the version Current replaced, kept to roll back to.
	Previous string `json:"previous,omitempty"`
	// Pending is downloaded and verified, waiting for the next load.
	Pending string `json:"pending,omitempty"`
	// Trial is set while Current has not reported ready since it was
	// switched to. A shell that starts with Trial set rolls back: the
	// new bundle crashed or hung the last run.
	Trial bool `json:"trial,omitempty"`
	// Failed are versions that were rolled back, never offered again.
	Failed []string `json:"failed,omitempty"`
	// Manifests of the versions on disk, for their notes and dates.
	Manifests map[string]Manifest `json:"manifests,omitempty"`
	// Checked is when a feed was last read.
	Checked time.Time `json:"checked,omitzero"`
}

// Status is a snapshot for the UI.
type Status struct {
	Channel        string    `json:"channel"`
	Serving        string    `json:"serving"` // the version the pages come from
	Builtin        string    `json:"builtin"`
	Current        string    `json:"current,omitempty"`
	Previous       string    `json:"previous,omitempty"`
	Pending        string    `json:"pending,omitempty"`
	PendingNotes   string    `json:"pending_notes,omitempty"`
	Trial          bool      `json:"trial"`
	Failed         []string  `json:"failed,omitempty"`
	Checked        time.Time `json:"checked,omitzero"`
	LastError      string    `json:"last_error,omitempty"`
	LastRolledBack string    `json:"last_rolled_back,omitempty"`
}

// Updater checks for, installs and serves page bundles.
type Updater struct {
	opt Options

	mu         sync.Mutex
	st         State
	serving    fs.FS
	servingVer string
	trialTimer *time.Timer
	onRollback func(failed string)
	lastErr    string
	rolledBack string
	// saved is what state.json holds: a save that changes nothing
	// writes nothing.
	saved []byte
}

// New opens the updater's state under opt.Root. A bundle left in trial by
// the previous run is rolled back first.
func New(opt Options) (*Updater, error) {
	if opt.Root == "" {
		return nil, errors.New("hotupdate: no root")
	}
	if opt.ReadyTimeout == 0 {
		opt.ReadyTimeout = DefaultReadyTimeout
	}
	if opt.HTTP == nil {
		opt.HTTP = http.DefaultClient
	}
	if err := os.MkdirAll(filepath.Join(opt.Root, "versions"), 0o755); err != nil {
		return nil, err
	}
	u := &Updater{opt: opt}
	if b, err := os.ReadFile(u.statePath()); err == nil {
		u.saved = b
		if err := json.Unmarshal(b, &u.st); err != nil {
			u.logf("hotupdate: state unreadable, starting over: %v", err)
			u.st = State{}
		}
	}
	if opt.Channel != "" {
		u.st.Channel = opt.Channel
	}
	if u.st.Channel == "" {
		u.st.Channel = "stable"
	}
	if u.st.Trial && u.st.Current != "" {
		u.logf("hotupdate: %s never reported ready, rolling back", u.st.Current)
		u.rollbackLocked()
	}
	// A current version that is gone, or older than the builtin (a new
	// shell shipped newer pages), falls back to the builtin.
	if u.st.Current != "" && (!u.hasVersion(u.st.Current) || u.olderThanBuiltin(u.st.Current)) {
		u.st.Current, u.st.Trial = "", false
	}
	if u.st.Previous != "" && !u.hasVersion(u.st.Previous) {
		u.st.Previous = ""
	}
	if u.st.Pending != "" && (!u.hasVersion(u.st.Pending) || u.olderThanBuiltin(u.st.Pending)) {
		u.st.Pending = ""
	}
	u.serveLocked()
	u.pruneLocked()
	if err := u.saveLocked(); err != nil {
		return nil, err
	}
	return u, nil
}

func (u *Updater) logf(format string, args ...any) {
	if u.opt.Logf != nil {
		u.opt.Logf(format, args...)
	}
}

func (u *Updater) statePath() string          { return filepath.Join(u.opt.Root, "state.json") }
func (u *Updater) versionDir(v string) string { return filepath.Join(u.opt.Root, "versions", v) }

func (u *Updater) hasVersion(v string) bool {
	_, err := os.Stat(filepath.Join(u.versionDir(v), "index.html"))
	return err == nil
}

func (u *Updater) olderThanBuiltin(v string) bool {
	return u.opt.BuiltinVersion != "" && CompareVersions(v, u.opt.BuiltinVersion) <= 0
}

// saveLocked writes state.json when it changed.
func (u *Updater) saveLocked() error {
	b, err := json.MarshalIndent(u.st, "", "  ")
	if err != nil {
		return err
	}
	if bytes.Equal(b, u.saved) {
		return nil
	}
	tmp := u.statePath() + ".tmp"
	if err := os.WriteFile(tmp, b, 0o644); err != nil {
		return err
	}
	if err := os.Rename(tmp, u.statePath()); err != nil {
		return err
	}
	u.saved = b
	return nil
}

// serveLocked points the handler at Current, or the builtin.
func (u *Updater) serveLocked() {
	if u.st.Current != "" {
		u.serving, u.servingVer = os.DirFS(u.versionDir(u.st.Current)), u.st.Current
		return
	}
	u.serving, u.servingVer = u.opt.Builtin, u.opt.BuiltinVersion
}

// Status reports the updater's state.
func (u *Updater) Status() Status {
	u.mu.Lock()
	defer u.mu.Unlock()
	s := Status{Channel: u.st.Channel, Serving: u.servingVer, Builtin: u.opt.BuiltinVersion,
		Current: u.st.Current, Previous: u.st.Previous, Pending: u.st.Pending, Trial: u.st.Trial,
		Failed: slices.Clone(u.st.Failed), Checked: u.st.Checked, LastError: u.lastErr, LastRolledBack: u.rolledBack}
	if m, ok := u.st.Manifests[u.st.Pending]; ok {
		s.PendingNotes = m.Notes
	}
	return s
}

// SetChannel switches feeds; the next Check reads the new one.
func (u *Updater) SetChannel(ch string) error {
	if ch != "stable" && ch != "beta" {
		return fmt.Errorf("hotupdate: unknown channel %q", ch)
	}
	u.mu.Lock()
	defer u.mu.Unlock()
	u.st.Channel = ch
	return u.saveLocked()
}

// Serving returns the version the pages are served from.
func (u *Updater) Serving() string {
	u.mu.Lock()
	defer u.mu.Unlock()
	return u.servingVer
}

// newest is the version a candidate must beat: the newest of the builtin,
// current and pending.
func (u *Updater) newestLocked() string {
	best := u.opt.BuiltinVersion
	for _, v := range []string{u.st.Current, u.st.Pending} {
		if v != "" && CompareVersions(v, best) > 0 {
			best = v
		}
	}
	return best
}

// ErrNoUpdate means the feed has nothing newer that this shell can run.
var ErrNoUpdate = errors.New("hotupdate: no update")

// Check reads the channel's feed and returns its manifest when it is
// verified, newer than what the shell has, runnable by this shell and not
// a version that failed before. Otherwise it returns ErrNoUpdate or the
// reason.
func (u *Updater) Check(ctx context.Context) (*Manifest, error) {
	m, err := u.check(ctx)
	u.mu.Lock()
	// Checked is kept in memory and saved with the next change: a check
	// that finds nothing writes nothing (no periodic writes while idle).
	u.st.Checked = time.Now().UTC()
	if err != nil && !errors.Is(err, ErrNoUpdate) {
		u.lastErr = err.Error()
	} else {
		u.lastErr = ""
	}
	u.mu.Unlock()
	return m, err
}

func (u *Updater) feedURL() (string, error) {
	if u.opt.FeedURL == "" {
		return "", errors.New("hotupdate: no feed")
	}
	u.mu.Lock()
	ch := u.st.Channel
	u.mu.Unlock()
	return strings.TrimRight(u.opt.FeedURL, "/") + "/" + ch + ".json", nil
}

func (u *Updater) check(ctx context.Context) (*Manifest, error) {
	feed, err := u.feedURL()
	if err != nil {
		return nil, err
	}
	body, err := u.get(ctx, feed, 1<<20)
	if err != nil {
		return nil, err
	}
	var m Manifest
	if err := json.Unmarshal(body, &m); err != nil {
		return nil, fmt.Errorf("hotupdate: feed: %w", err)
	}
	if err := m.Verify(u.opt.PublicKey); err != nil {
		return nil, err
	}
	u.mu.Lock()
	defer u.mu.Unlock()
	if m.Channel != "" && m.Channel != u.st.Channel {
		return nil, fmt.Errorf("hotupdate: manifest is for channel %q, not %q", m.Channel, u.st.Channel)
	}
	if slices.Contains(u.st.Failed, m.Version) {
		return nil, ErrNoUpdate
	}
	if CompareVersions(m.Version, u.newestLocked()) <= 0 {
		return nil, ErrNoUpdate
	}
	if m.MinShell != "" && u.opt.ShellVersion != "" && CompareVersions(u.opt.ShellVersion, m.MinShell) < 0 {
		return nil, fmt.Errorf("%w: %s needs shell %s, this is %s", ErrNoUpdate, m.Version, m.MinShell, u.opt.ShellVersion)
	}
	// Resolve the zip's URL against the feed's.
	base, _ := url.Parse(feed)
	ref, err := url.Parse(m.URL)
	if err != nil {
		return nil, fmt.Errorf("hotupdate: bad bundle url: %w", err)
	}
	m.URL = base.ResolveReference(ref).String()
	return &m, nil
}

func (u *Updater) get(ctx context.Context, rawURL string, limit int64) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Cache-Control", "no-cache")
	res, err := u.opt.HTTP.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("hotupdate: GET %s: %s", rawURL, res.Status)
	}
	b, err := io.ReadAll(io.LimitReader(res.Body, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(b)) > limit {
		return nil, fmt.Errorf("hotupdate: %s is larger than %d bytes", rawURL, limit)
	}
	return b, nil
}

// Download fetches m's zip, checks its size and hash, unpacks it into a
// directory of its own and makes it the pending version, which Activate
// switches to.
func (u *Updater) Download(ctx context.Context, m *Manifest) error {
	if err := m.Verify(u.opt.PublicKey); err != nil {
		return err
	}
	data, err := u.get(ctx, m.URL, min(m.Size, MaxBundle))
	if err != nil {
		return err
	}
	if int64(len(data)) != m.Size {
		return fmt.Errorf("hotupdate: bundle is %d bytes, manifest says %d", len(data), m.Size)
	}
	sum := sha256.Sum256(data)
	if hex.EncodeToString(sum[:]) != strings.ToLower(m.SHA256) {
		return errors.New("hotupdate: bundle sha256 mismatch")
	}
	return u.install(m, data)
}

// Install unpacks a verified zip as m's version and makes it pending.
func (u *Updater) install(m *Manifest, data []byte) error {
	dir := u.versionDir(m.Version)
	tmp := dir + ".tmp"
	_ = os.RemoveAll(tmp)
	if err := unzip(data, tmp); err != nil {
		_ = os.RemoveAll(tmp)
		return err
	}
	if _, err := os.Stat(filepath.Join(tmp, "index.html")); err != nil {
		_ = os.RemoveAll(tmp)
		return errors.New("hotupdate: bundle has no index.html")
	}
	u.mu.Lock()
	defer u.mu.Unlock()
	if m.Version == u.st.Current {
		_ = os.RemoveAll(tmp)
		return nil
	}
	_ = os.RemoveAll(dir)
	if err := os.Rename(tmp, dir); err != nil {
		return err
	}
	if u.st.Manifests == nil {
		u.st.Manifests = map[string]Manifest{}
	}
	u.st.Manifests[m.Version] = *m
	u.st.Pending = m.Version
	u.pruneLocked()
	return u.saveLocked()
}

// unzip writes the archive's files under dir, refusing paths that leave
// it, links, and archives that unpack larger than MaxBundle.
func unzip(data []byte, dir string) error {
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return fmt.Errorf("hotupdate: bundle: %w", err)
	}
	var total int64
	for _, f := range zr.File {
		name := path.Clean(strings.ReplaceAll(f.Name, "\\", "/"))
		if f.FileInfo().IsDir() {
			continue
		}
		if name == "." || strings.HasPrefix(name, "../") || name == ".." || path.IsAbs(name) || strings.Contains(name, ":") {
			return fmt.Errorf("hotupdate: bundle path %q leaves the bundle", f.Name)
		}
		if !f.Mode().IsRegular() {
			return fmt.Errorf("hotupdate: bundle entry %q is not a file", f.Name)
		}
		total += int64(f.UncompressedSize64)
		if total > MaxBundle {
			return errors.New("hotupdate: bundle unpacks too large")
		}
		dst := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
			return err
		}
		rc, err := f.Open()
		if err != nil {
			return err
		}
		out, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
		if err != nil {
			rc.Close()
			return err
		}
		n, err := io.Copy(out, io.LimitReader(rc, MaxBundle+1))
		rc.Close()
		if cerr := out.Close(); err == nil {
			err = cerr
		}
		if err != nil {
			return err
		}
		if n > int64(f.UncompressedSize64) {
			return errors.New("hotupdate: bundle entry larger than declared")
		}
	}
	return nil
}

// pruneLocked keeps two bundles on disk (CONCEPTS.md §13.5): the current
// one and the one to roll back to. That is the previous version, or,
// once a newer one is downloaded and the current one has proved itself
// (no trial), the pending one, which replaces the previous: activating it
// makes the current one the previous anyway.
func (u *Updater) pruneLocked() {
	if u.st.Pending != "" && !u.st.Trial && u.st.Previous != "" && u.st.Previous != u.st.Current {
		u.st.Previous = ""
	}
	keep := map[string]bool{u.st.Current: true, u.st.Previous: true, u.st.Pending: true}
	entries, _ := os.ReadDir(filepath.Join(u.opt.Root, "versions"))
	for _, e := range entries {
		if !keep[e.Name()] {
			_ = os.RemoveAll(filepath.Join(u.opt.Root, "versions", e.Name()))
		}
	}
	for v := range u.st.Manifests {
		if !keep[v] {
			delete(u.st.Manifests, v)
		}
	}
}

// Activate switches to the pending version, if any, before the pages
// load: the shell calls it at startup and when the user picks "update
// now", then (re)loads its pages. The switched-to version is on trial
// until Ready; onRollback is called (on a timer goroutine) if it is
// rolled back, for the shell to reload its pages from the old version.
func (u *Updater) Activate(onRollback func(failed string)) (switched bool, err error) {
	u.mu.Lock()
	defer u.mu.Unlock()
	if u.st.Pending == "" {
		return false, nil
	}
	if !u.hasVersion(u.st.Pending) {
		u.st.Pending = ""
		return false, u.saveLocked()
	}
	if u.st.Current != "" {
		u.st.Previous = u.st.Current
	}
	u.st.Current, u.st.Pending, u.st.Trial = u.st.Pending, "", true
	u.onRollback = onRollback
	u.serveLocked()
	u.pruneLocked()
	if err := u.saveLocked(); err != nil {
		return true, err
	}
	u.startTrialLocked()
	u.logf("hotupdate: switched to %s (trial %v)", u.st.Current, u.opt.ReadyTimeout)
	return true, nil
}

func (u *Updater) startTrialLocked() {
	if u.trialTimer != nil {
		u.trialTimer.Stop()
	}
	ver := u.st.Current
	u.trialTimer = time.AfterFunc(u.opt.ReadyTimeout, func() { u.trialExpired(ver) })
}

func (u *Updater) trialExpired(ver string) {
	u.mu.Lock()
	if !u.st.Trial || u.st.Current != ver {
		u.mu.Unlock()
		return
	}
	u.logf("hotupdate: %s did not report ready within %v, rolling back", ver, u.opt.ReadyTimeout)
	u.rollbackLocked()
	_ = u.saveLocked()
	cb := u.onRollback
	u.mu.Unlock()
	if cb != nil {
		cb(ver)
	}
}

// rollbackLocked marks Current failed and goes back to Previous (or the
// builtin).
func (u *Updater) rollbackLocked() {
	failed := u.st.Current
	if failed != "" && !slices.Contains(u.st.Failed, failed) {
		u.st.Failed = append(u.st.Failed, failed)
	}
	u.rolledBack = failed
	u.st.Current, u.st.Previous, u.st.Trial = u.st.Previous, "", false
	if u.st.Current != "" && !u.hasVersion(u.st.Current) {
		u.st.Current = ""
	}
	if u.st.Pending == failed {
		u.st.Pending = ""
	}
	u.serveLocked()
	u.pruneLocked()
}

// Ready is called by the pages once they have rendered, with the version
// they were built as. It ends the trial of that version. It reports
// whether the version is the one being served.
func (u *Updater) Ready(version string) bool {
	u.mu.Lock()
	defer u.mu.Unlock()
	if version != u.servingVer {
		return false
	}
	if u.st.Trial && version == u.st.Current {
		u.st.Trial = false
		if u.trialTimer != nil {
			u.trialTimer.Stop()
			u.trialTimer = nil
		}
		u.pruneLocked()
		_ = u.saveLocked()
		u.logf("hotupdate: %s is ready", version)
	}
	return true
}

// Rollback goes back to the previous version now, marking the current one
// failed.
func (u *Updater) Rollback() error {
	u.mu.Lock()
	defer u.mu.Unlock()
	if u.st.Current == "" {
		return errors.New("hotupdate: serving the builtin pages; nothing to roll back")
	}
	if u.trialTimer != nil {
		u.trialTimer.Stop()
	}
	u.rollbackLocked()
	return u.saveLocked()
}

// Handler serves the pages of the version being served, falling back to
// index.html for paths without an extension (client-side routes). It
// switches versions between requests.
func (u *Updater) Handler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		u.mu.Lock()
		fsys, ver := u.serving, u.servingVer
		u.mu.Unlock()
		if fsys == nil {
			http.Error(w, "no pages", http.StatusNotFound)
			return
		}
		w.Header().Set("X-Paddock-Pages", ver)
		w.Header().Set("Cache-Control", "no-cache")
		name := strings.TrimPrefix(path.Clean("/"+r.URL.Path), "/")
		if name == "" {
			name = "index.html"
		}
		if _, err := fs.Stat(fsys, name); err != nil && path.Ext(name) == "" {
			name = "index.html"
		}
		f, err := fsys.Open(name)
		if err != nil {
			http.NotFound(w, r)
			return
		}
		defer f.Close()
		st, err := f.Stat()
		if err != nil || st.IsDir() {
			http.NotFound(w, r)
			return
		}
		rs, ok := f.(io.ReadSeeker)
		if !ok {
			b, err := io.ReadAll(f)
			if err != nil {
				http.Error(w, err.Error(), http.StatusInternalServerError)
				return
			}
			rs = bytes.NewReader(b)
		}
		http.ServeContent(w, r, name, st.ModTime(), rs)
	})
}

// Pack zips the built pages in dir and returns the zip with a signed
// manifest whose URL is the zip's file name, pages-<version>.zip.
func Pack(dir string, m Manifest, priv ed25519.PrivateKey) ([]byte, Manifest, error) {
	if _, err := os.Stat(filepath.Join(dir, "index.html")); err != nil {
		return nil, m, fmt.Errorf("hotupdate: %s has no index.html", dir)
	}
	if _, err := ParseVersion(m.Version); err != nil {
		return nil, m, err
	}
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		if !d.Type().IsRegular() {
			return nil
		}
		rel, err := filepath.Rel(dir, p)
		if err != nil {
			return err
		}
		w, err := zw.CreateHeader(&zip.FileHeader{Name: filepath.ToSlash(rel), Method: zip.Deflate})
		if err != nil {
			return err
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		_, err = w.Write(b)
		return err
	})
	if err == nil {
		err = zw.Close()
	}
	if err != nil {
		return nil, m, err
	}
	data := buf.Bytes()
	sum := sha256.Sum256(data)
	m.SHA256, m.Size = hex.EncodeToString(sum[:]), int64(len(data))
	if m.URL == "" {
		m.URL = "pages-" + m.Version + ".zip"
	}
	if m.Released.IsZero() {
		m.Released = time.Now().UTC().Truncate(time.Second)
	}
	m.Sign(priv)
	return data, m, nil
}

// Publish packs dir and writes the zip and <channel>.json into out, the
// directory a feed URL serves.
func Publish(dir, out string, m Manifest, priv ed25519.PrivateKey) (Manifest, error) {
	if m.Channel == "" {
		m.Channel = "stable"
	}
	data, m, err := Pack(dir, m, priv)
	if err != nil {
		return m, err
	}
	if err := os.MkdirAll(out, 0o755); err != nil {
		return m, err
	}
	if err := os.WriteFile(filepath.Join(out, m.URL), data, 0o644); err != nil {
		return m, err
	}
	b, _ := json.MarshalIndent(m, "", "  ")
	return m, os.WriteFile(filepath.Join(out, m.Channel+".json"), b, 0o644)
}
