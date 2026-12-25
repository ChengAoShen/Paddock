package nui

import (
	"context"
	"slices"
	"time"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
)

// Reading more than the workspace: a session's conversation, the approval
// rules, a diff. Values are cached by key in the App, so that a page
// opened again shows what it had at once while it is read again.

// Data is a value as Loaded has it: the value once read, an error, and
// whether a read is going on (a value stays shown while it is read again).
type Data[T any] struct {
	Value   T
	Err     error
	Ready   bool // Value holds a read's result
	Loading bool
}

// Fetch reads a value from the source, off the main thread.
type Fetch[T any] func(ctx context.Context, s client.Source) (T, error)

// Loaded is a value read off the main thread, followed where Get is read.
type Loaded[T any] struct {
	entry *ui.Signal[*entry]
}

// Get is the value as it is now, followed in a binding.
func (l *Loaded[T]) Get() Data[T] {
	e := l.entry.Get()
	if e == nil {
		return Data[T]{}
	}
	st := e.state.Get()
	d := Data[T]{Err: st.err, Ready: st.ready, Loading: st.loading}
	if v, ok := st.val.(T); ok {
		d.Value = v
	}
	return d
}

// Value is Get's value, the zero T until it is read.
func (l *Loaded[T]) Value() T { return l.Get().Value }

// Ready says, followed, whether a read ended.
func (l *Loaded[T]) Ready() bool { return l.Get().Ready }

// LoadedView shows view once d is read, a placeholder until then, or its
// error.
func LoadedView[T any](d *Loaded[T], view func()) {
	ui.Show(d.Ready, func() {
		ui.Show(func() bool { return d.Get().Err != nil }, func() {
			ErrorText(func() string {
				if err := d.Get().Err; err != nil {
					return ErrText(err)
				}
				return ""
			})
		}, view)
	}, func() { Loading() })
}

type entry struct {
	key    string
	state  *ui.Signal[entryState]
	read   func(ctx context.Context, s client.Source) (any, error)
	stale  bool
	shown  int // the components showing it
	used   time.Time
	cancel context.CancelFunc // ends the read going on
}

type entryState struct {
	val            any
	err            error
	ready, loading bool
}

// Load reads a value off the main thread and caches it by key. Call it
// once, in the component showing the value; it starts the read. The value
// is read again, while the old one stays shown, after a change it may
// depend on:
//
//   - keys "session:<id>" and "session:<id>:<anything>" after that
//     session's change (session:changed);
//   - every other key after a change of the workspace, but those starting
//     with KeepPrefix.
//
// One nobody shows, or whose page the router keeps hidden (give Load the
// *Page), is read again when it shows. key must name everything fetch
// reads; for a key that changes, LoadLatest.
//
//	d := nui.Load(p, "session:"+id, func(ctx context.Context, s client.Source) (*client.SessionDetail, error) {
//		return s.Session(ctx, id)
//	})
//	ui.Show(d.Ready, func() { … }, func() { nui.Loading() })
func Load[T any](s Source, key string, fetch Fetch[T]) *Loaded[T] {
	return load(s, func() (string, Fetch[T]) { return key, fetch }, true)
}

// LoadLatest is Load for a key that changes, as a search as the person
// types: which reads the signals the key is made of and returns it with
// its fetch ("" loads nothing). A read of the older key still going on is
// cancelled, unless another component shows it.
func LoadLatest[T any](s Source, which func() (string, Fetch[T])) *Loaded[T] {
	return load(s, which, false)
}

// load is LoadLatest; fixed: the key does not change.
func load[T any](s Source, which func() (string, Fetch[T]), fixed bool) *Loaded[T] {
	a, showing := s.loader()
	type want struct {
		key   string
		fetch Fetch[T]
		show  bool
	}
	read := func() want {
		k, f := which()
		return want{k, f, showing == nil || showing()}
	}
	first := ui.Untrack(read)
	hold := func(w want) *entry {
		if w.key == "" {
			return nil
		}
		return a.entryOf(w.key, func(ctx context.Context, s client.Source) (any, error) { return w.fetch(ctx, s) })
	}
	// The first entry is there from the first frame: what the cache has
	// shows at once.
	cur := hold(first)
	l := &Loaded[T]{entry: ui.NewSignal(cur)}
	held := first.show
	if held {
		a.showEntry(cur)
	}
	ui.OnCleanup(func() {
		if held {
			a.hideEntry(cur, false)
		}
	})
	if fixed && showing == nil {
		return l // nothing of it changes
	}
	ui.WatchFunc(read, func(w, _ want) {
		if e := hold(w); e != cur || w.show != held {
			if held {
				a.hideEntry(cur, e != cur)
			}
			cur, held = e, w.show
			if held {
				a.showEntry(e)
			}
			l.entry.Set(e)
		}
	}, func(x, y want) bool { return x.key == y.key && x.show == y.show })
	return l
}

