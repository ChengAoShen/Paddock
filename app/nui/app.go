package nui

import (
	"context"
	"errors"
	"log"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
)

// App is the native UI's state: the data read from the Backend, the
// settings, the router of the desktop window, and what the frame shows
// (the sidebar's state, the palette, toasts). Make one per process with
// New, give its View to the window, then Attach the window's Update:
//
//	a := nui.New(backend, nui.Options{Start: "/board"})
//	win := mygo.NewWindow(mygo.WindowOptions{Content: ui.View(a.View), …})
//	a.Attach(win.Update)
//
// Everything on App is used on the main thread (in views, or inside the
// update function), except Attach, which may be called from anywhere.
type App struct {
	onLang func(string)
	b      Backend
	opts   Options

	// leadChip is what a phone's frame leaves for the first row of a
	// PhoneLeadRow page (LeadChip), for one frame.
	leadChip func(c *ui.Context)

	upMu    sync.Mutex
	update  func(func())
	pending []func()
	events  []Event  // Options.Sync: changes told since the last frame
	later   []func() // Options.Sync: Updates from other goroutines, for the next frame
	owner   uint64   // Options.Sync: the goroutine that made the App (syncgo.go)
	stop    func()

	// Router is the desktop window's history of pages. Pages go through
	// Page.Go, which uses the router of the window they are in.
	Router *ui.Router

	settings Settings
	platform Platform
	// tabRouter: on a phone, the router of the tab that built last (Go).
	tabRouter *ui.Router

	ws                *client.Workspace
	wsErr             error
	hubSeen           time.Time   // the last read with the Hub answering (hubnotice.go)
	renewWake         *time.Timer // reads the workspace when a rest ends (renewwake.go)
	fetching, refetch bool
	srcGen            int // bumps when the source switches: older results are dropped
	builds            int // frames the desktop window built (View): what was built in the last

	cache      map[string]*entry
	latest     map[string]string  // LoadLatest: each slot's key
	settles    map[string]*settle // Settle: each box's text
	pageStates map[string]any     // pagestate.go: StateOf[T]

	nav       navState
	palette   paletteState
	pair      pairState
	toast     toastState
	choices   map[string]*choice // formsync.go: Chosen, Choose
	lists     listsState
	memory    *memoryEditor // projectmemory.go: the open project memory, or nil
	projSheet projSheet     // projectsheet.go: a project's worktrees and setup
	versions  versionsSheet // versionsheet.go: a versions team compared
	clean     cleanState    // cleanwt.go
	prefs     prefStore
	inbox     inboxState
	// subSeek: by a conversation's id, the sub-agent whose card it is to
	// show (OpenAgent).
	subSeek map[string]string
	// newAsk is the "＋ New" menu asked for (OpenNew), until it opens.
	newAsk *NewAt

	themeKey string // the appearance and accent the tokens were made for
}

// Options configure an App.
type Options struct {
	// Start is the first page ("/home"); "/onboarding" until the user
	// finished the welcome flow, as the shell decides.
	Start string
	// Sync loads data on the caller's goroutine instead of in the
	// background: for view tests, whose Tester has no main loop.
	Sync bool
}

// New makes the App over a backend. Nothing loads until Attach (or the
// first frame, with Options.Sync).
func New(b Backend, o Options) *App {
	settings := b.Settings()
	if o.Start == "" {
		o.Start = "/home" // the Overview is the start page, on every device
	}
	a := &App{b: b, opts: o, cache: map[string]*entry{}, pageStates: map[string]any{}}
	a.Router = ui.NewRouter(o.Start)
	a.Router.Transition = ui.TransitionNone
	a.settings = settings
	a.platform = b.Platform()
	a.applyLang()
	a.nav.init()
	a.loadNav()
	if o.Sync {
		// Work run inline (Background, reads) applies its results at
		// once; a goroutine of the App's own (a poll, a stream) has them
		// applied at the next frame, on the frames' goroutine, so that
		// nothing changes the views' state while a frame reads it.
		a.owner = goid()
		a.update = func(fn func()) {
			if goid() == a.owner {
				fn()
				return
			}
			a.upMu.Lock()
			a.later = append(a.later, fn)
			a.upMu.Unlock()
		}
		// The backend tells of changes from its goroutines: they are
		// applied at the next frame, on the frames' goroutine.
		a.stop = b.Subscribe(func(e Event) {
			a.upMu.Lock()
			a.events = append(a.events, e)
			a.upMu.Unlock()
		})
	}
	return a
}

