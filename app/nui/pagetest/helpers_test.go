//go:build !js

package pagetest

import (
	"context"
	"errors"
	"image"
	"image/png"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"sync/atomic"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/client/sample"
	"paddock/app/nui"
	"paddock/internal/config/hometest"
	"paddock/internal/pairing"
	"paddock/internal/relay"
)

func TestMain(m *testing.M) { os.Exit(hometest.Run(m)) }

func settle(tt *ui.Tester) { tt.Advance(time.Second) }

// newApp is the App over the sample workspace (standing still), loading
// synchronously so that a Tester sees the data at once.
func newApp(t *testing.T, start string) (*nui.App, *nui.SourceBackend) {
	t.Helper()
	nui.SetLang("en")
	client.SetLanguage("en", true)
	b := nui.NewSourceBackend(sample.New(false), nui.Platform{Sample: true, ShellVersion: "test"})
	t.Cleanup(func() { b.Close() })
	a := nui.New(b, nui.Options{Start: start, Sync: true})
	t.Cleanup(a.Close)
	return a, b
}

// shot writes a picture when NUI_SHOTS names a folder.
func shot(t *testing.T, tt *ui.Tester, name string) {
	t.Helper()
	dir := os.Getenv("NUI_SHOTS")
	if dir == "" {
		return
	}
	f, err := os.Create(filepath.Join(dir, name+".png"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := png.Encode(f, tt.Image()); err != nil {
		t.Fatal(err)
	}
}

func cleanApp(t *testing.T, w int) (*cleanSample, *nui.App, *ui.Tester) {
	t.Helper()
	src := &cleanSample{Mock: sample.New(false)}
	b := nui.NewSourceBackend(src, nui.Platform{Sample: true, ShellVersion: "test"})
	a := nui.New(b, nui.Options{Start: "/session/a-lead", Sync: true})
	tt := tester(t, a.View, w, 900)
	t.Cleanup(func() { a.Close(); b.Close() })
	for range 3 {
		tt.Frame()
	}
	a.OpenCleanWorktrees("t-passkey", "Passkey sign-in")
	tt.Frame()
	tt.Frame()
	return src, a, tt
}

func tester[N int | float32](t *testing.T, view func(), w, h N) *ui.Tester {
	t.Helper()
	tt := ui.NewTester(view, float32(w), float32(h))
	t.Cleanup(func() {
		sound(t, tt)
		tt.Close()
	})
	tt.Frame()
	tt.Frame()
	return tt
}

// handedOffApp is the sample with one conversation handed to another
// program.
func handedOffApp(t *testing.T, start string) (a *nui.App, m *sample.Mock, nid string) {
	t.Helper()
	nui.SetLang("en")
	m = sample.New(false)
	b := nui.NewSourceBackend(m, nui.Platform{Sample: true, ShellVersion: "test"})
	t.Cleanup(func() { b.Close() })
	a = nui.New(b, nui.Options{Start: start, Sync: true})
	t.Cleanup(a.Close)
	nid, err := m.Handoff(context.Background(), "a-docs", client.HandoffInput{Agent: "claude"})
	if err != nil {
		t.Fatal(err)
	}
	return a, m, nid
}

func newAwayHub() *awayHub {
	return &awayHub{Mock: sample.New(false), ch: make(chan client.Change, 8)}
}

func awayApp(t *testing.T, src *awayHub, start, lang string) *nui.App {
	t.Helper()
	nui.SetLang(lang)
	t.Cleanup(func() { nui.SetLang("en") })
	client.SetLanguage("en", true)
	b := nui.NewSourceBackend(src, nui.Platform{ShellVersion: "test"})
	t.Cleanup(func() { b.Close() })
	a := nui.New(b, nui.Options{Start: start, Sync: true})
	t.Cleanup(a.Close)
	a.SaveSettings(func(s *nui.Settings) { s.Language = lang })
	return a
}

func frames(tt *ui.Tester, n int) {
	for range n {
		tt.Frame()
	}
}

func newRealPairApp(t *testing.T, lang string) (*nui.App, *realPairBackend) {
	t.Helper()
	nui.SetLang(lang)
	client.SetLanguage(lang, lang == "en")
	t.Cleanup(func() { nui.SetLang("en"); client.SetLanguage("en", true) })
	b := &realPairBackend{SourceBackend: nui.NewSourceBackend(sample.New(false), nui.Platform{Sample: true, ShellVersion: "test"})}
	b.short, b.long = realPairOffer(t, relay.DefaultURL)
	t.Cleanup(func() { b.Close() })
	a := nui.New(b, nui.Options{Start: "/pair-test", Sync: true})
	t.Cleanup(a.Close)
	a.SaveSettings(func(s *nui.Settings) { s.Language = lang })
	return a, b
}

func itoa(n int) string { return strconv.Itoa(n) }

// crop is r (in points, at scale s) of img with pad points around.
func crop(img *image.RGBA, r ui.Rect, s, pad float32) image.Image {
	x0, y0 := int((r.X-pad)*s), int((r.Y-pad)*s)
	x1, y1 := int((r.X+r.W+pad)*s), int((r.Y+r.H+pad)*s)
	return img.SubImage(image.Rect(x0, y0, x1, y1))
}

// realPairOffer is a pairing offer as a real Hub makes it: its keys,
// three addresses and, with relay, a relay (the default one, or with own,
// one of the Hub's own, which the short code then names).
func realPairOffer(t testing.TB, relayURL string) (short, long string) {
	t.Helper()
	dir := t.TempDir()
	h, err := pairing.LoadOrCreateHub(dir)
	if err != nil {
		t.Fatal(err)
	}
	h.Name = "Studio MacBook Pro"
	o := pairing.OfferOptions{Perm: pairing.PermFull, Relay: relayURL,
		Addrs: []string{"192.168.1.23:3537", "100.101.102.103:3537", "[fd7a:115c:a1e0::1234:5678]:3537"}}
	off, err := pairing.OpenRegistry(dir).CreateOffer(h, o)
	if err != nil {
		t.Fatal(err)
	}
	return off.ShortURL(relay.DefaultURL), off.URL()
}

func newPhone(t *testing.T, src client.Source, sample bool, start string) (*nui.App, *phoneBackend) {
	t.Helper()
	nui.SetLang("en")
	client.SetLanguage("en", true)
	b := &phoneBackend{SourceBackend: nui.NewSourceBackend(src, nui.Platform{OS: "ios", Phone: true, Sample: sample, ShellVersion: "test"})}
	t.Cleanup(func() { b.Close() })
	a := nui.New(b, nui.Options{Start: start, Sync: true})
	t.Cleanup(a.Close)
	return a, b
}

// phoneTester draws at 2x only for NUI_SHOTS: the rasterizer's work is
// most of these tests' time.
func phoneTester(a *nui.App, path string) *ui.Tester {
	tt := ui.NewTesterWith(a.PhoneView(path), 402, 874, ui.TesterOptions{})
	if os.Getenv("NUI_SHOTS") != "" {
		tt.SetScale(2)
	}
	for range 3 {
		tt.Frame()
	}
	return tt
}

// relayBackend is a desktop with the relay setting.
type relayBackend struct {
	*nui.SourceBackend
	on bool
}

func (b *relayBackend) RelayEnabled() bool { return b.on }

func (b *relayBackend) SetRelayEnabled(on bool) error { b.on = on; return nil }

// projectApps are two devices on one Hub (the sample): a desktop and a
// phone.
func projectApps(t *testing.T, m *sample.Mock, start string, w int) (*nui.App, *ui.Tester) {
	t.Helper()
	b := nui.NewSourceBackend(m, nui.Platform{Sample: true, ShellVersion: "test"})
	a := nui.New(b, nui.Options{Start: start, Sync: true})
	t.Cleanup(func() { a.Close(); b.Close() })
	tt := tester(t, a.View, w, 1300)
	for range 3 {
		tt.Frame()
	}
	return a, tt
}

func wtApp(t *testing.T, w int) (*wtSample, *nui.App, *ui.Tester) {
	t.Helper()
	src := &wtSample{Mock: sample.New(false), pinned: map[string]bool{}, setup: "npm install"}
	b := nui.NewSourceBackend(src, nui.Platform{Sample: true, ShellVersion: "test"})
	a := nui.New(b, nui.Options{Start: "/board", Sync: true})
	tt := tester(t, a.View, w, 900)
	t.Cleanup(func() { a.Close(); b.Close() })
	for range 3 {
		tt.Frame()
	}
	a.OpenProjectWorktrees(client.Project{ID: "p-web", Name: "web"})
	tt.Frame()
	tt.Frame()
	return src, a, tt
}

// cleanSample is the sample with a team's member worktrees: one clean
// and merged, one with uncommitted changes, one with commits not merged,
// one still working.
type cleanSample struct {
	*sample.Mock
	removed [][]string
}

func (s *cleanSample) CleanWorktrees(ctx context.Context, task string, dry bool, remove []string) ([]client.MemberWorktree, error) {
	ws := []client.MemberWorktree{
		{Session: "a-backend", Name: "Backend", Branch: "paddock/3f9a1c2b7d4e", Path: "~/code/web/.paddock/worktrees/3f9a1c2b7d4e", Safe: true},
		{Session: "a-frontend", Name: "Frontend", Branch: "paddock/8b2e5d0a9c17", Path: "~/code/web/.paddock/worktrees/8b2e5d0a9c17", Changes: 2},
		{Session: "a-review", Name: "Security review", Branch: "paddock/c41d7e9f2a06", Path: "~/code/web/.paddock/worktrees/c41d7e9f2a06", Unmerged: 3},
		{Session: "a-docs2", Name: "Docs", Branch: "paddock/e7a03b5c8d21", Path: "~/code/web/.paddock/worktrees/e7a03b5c8d21", Blocked: "running"},
	}
	if !dry {
		s.removed = append(s.removed, remove)
		for i := range ws {
			ws[i].Removed = slices.Contains(remove, ws[i].Session)
		}
	}
	return ws, nil
}

func sound(t *testing.T, tt *ui.Tester) {
	t.Helper()
	for what, at := range map[string][]string{"read once": tt.Untracked(), "written while made": tt.OwnedWrites(), "effects that follow nothing": tt.StaticEffects()} {
		if len(at) > 0 {
			t.Errorf("%s: %q", what, at)
		}
	}
	if m := tt.DisposedMemos(); len(m) > 0 {
		t.Errorf("memos used after they went: %v", m)
	}
}

// awayHub is the sample as a paired Hub that stops answering while down
// is set; Retry counts the Try again presses.
type awayHub struct {
	*sample.Mock
	down atomic.Bool
	// poolDown: the Hub answers, its pool (gateway) does not.
	poolDown atomic.Bool
	retried  atomic.Int32
	ch       chan client.Change
}

func (h *awayHub) Changes(ctx context.Context) <-chan client.Change { return h.ch }

// goDown stops the Hub answering, and the app reads the workspace again
// as the watcher's change makes it do: here, on the test's goroutine (the
// change itself reaches the app from the backend's goroutine, which the
// frames do not wait for: the notice was there after 3 frames, or not).
func (h *awayHub) goDown(a *nui.App) {
	h.down.Store(true)
	a.Refresh()
}

func (h *awayHub) Workspace(ctx context.Context) (*client.Workspace, error) {
	w, err := h.Mock.Workspace(ctx)
	if w == nil {
		return w, err
	}
	cp := *w
	cp.Source, cp.Hub.Name = "hub", "Studio Mac"
	cp.Hub.Online = !h.down.Load()
	if h.poolDown.Load() {
		cp.Hub.Gateway = false
	}
	return &cp, err
}

func (h *awayHub) Retry() { h.retried.Add(1) }

func (h *awayHub) StreamFile(context.Context, string, string) (*http.Response, error) {
	return nil, errors.New("away")
}

func (h *awayHub) Diagnose(context.Context, string) (string, error) { return "", nil }

// realPairBackend makes offers with a real code's length.
type realPairBackend struct {
	*nui.SourceBackend
	short, long string
	expired     bool // its offers have run out
}

func (b *realPairBackend) CreatePairingOffer(perm string) (*nui.PairingOffer, error) {
	exp := time.Now().Add(10 * time.Minute)
	if b.expired {
		exp = time.Now().Add(-time.Second)
	}
	return &nui.PairingOffer{URL: b.long, Short: b.short, Expires: exp, Perm: perm, Relay: relay.DefaultURL}, nil
}

func (b *realPairBackend) SetDevicePerm(id, perm string) error { return nil }

func (b *realPairBackend) RevokeDevice(id string) error { return nil }

// phoneBackend is a phone's backend over one source: it notes the source
// chosen and pairs with nothing.
type phoneBackend struct {
	*nui.SourceBackend
	chose string
}

func (b *phoneBackend) SetSource(kind string) error { b.chose = kind; return nil }

func (b *phoneBackend) ScanPairingCode() error { return nil }

func (b *phoneBackend) PairWith(string) (string, error) { return "", nil }

// wtSample is the sample with one project's worktrees: a conversation's
// (archive refused once for uncommitted work) and Claude Code's own. It
// records what the sheet asked.
type wtSample struct {
	*sample.Mock
	calls    []string
	pinned   map[string]bool
	archived bool
	setup    string
	kept     string
}

func (s *wtSample) ProjectWorktrees(ctx context.Context, p string) (client.ProjectWorktrees, error) {
	w := client.ProjectWorktree{Session: "s1", Name: "Fix login", Kind: "paddock", Path: "~/web/.paddock/worktrees/s1",
		Branch: "paddock/fix-login-s1abcd", Base: "main", State: client.WTAsleep, Exists: true, Ahead: 3, Behind: 1, Changes: 2, Pinned: s.pinned["s1"]}
	if s.archived {
		w.State, w.Exists, w.Changes = client.WTArchived, false, 0
	}
	cc := client.ProjectWorktree{Name: "agent-1", Kind: "claude", Path: "~/web/.claude/worktrees/agent-1", Branch: "worktree-agent-1",
		State: client.WTIdle, Exists: true, Pinned: s.pinned["~/web/.claude/worktrees/agent-1"]}
	return client.ProjectWorktrees{Project: p, Worktrees: []client.ProjectWorktree{w, cc}}, nil
}

func (s *wtSample) ArchiveWorktree(ctx context.Context, id string, confirm bool) (client.WorktreeState, error) {
	s.calls = append(s.calls, "archive:"+strconv.FormatBool(confirm))
	if !confirm {
		return client.WorktreeState{}, errors.New("archiving it would lose 2 uncommitted files: confirm to archive anyway")
	}
	s.archived = true
	return client.WorktreeState{Session: id}, nil
}

func (s *wtSample) DeleteWorktree(ctx context.Context, id string, confirm bool) (client.WorktreeState, error) {
	s.calls = append(s.calls, "delete:"+strconv.FormatBool(confirm))
	return client.WorktreeState{Session: id}, nil
}

func (s *wtSample) PinWorktree(ctx context.Context, id string, on bool) (client.WorktreeState, error) {
	s.calls = append(s.calls, "pin:"+id)
	s.pinned[id] = on
	return client.WorktreeState{Session: id, Pinned: on}, nil
}

func (s *wtSample) PinWorktreePath(ctx context.Context, path string, on bool) error {
	s.calls = append(s.calls, "pinpath:"+path)
	s.pinned[path] = on
	return nil
}

func (s *wtSample) ProjectSetup(ctx context.Context, p string) (client.ProjectSetup, error) {
	st := client.ProjectSetup{Command: s.setup}
	if s.setup != "" {
		st.Last = &client.SetupRun{Command: s.setup, OK: false, Error: "exit status 1", Output: "npm ERR! missing script"}
	}
	return st, nil
}

func (s *wtSample) SetProjectSetup(ctx context.Context, p, cmd string) (client.ProjectSetup, error) {
	s.calls = append(s.calls, "setup:"+cmd)
	s.setup = cmd
	return s.ProjectSetup(ctx, p)
}

func (s *wtSample) KeepVersion(ctx context.Context, team, session string) (client.KeepResult, error) {
	s.kept = session
	return s.Mock.KeepVersion(ctx, team, session)
}
