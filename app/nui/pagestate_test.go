package nui

import (
	"paddock/app/client/sample"
	"testing"
)

func TestStateOfIsolationAndSourceReset(t *testing.T) {
	type counter struct{ n int }

	backend := NewSourceBackend(sample.New(false), Platform{Sample: true})
	t.Cleanup(func() { backend.Close() })
	a1 := New(backend, Options{Sync: true})
	t.Cleanup(a1.Close)
	a2 := &App{}

	s1 := StateOf(a1, "test.counter", func() *counter { return &counter{n: 1} })
	s1.n = 42
	if got := StateOf(a1, "test.counter", func() *counter { return &counter{n: 99} }); got != s1 || got.n != 42 {
		t.Fatalf("same App returned new state: got=%+v", got)
	}
	if got := StateOf(a2, "test.counter", func() *counter { return &counter{n: 7} }); got.n != 7 {
		t.Fatalf("second App leaked state from first: got=%+v", got)
	}

	a1.onEvent(Event{Kind: EventSource})
	if got := StateOf(a1, "test.counter", func() *counter { return &counter{n: 5} }); got.n != 5 {
		t.Fatalf("EventSource did not clear state: got=%+v", got)
	}
	if got := StateOf[counter](a2, "test.counter", nil); got.n != 7 {
		t.Fatalf("EventSource reset another App: %+v", got)
	}
}