// syncEvents applies, with Options.Sync, the changes told and the
// Updates from other goroutines since the last frame.
func (a *App) syncEvents() {
	if !a.opts.Sync {
		return
	}
	a.upMu.Lock()
	es, later := a.events, a.later
	a.events, a.later = nil, nil
	a.upMu.Unlock()
	for _, e := range es {
		a.onEvent(e)
	}
	for _, fn := range later {
		fn()
	}
}

// Attach gives the App the function that runs code on the main thread and
// draws a new frame (mygo.Window.Update), and starts following the
// backend's changes. Call it once, after making the window.
func (a *App) Attach(update func(func())) {
	a.upMu.Lock()
	a.update = update
	queued := a.pending
	a.pending = nil
	a.upMu.Unlock()
	for _, fn := range queued {
		update(fn)
	}
	a.stop = a.b.Subscribe(func(e Event) { a.Update(func() { a.onEvent(e) }) })
	// A backend that already read the workspace (or kept the last one)
	// gives it: shown at once, and its changes come as events, not by a
	// second read of everything.
	if cw, ok := a.b.(CachedWorkspace); ok {
		if w := cw.CachedWorkspace(); w != nil {
			a.Update(func() {
				if a.ws == nil {
					a.applyWorkspace(w)
				}
			})
			return
		}
	}
	a.Update(func() { a.reloadWorkspace() })
}

// markStaleOnWorkspace marks what pages loaded to be read again after the
// workspace changed. A conversation's own events refresh it; one whose
// read failed (made on another machine, not yet in this one's list) has
// none, so a new list tries it again. A key that starts with KeepPrefix
// says when it is to be read again itself (a key made of what it depends
// on): a workspace change alone does not.
func (a *App) markStaleOnWorkspace() {
	a.markStale(func(key string) bool {
		if strings.HasPrefix(key, KeepPrefix) {
			return false
		}
		if !strings.HasPrefix(key, "session:") {
			return true
		}
		e := a.cache[key]
		return e != nil && e.err != nil
	})
}

// applyWorkspace shows a workspace read (by the App or given by the
// backend) and tells what follows it.
func (a *App) applyWorkspace(w *client.Workspace) {
	a.ws, a.wsErr = w, nil
	noteVersions(w, a.platform.Release)
	a.reportInbox()
	for _, fn := range workspaceWatchers {
		fn(a, w)
	}
}

// Close stops following the backend.
func (a *App) Close() {
	if a.stop != nil {
		a.stop()
	}
}

// Update runs fn on the main thread and draws a new frame: from goroutines,
// after background work. Before Attach it waits for the window.
func (a *App) Update(fn func()) {
	a.upMu.Lock()
	up := a.update
	if up == nil {
		a.pending = append(a.pending, fn)
	}
	a.upMu.Unlock()
	if up != nil {
		up(fn)
	}
}

// Backend is what the App reads from; pages check it for optional
// abilities: `if term, ok := a.Backend().(nui.Terminals); ok { … }`.
func (a *App) Backend() Backend { return a.b }

// Platform says where the views run.
func (a *App) Platform() Platform { return a.platform }

// ── The workspace ───────────────────────────────────────────