func (a *App) entryOf(key string, read func(context.Context, client.Source) (any, error)) *entry {
	e := a.cache[key]
	if e == nil {
		// Written as the component that asks for it is made (a read that
		// ends at once, in tests): the App's own, not the component's.
		e = &entry{key: key, state: ui.NewSignalFunc(entryState{}, nil).OwnedWrite(), used: time.Now()}
		a.cache[key] = e
		if len(a.cache) > loadKeep {
			a.trimCache(time.Now())
		}
	}
	e.read = read
	return e
}

func (a *App) showEntry(e *entry) {
	if e == nil {
		return
	}
	e.shown++
	e.used = time.Now()
	if st := e.state.Peek(); (!st.ready || e.stale) && !st.loading {
		a.readEntry(e)
	}
}

// hideEntry lets go of e; drop ends its read when nobody else shows it.
func (a *App) hideEntry(e *entry, drop bool) {
	if e == nil {
		return
	}
	e.shown--
	e.used = time.Now()
	if drop && e.shown == 0 && e.state.Peek().loading && e.cancel != nil && a.cache[e.key] == e {
		e.cancel()
		delete(a.cache, e.key)
	}
}

// readEntry reads e now.
func (a *App) readEntry(e *entry) {
	e.stale = false
	st := e.state.Peek()
	st.loading = true
	e.state.Set(st)
	src, read := a.b.Source(), e.read
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	e.cancel = cancel
	a.Background(func() {
		v, err := read(ctx, src)
		cancel()
		a.Update(func() {
			if a.cache[e.key] != e {
				return // another source, or let go of, by now
			}
			e.cancel = nil
			st := e.state.Peek()
			st.loading = false
			if err == nil || !st.ready {
				st.val, st.err, st.ready = v, err, true
			}
			e.state.Set(st)
			if e.stale && e.shown > 0 {
				a.readEntry(e)
			}
		})
	})
}

// KeepPrefix begins a Load key that a workspace change does not make
// stale (markStaleOnWorkspace): the key itself changes when what it
// loads may have, or Reload marks it.
const KeepPrefix = "keep:"

// Reload has a key read again (after an action that changed it): now if
// it shows, else when it next does.
func (a *App) Reload(key string) {
	if e := a.cache[key]; e != nil {
		a.staleEntry(e)
	}
}

func (a *App) staleEntry(e *entry) {
	e.stale = true
	if e.shown > 0 && !e.state.Peek().loading {
		a.readEntry(e)
	}
}

// loadKeep bounds Load's cache: past it, a new key lets go of the values
// not shown for loadIdle, the least recently shown first, down to
// loadKeep; markStale lets go of every value not shown for 5 minutes.
const (
	loadKeep = 384
	loadIdle = 30 * time.Second
)

func (a *App) trimCache(now time.Time) {
	var old []string
	for k, e := range a.cache {
		if e.shown == 0 && !e.state.Peek().loading && now.Sub(e.used) >= loadIdle {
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
		if e.shown == 0 && e.used.Before(cutoff) && !e.state.Peek().loading {
			delete(a.cache, k) // not shown for a while: forget it
			continue
		}
		if match(k) {
			a.staleEntry(e)
		}
	}
}

// SearchDelay is how long a search box's text holds still before it is
// searched for (Settled).
const SearchDelay = 300 * time.Millisecond

// Settled follows text once it has held still for d: what a search box's
// text reads, so that a search starts when the person pauses, not on
// every key. The first value, and an empty one, come at once.
func Settled(a *App, text func() string, d time.Duration) *ui.Signal[string] {
	c := ui.Current()
	out := ui.NewSignal(ui.Untrack(text))
	ui.Watch(text, func(v, _ string) {
		if v == "" || d <= 0 || a.opts.Sync {
			out.Set(v)
			return
		}
		ui.OnCleanup(c.After(d, func() { out.Set(v) })) // ends as text changes again
	})
	return out
}
