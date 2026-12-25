package nui

import (
	"context"
	"errors"
	"runtime"
	"sync"

	"paddock/app/client"
)

// SourceBackend is a Backend over one client.Source, with settings kept in
// memory: the browser build (the website's demo, on sample.New (client/sample)) and
// view tests. Switching sources is not possible; the language and theme
// are.
type SourceBackend struct {
	mu       sync.Mutex
	src      client.Source
	settings Settings
	platform Platform
	subs     map[int]func(Event)
	next     int
	cancel   context.CancelFunc
}

// NewSourceBackend wraps src. Its changes reach subscribers as events.
func NewSourceBackend(src client.Source, p Platform) *SourceBackend {
	if p.OS == "" {
		p.OS = runtime.GOOS
	}
	if p.SystemLanguage == "" {
		p.SystemLanguage = "en"
	}
	s := DefaultSettings()
	s.Source = src.Kind()
	s.Onboarded = true
	b := &SourceBackend{src: src, settings: s, platform: p, subs: map[int]func(Event){}}
	ctx, cancel := context.WithCancel(context.Background())
	b.cancel = cancel
	// Register before returning so the first workspace read cannot race
	// past subscription setup and miss a subsequent change.
	tell := func(ch client.Change) {
		e := Event{Kind: EventWorkspace, Workspace: ch.Workspace}
		if ch.Kind == "session" {
			e = Event{Kind: EventSession, SessionID: ch.SessionID}
		}
		b.emit(e)
	}
	if t, ok := src.(client.ChangeTeller); ok {
		stop := t.TellChanges(tell)
		b.cancel = func() { stop(); cancel() }
		return b
	}
	changes := src.Changes(ctx)
	go func() {
		for {
			select {
			case <-ctx.Done():
				return
			case ch, ok := <-changes:
				if !ok {
					return
				}
				tell(ch)
			}
		}
	}()
	return b
}

// Close stops following the source and closes it.
func (b *SourceBackend) Close() error {
	b.cancel()
	return b.src.Close()
}

func (b *SourceBackend) emit(e Event) {
	b.mu.Lock()
	fns := make([]func(Event), 0, len(b.subs))
	for _, fn := range b.subs {
		fns = append(fns, fn)
	}
	b.mu.Unlock()
	for _, fn := range fns {
		fn(e)
	}
}

func (b *SourceBackend) Source() client.Source { return b.src }

func (b *SourceBackend) SetSource(kind string) error {
	if kind == b.src.Kind() {
		return nil
	}
	return errors.New("this build shows the sample workspace only")
}

func (b *SourceBackend) Settings() Settings {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.settings
}

func (b *SourceBackend) SaveSettings(s Settings) (Settings, error) {
	b.mu.Lock()
	s.Source, s.Hub = b.settings.Source, b.settings.Hub
	changed := s != b.settings
	b.settings = s
	b.mu.Unlock()
	if changed {
		go b.emit(Event{Kind: EventSettings})
	}
	return s, nil
}

func (b *SourceBackend) Platform() Platform { return b.platform }

func (b *SourceBackend) Subscribe(fn func(Event)) func() {
	b.mu.Lock()
	id := b.next
	b.next++
	b.subs[id] = fn
	b.mu.Unlock()
	return func() {
		b.mu.Lock()
		delete(b.subs, id)
		b.mu.Unlock()
	}
}