// Workspace is the last workspace read, nil until the first read ends.
// It refreshes on its own as the backend reports changes.
func (a *App) Workspace() *client.Workspace {
	if a.ws == nil && a.opts.Sync && !a.fetching && a.wsErr == nil {
		a.reloadWorkspace()
	}
	return a.ws
}

// Refresh reads the workspace again now (after an action).
func (a *App) Refresh() { a.reloadWorkspace() }

func (a *App) reloadWorkspace() {
	if a.fetching {
		a.refetch = true
		return
	}
	a.fetching = true
	gen := a.srcGen
	src := a.b.Source()
	run := func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		w, err := src.Workspace(ctx)
		cancel()
		a.Update(func() {
			a.fetching = false
			if gen != a.srcGen {
				a.reloadWorkspace()
				return
			}
			if err == nil {
				a.applyWorkspace(w)
			} else if a.ws == nil {
				a.wsErr = err
			}
			if a.refetch {
				a.refetch = false
				a.reloadWorkspace()
			}
		})
	}
	if a.opts.Sync {
		run()
		return
	}
	go run()
}

func (a *App) onEvent(e Event) {
	switch e.Kind {
	case EventWorkspace:
		if e.Workspace != nil {
			// The backend read it: shown as it is, not read a second
			// time. Nothing new in it: what the pages loaded stays.
			if e.Unchanged && a.ws != nil {
				a.ws = e.Workspace
				return
			}
			a.applyWorkspace(e.Workspace)
			a.markStaleOnWorkspace()
			return
		}
		a.markStaleOnWorkspace()
		a.reloadWorkspace()
	case EventSession:
		p := "session:" + e.SessionID
		a.markStale(func(key string) bool { return key == p || strings.HasPrefix(key, p+":") })
	case EventSettings:
		a.settings = a.b.Settings()
		a.platform = a.b.Platform() // Sample: a phone's pairing changes it
		a.applyLang()
	case EventSource:
		a.srcGen++
		a.cache = map[string]*entry{}
		a.ResetPageStates()
		a.ws, a.wsErr = nil, nil
		a.settings = a.b.Settings()
		a.platform = a.b.Platform()
		// The new source's workspace as the backend kept it, if it has
		// one: shown at once; the backend tells when it is read.
		if cw, ok := a.b.(CachedWorkspace); ok {
			if w := cw.CachedWorkspace(); w != nil {
				a.applyWorkspace(w)
				return
			}
		}
		a.reloadWorkspace()
	}
}

// ── Loading anything else ───────────────────────────────────

// Data is what Load returns: the value once read, an error, and whether a
// read is going on (a value stays shown while it is read again).
type Data[T any] struct {
	Value   T
	Err     error
	Ready   bool // Value holds a read's result
	Loading bool
}

type entry struct {
	val     any
	err     error
	ready   bool
	loading bool
	stale   bool
	gen     int
	used    time.Time
	cancel  context.CancelFunc // ends the read going on (LoadLatest)
}

// Load reads a value off the main thread and caches it by key, for views
// that need more than the workspace: a session's conversation, the
// approval rules, a diff. The first call starts the read and returns
// Loading; the frame after it ends shows it. The value is read again,
// while the old one stays shown, after a change it may depend on:
//
//   - keys "session:<id>" and "session:<id>:<anything>" after that
//     session's change (session:changed);
//   - every other key after a change of the workspace.
//
// fetch gets the current source; key must name everything fetch reads.
//
//	d := nui.Load(p.App, "session:"+id, func(ctx context.Context, s client.Source) (*client.SessionDetail, error) {
//		return s.Session(ctx, id)
//	})
//	if !d.Ready { nui.Loading(c); return }
func Load[T any](a *App, key string, fetch func(ctx context.Context, s client.Source) (T, error)) Data[T] {
	e := a.cache[key]
	if e == nil {
		e = &entry{used: time.Now()}
		a.cache[key] = e
		if len(a.cache) > loadKeep {
			a.trimCache(time.Now())
		}
	}
	e.used = time.Now()
	if (!e.ready || e.stale) && !e.loading {
		e.loading, e.stale = true, false
		gen := a.srcGen
		src := a.b.Source()
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		e.cancel = cancel
		run := func() {
			v, err := fetch(ctx, src)
			cancel()
			a.Update(func() {
				if gen != a.srcGen || a.cache[key] != e {
					return
				}
				e.loading, e.cancel = false, nil
				if err == nil || !e.ready {
					e.val, e.err, e.ready = v, err, true
				}
			})
		}
		if a.opts.Sync {
			run()
		} else {
			go run()
		}
	}
	d := Data[T]{Err: e.err, Ready: e.ready, Loading: e.loading}
	if v, ok := e.val.(T); ok {
		d.Value = v
	}
	return d
}

