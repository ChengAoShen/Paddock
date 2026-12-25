package nui

import (
	"context"
	"errors"
	"log"
	"reflect"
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
// What changes is in signals: a view reads it in a binding (or a memo,
// Pick) and follows it. Everything on App is used on the main thread (in
// views, handlers, or inside Update), except Attach and Update, which may
// be called from anywhere: a goroutine changes state only through Update.
type App struct {
	onLang func(string)
	b      Backend
	opts   Options

	upMu    sync.Mutex
	update  func(func())
	pending []func()
	owner   uint64 // Options.Sync: the goroutine that made the App (syncgo.go)
	stop    func()

	// Router is the desktop window's history of pages. Pages go through
	// Page.Go, which uses the router of the window they are in.
	Router *ui.Router
	// tabs are a phone's tabs' routers, by the path each starts at;
	// tabRouter is the one shown (TabChosen, Go).
	tabs      map[string]*ui.Router
	tabRouter *ui.Router

	settings *ui.Signal[Settings]
	platform Platform
	// epoch counts what makes every view anew: another data source,
	// language or platform (remake). It changes with a person's choice,
	// never with data.
	epoch *ui.Signal[int]

	ws        *ui.Signal[*client.Workspace]
	wsErr     *ui.Signal[error]
	hubSeen   *ui.Signal[time.Time] // the last read with the Hub answering (hubnotice.go)
	fetching  *ui.Signal[bool]
	refetch   bool
	srcGen    int         // bumps when the source switches: older results are dropped
	renewWake *time.Timer // reads the workspace when a rest ends (renewwake.go)

	cache      map[string]*entry
	pageStates map[string]any             // pagestate.go: StateOf[T]
	scrolls    map[string]*ui.ScrollState // each page's place, by path (frame.go)

	nav     navState
	palette paletteState
	pair    pairState
	toast   *ui.Signal[toastState]
	choices *ui.Signal[map[string]*choice] // formsync.go: Chosen, Choose
	dialogs *ui.Signal[[]*openDialog]      // dialogs.go: OpenDialog
	prefs   prefStore
	inbox   inboxState
	badges  map[string]int // the tabs' numbers the shell was told (TabBadge)
	// subSeek: by a conversation's id, the sub-agent whose card it is to
	// show (OpenAgent).
	subSeek ui.Signal[map[string]string]
	// newAsk is the "＋ New" menu asked for (OpenNew), until it opens.
	newAsk *ui.Signal[*NewAt]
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

// New makes the App over a backend. Nothing loads until Attach, or at
// once with Options.Sync.
func New(b Backend, o Options) *App {
	if o.Start == "" {
		o.Start = "/home" // the Overview is the start page, on every device
	}
	a := &App{
		b: b, opts: o,
		settings: ui.NewSignal(b.Settings()),
		platform: b.Platform(),
		epoch:    ui.NewSignal(0),
		ws:       ui.NewSignal[*client.Workspace](nil),
		wsErr:    ui.NewSignalFunc[error](nil, nil),
		hubSeen:  ui.NewSignal(time.Time{}),
		fetching: ui.NewSignal(false),
		toast:    ui.NewSignalFunc(toastState{}, nil),
		dialogs:  ui.NewSignalFunc([]*openDialog(nil), nil),
		choices:  ui.NewSignalFunc(map[string]*choice{}, nil),
		newAsk:   ui.NewSignal[*NewAt](nil),
		cache:    map[string]*entry{}, pageStates: map[string]any{}, scrolls: map[string]*ui.ScrollState{},
	}
	a.Router = ui.NewRouter(o.Start)
	a.Router.Transition = ui.PageNone
	a.palette.init()
	a.pair.init()
	a.inbox.init()
	a.applyLang()
	a.nav.init()
	a.loadNav()
	if o.Sync {
		a.owner = goid()
		// The backend tells of changes from its goroutines: they are
		// applied on the frames' goroutine (Update), as in the app.
		a.stop = b.Subscribe(func(e Event) { a.queue(func() { a.onEvent(e) }) })
		a.reloadWorkspace()
	}
	return a
}

// queue runs fn on the main thread, later: after the view attached.
func (a *App) queue(fn func()) {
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

// attachSync, with Options.Sync, has what goroutines change (Update) and
// the backend tells applied by the tester's next frame.
func (a *App) attachSync() {
	if !a.opts.Sync {
		return
	}
	post := ui.Current().Post
	a.upMu.Lock()
	a.update = post
	queued := a.pending
	a.pending = nil
	a.upMu.Unlock()
	for _, fn := range queued {
		post(fn)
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
				if a.ws.Peek() == nil {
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
		return e != nil && e.state.Peek().err != nil
	})
}

// applyWorkspace shows a workspace read (by the App or given by the
// backend) and tells what follows it.
func (a *App) applyWorkspace(w *client.Workspace) {
	a.ws.Set(w)
	a.wsErr.Set(nil)
	noteVersions(w, a.platform.Release)
	a.TabBadge("board", client.NeedsYouOf(w))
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

// Update runs fn on the main thread, where it may change signals: from
// goroutines, after background work. Before Attach it waits for the
// window. With Options.Sync, on the frames' goroutine it runs at once.
func (a *App) Update(fn func()) {
	if a.opts.Sync && goid() == a.owner {
		fn()
		return
	}
	a.queue(fn)
}

// Backend is what the App reads from; pages check it for optional
// abilities: `if term, ok := a.Backend().(nui.Terminals); ok { … }`.
func (a *App) Backend() Backend { return a.b }

// Platform says where the views run. It is a plain value: when it changes
// (a phone paired), the views are made anew.
func (a *App) Platform() Platform { return a.platform }

// ── The workspace ───────────────────────────────────────────

// Workspace is the last workspace read, nil until the first read ends. It
// is a new pointer on every read: a view derives what it shows with Pick
// and binds that, and never keys a Dynamic by the workspace itself.
func (a *App) Workspace() *client.Workspace { return a.ws.Get() }

// Source is what views read the workspace through: the App, or a *Page,
// whose workspace stands still while the router keeps the page hidden.
type Source interface {
	Workspace() *client.Workspace
	loader() (*App, func() bool)
}

func (a *App) loader() (*App, func() bool) { return a, nil }

// Pick is a memo of what a view shows of the workspace: fn runs on every
// read, and what follows the memo only when the value changed. Until the
// first workspace it is the zero T. Make it in the component showing it.
//
//	title := nui.Pick(p, func(w *client.Workspace) string { return w.Hub.Name })
//	ui.Text(title)
func Pick[T comparable](s Source, fn func(w *client.Workspace) T) *ui.Memo[T] {
	return ui.NewMemo(func() T { return picked(s, fn) })
}

// PickList is Pick for values == can't compare, as the rows of a list
// (compared deeply): give it to ui.For with the rows' ids as keys.
func PickList[T any](s Source, fn func(w *client.Workspace) T) *ui.Memo[T] {
	return ui.NewMemoFunc(func() T { return picked(s, fn) }, func(x, y T) bool { return reflect.DeepEqual(x, y) })
}

func picked[T any](s Source, fn func(w *client.Workspace) T) T {
	if w := s.Workspace(); w != nil {
		return fn(w)
	}
	var zero T
	return zero
}

// Refresh reads the workspace again now (after an action).
func (a *App) Refresh() { a.reloadWorkspace() }

func (a *App) reloadWorkspace() {
	if a.fetching.Peek() {
		a.refetch = true
		return
	}
	a.fetching.Set(true)
	gen := a.srcGen
	src := a.b.Source()
	run := func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		w, err := src.Workspace(ctx)
		cancel()
		a.Update(func() {
			a.fetching.Set(false)
			if gen != a.srcGen {
				a.reloadWorkspace()
				return
			}
			if err == nil {
				a.applyWorkspace(w)
			} else if a.ws.Peek() == nil {
				a.wsErr.Set(err)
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
			if e.Unchanged && a.ws.Peek() != nil {
				a.ws.Set(e.Workspace)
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
		a.settings.Set(a.b.Settings())
		a.setPlatform()
		a.applyLang()
	case EventSource:
		a.srcGen++
		a.cache = map[string]*entry{}
		a.ResetPageStates()
		a.ws.Set(nil)
		a.wsErr.Set(nil)
		a.settings.Set(a.b.Settings())
		a.platform = a.b.Platform()
		a.remake()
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

// ── Actions ─────────────────────────────────────────────────

// Do runs an action off the main thread: an answer, a prompt, a control.
// An error shows as a toast; after it succeeds the workspace is read again
// and then, if given, runs on the main thread.
//
//	nui.Btn(nui.T("Stop"), "stop", nui.BtnDefault, nui.BtnSm).OnClick(func() {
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

// Settings are the user's settings as last saved, followed in a binding.
func (a *App) Settings() Settings { return a.settings.Get() }

// SaveSettings changes the settings: they apply at once, and are stored
// by the backend in the background.
//
//	a.SaveSettings(func(s *nui.Settings) { s.Notify.Done = on })
func (a *App) SaveSettings(change func(*Settings)) {
	s := a.settings.Peek()
	change(&s)
	if s == a.settings.Peek() {
		return
	}
	a.settings.Set(s)
	a.applyLang()
	save := func() {
		saved, err := a.b.SaveSettings(s)
		a.Update(func() {
			if err != nil {
				a.Toast(ErrText(err))
				return
			}
			a.settings.Set(saved)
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
	switch l := a.settings.Peek().Language; l {
	case "zh", "en":
		return l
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
	if changed {
		a.remake()
		if a.onLang != nil {
			a.onLang(l)
		}
	}
	// The sample workspace is made in the views' language, its role names
	// too (client.SetLanguage, as app/service.go sets them for the web
	// pages): when the language changes, make it again.
	if client.Lang() != l || client.EnglishRolesOn() != (l != "zh") {
		client.SetLanguage(l, l != "zh")
		if w := a.ws.Peek(); w != nil && w.Source == "mock" {
			a.SetSource(a.settings.Peek().Source)
		}
	}
}

// remake has every view made anew: its texts are in the views' language,
// and its rows of the data source.
func (a *App) remake() { a.epoch.Update(func(n int) int { return n + 1 }) }

// setPlatform reads the platform again (a phone's pairing changes it).
func (a *App) setPlatform() {
	if p := a.b.Platform(); p != a.platform {
		a.platform = p
		a.remake()
	}
}

// Root makes a window's content: view, in Paddock's theme, made anew only
// when the data source, the language or the platform changed. What data
// changes, view's bindings follow.
func (a *App) Root(view func()) {
	a.attachSync()
	a.followTheme()
	ui.DynamicOn(a.epoch.Get, func(int) { view() })
}

// followTheme gives the window Paddock's theme: the appearance the user
// chose (or the system's), in their accent.
func (a *App) followTheme() {
	c := ui.Current()
	light, dark := ui.LightTheme(), ui.DarkTheme()
	type key struct {
		theme, accent string
		prefs         ui.Preferences
	}
	ui.Watch(func() key {
		st := a.settings.Get()
		return key{st.Theme, st.Accent, c.Preferences()}
	}, func(k key, _ key) {
		l, d := uiTheme(light.WithPreferences(k.prefs), k.accent), uiTheme(dark.WithPreferences(k.prefs), k.accent)
		switch k.theme {
		case "light":
			d = l
		case "dark":
			l = d
		}
		c.SetThemes(l, d)
	})
}

// ── Toasts ──────────────────────────────────────────────────

// toastState is the toast shown; n counts them (0: none).
type toastState struct {
	n    int
	msg  string
	stay time.Duration
	// yes is a button on the toast (Open), no a second one (not now).
	yes, no toastButton
}

type toastButton struct {
	label string
	act   func()
}

func (a *App) showToast(t toastState) {
	t.n = a.toast.Peek().n + 1
	a.toast.Set(t)
}

// Toast shows a short message for 5 seconds.
func (a *App) Toast(msg string) { a.showToast(toastState{msg: msg, stay: 5 * time.Second}) }

// ToastAction is a toast with a button (Added Reviewer · Open); it stays
// a little longer, for the button to be reached.
func (a *App) ToastAction(msg, label string, act func()) {
	a.showToast(toastState{msg: msg, stay: 8 * time.Second, yes: toastButton{label, act}})
}

// ToastChoice is a toast that asks: a button for yes and one for not now
// (either closes it); it stays a while, for the person to answer.
func (a *App) ToastChoice(msg, yes string, onYes func(), no string, onNo func()) {
	a.showToast(toastState{msg: msg, stay: 15 * time.Second, yes: toastButton{yes, onYes}, no: toastButton{no, onNo}})
}

// Toasting says whether a toast shows now.
func (a *App) Toasting() bool { return a.toast.Get().msg != "" }

// closeToast takes the toast shown away, keeping the count.
func (a *App) closeToast() { a.toast.Set(toastState{n: a.toast.Peek().n}) }

// workspaceWatchers are told of each workspace read (OnWorkspace).
var workspaceWatchers []func(*App, *client.Workspace)

// OnWorkspace has fn told of every workspace the App reads, on the main
// thread: for what a page offers wherever the person is (a toast).
// Call it from an init.
func OnWorkspace(fn func(*App, *client.Workspace)) {
	workspaceWatchers = append(workspaceWatchers, fn)
}