// LoadLatest is Load for a read that a newer one replaces, as a search
// as the person types: slot names the place it shows in, and when its key
// changes, the read of the slot's older key, if still going on, is
// cancelled (its context ends) and forgotten.
func LoadLatest[T any](a *App, slot, key string, fetch func(ctx context.Context, s client.Source) (T, error)) Data[T] {
	if a.latest == nil {
		a.latest = map[string]string{}
	}
	if old, ok := a.latest[slot]; ok && old != key {
		if e := a.cache[old]; e != nil && e.loading && e.cancel != nil {
			e.cancel()
			delete(a.cache, old)
		}
	}
	a.latest[slot] = key
	return Load(a, key, fetch)
}

// Settle is v once it has held still for d: what a search box's text
// reads, so that a search starts when the person pauses, not on every
// key. Until then it is the value settled before (the first value, and
// an empty one, at once). key names the box.
func (a *App) Settle(key, v string, d time.Duration) string {
	if a.opts.Sync || d <= 0 {
		return v
	}
	if a.settles == nil {
		a.settles = map[string]*settle{}
	}
	st := a.settles[key]
	if st == nil {
		st = &settle{val: v, want: v}
		a.settles[key] = st
		return v
	}
	if v == st.want {
		return st.val
	}
	st.want = v
	if st.t != nil {
		st.t.Stop()
		st.t = nil
	}
	if v == "" {
		st.val = v
		return v
	}
	st.t = time.AfterFunc(d, func() {
		a.Update(func() {
			if st.want == v {
				st.val, st.t = v, nil
			}
		})
	})
	return st.val
}

// SearchDelay is how long a search box's text holds still before it is
// searched for (Settle).
const SearchDelay = 300 * time.Millisecond

type settle struct {
	val, want string
	t         *time.Timer
}

// KeepPrefix begins a Load key that a workspace change does not make
// stale (markStaleOnWorkspace): the key itself changes when what it
// loads may have, or Reload marks it.
const KeepPrefix = "keep:"

// Reload marks a key stale, so that its next Load reads it again (after
// an action that changed it).
func (a *App) Reload(key string) {
	if e := a.cache[key]; e != nil {
		e.stale = true
	}
}

// loadKeep bounds Load's cache: past it, a new key lets go of the values
// not shown for loadIdle, the least recently shown first, down to
// loadKeep. One shown in the last loadIdle stays (a page showing more
// than loadKeep values would otherwise read them again every frame);
// markStale lets go of every value not shown for 5 minutes.
const (
	loadKeep = 384
	loadIdle = 30 * time.Second
)

func (a *App) trimCache(now time.Time) {
	var old []string
	for k, e := range a.cache {
		if !e.loading && now.Sub(e.used) >= loadIdle {
			old = append(old, k)
		}
	}
	slices.SortFunc(old, func(x, y string) int { return a.cache[x].used.Compare(a.cache[y].used) })
	for _, k := range old {
		if len(a.cache) <= loadKeep {
			break
		}
		delete(a.cache, k)
	}
}

func (a *App) markStale(match func(string) bool) {
	cutoff := time.Now().Add(-5 * time.Minute)
	for k, e := range a.cache {
		if e.used.Before(cutoff) && !e.loading {
			delete(a.cache, k) // not shown for a while: forget it
			continue
		}
		if match(k) {
			e.stale = true
		}
	}
}

// ── Actions ─────────────────────────────────────────────────

// Do runs an action off the main thread: an answer, a prompt, a control.
// An error shows as a toast; after it succeeds the workspace is read again
// and then, if given, runs on the main thread.
//
//	nui.Btn(c, nui.T("Stop"), "stop", nui.BtnDefault, nui.BtnSm).OnClick(func() {
//		p.App.Do(func(ctx context.Context, s client.Source) error { return s.Control(ctx, id, "stop") }, nil)
//	})
func (a *App) Do(fn func(ctx context.Context, s client.Source) error, then func()) {
	a.DoErr(fn, func(err error) {
		if err == nil && then != nil {
			then()
		}
	})
}

// DoErr is Do for an action whose caller must hear of a failure too (a
// form's save, FormSync): done runs on the main thread either way, after
// the toast of an error or the workspace's read.
func (a *App) DoErr(fn func(ctx context.Context, s client.Source) error, done func(error)) {
	src := a.b.Source()
	run := func() {
		ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
		err := fn(ctx, src)
		cancel()
		a.Update(func() {
			if err != nil {
				a.Toast(ErrText(err))
			} else {
				a.reloadWorkspace()
			}
			if done != nil {
				done(err)
			}
		})
	}
	if a.opts.Sync {
		run()
		return
	}
	go run()
}

// Background runs work off the main thread: on its own goroutine, or,
// with Options.Sync (view tests), at once on the caller's, so that what
// it changes through Update is there at the next frame. Pages use it for
// their actions' calls to the source.
func (a *App) Background(work func()) {
	if a.opts.Sync {
		work()
		return
	}
	go work()
}

// ErrText is an error for people: client.ErrUnsupported says what it
// means.
func ErrText(err error) string {
	if errors.Is(err, client.ErrUnsupported) {
		return T("Not supported by this data source")
	}
	if client.OldHubAbout(err) == client.OldHubPairing {
		return T("This Hub's Paddock is too old to pair from here; pair on the Hub itself or update it.")
	}
	if errors.Is(err, client.ErrOldHub) {
		return T("{0}. Update Paddock there to do this.", olderHubNow())
	}
	var re *client.RefusedError
	if errors.As(err, &re) {
		// The Hub's own words are for the log, not the page.
		log.Printf("the Hub refused: %s", re.Raw)
		return T("{0} does not allow this from another machine", re.Hub)
	}
	// a sentence of agentd's the views know in their language
	if rest, ok := strings.CutPrefix(err.Error(), "agentd: "); ok {
		if s := AgentdText(rest); s != rest {
			return s
		}
	}
	// a raw error in plain words; the raw text goes to the log
	plain, raw := PlainError(err.Error())
	if raw != "" {
		log.Printf("error shown as %q: %s", plain, raw)
	}
	return plain
}

// ── Settings ────────────────────────────────────────────────

// Settings are the user's settings as last saved.
func (a *App) Settings() Settings { return a.settings }

// SaveSettings changes the settings: they apply at once, and are stored
// by the backend in the background.
//
//	a.SaveSettings(func(s *nui.Settings) { s.Notify.Done = on })
func (a *App) SaveSettings(change func(*Settings)) {
	s := a.settings
	change(&s)
	if s == a.settings {
		return
	}
	a.settings = s
	a.applyLang()
	save := func() {
		saved, err := a.b.SaveSettings(s)
		a.Update(func() {
			if err != nil {
				a.Toast(ErrText(err))
				return
			}
			a.settings = saved
			a.applyLang()
		})
	}
	if a.opts.Sync {
		save()
		return
	}
	go save()
}

// SetSource switches the data source (Settings › Data › Source).
func (a *App) SetSource(kind string) {
	run := func() {
		err := a.b.SetSource(kind)
		a.Update(func() {
			if err != nil {
				a.Toast(ErrText(err))
				return
			}
			a.onEvent(Event{Kind: EventSource})
		})
	}
	if a.opts.Sync {
		run()
		return
	}
	go run()
}

// Language is the views' language, "zh" or "en": the setting, else the
// system's.
func (a *App) Language() string {
	switch a.settings.Language {
	case "zh", "en":
		return a.settings.Language
	}
	if a.platform.SystemLanguage == "zh" {
		return "zh"
	}
	return "en"
}

// OnLanguage is told, on the thread that changed it, when the views'
// language changes (the phone renames its tabs).
func (a *App) OnLanguage(fn func(lang string)) { a.onLang = fn }

func (a *App) applyLang() {
	l := a.Language()
	changed := Lang() != l
	SetLang(l)
	if changed && a.onLang != nil {
		a.onLang(l)
	}
	// The sample workspace is made in the views' language, its role names
	// too (client.SetLanguage, as app/service.go sets them for the web
	// pages): when the language changes, make it again.
	if client.Lang() != l || client.EnglishRolesOn() != (l != "zh") {
		client.SetLanguage(l, l != "zh")
		if a.ws != nil && a.ws.Source == "mock" {
			a.SetSource(a.settings.Source)
		}
	}
}

// applyTheme gives the frame Paddock's theme: the appearance the user
// chose (or the system's), in their accent; and the tokens Tok returns.
func (a *App) applyTheme(c *ui.Context) {
	base := c.Theme()
	switch a.settings.Theme {
	case "light":
		if base.Dark {
			base = ui.LightTheme().WithPreferences(c.Preferences())
		}
	case "dark":
		if !base.Dark {
			base = ui.DarkTheme().WithPreferences(c.Preferences())
		}
	}
	accent := a.settings.Accent
	if ParseHex(accent, ui.Color{}).A == 0 {
		accent = DefaultAccent
	}
	key := strings.ToLower(accent)
	if base.Dark {
		key += "/dark"
	}
	if key != a.themeKey {
		current = NewTokens(base.Dark, accent)
		a.themeKey = key
	}
	c.SetTheme(uiTheme(base, current))
}

// ── Toasts ──────────────────────────────────────────────────

type toastState struct {
	msg   string
	until time.Time
	// label and act are a button on the toast (Open), when it has one.
	label string
	act   func()
	// label2 and act2 are a second button (ToastChoice's not now).
	label2 string
	act2   func()
}

// Toast shows a short message at the bottom of the window for 5 seconds.
func (a *App) Toast(msg string) {
	a.toast = toastState{msg: msg, until: time.Now().Add(5 * time.Second)}
}

// ToastAction is a toast with a button (Added Reviewer · Open); it stays
// a little longer, for the button to be reached.
func (a *App) ToastAction(msg, label string, act func()) {
	a.toast = toastState{msg: msg, until: time.Now().Add(8 * time.Second), label: label, act: act}
}

// ToastChoice is a toast that asks: a button for yes and one for not now
// (either closes it); it stays a while, for the person to answer.
func (a *App) ToastChoice(msg, yes string, onYes func(), no string, onNo func()) {
	a.toast = toastState{msg: msg, until: time.Now().Add(15 * time.Second), label: yes, act: onYes, label2: no, act2: onNo}
}

// Toasting says whether a toast shows now.
func (a *App) Toasting() bool { return a.toast.msg != "" && time.Now().Before(a.toast.until) }

// workspaceWatchers are told of each workspace read (OnWorkspace).
var workspaceWatchers []func(*App, *client.Workspace)

// OnWorkspace has fn told of every workspace the App reads, on the main
// thread: for what a page offers wherever the person is (a toast).
// Call it from an init.
func OnWorkspace(fn func(*App, *client.Workspace)) {
	workspaceWatchers = append(workspaceWatchers, fn)
}
