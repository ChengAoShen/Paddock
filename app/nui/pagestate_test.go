package nui

import "testing"

func TestStateOfIsolationAndSourceReset(t *testing.T) {
	type counter struct{ n int }

	a1 := &App{}
	a2 := &App{}

	s1 := StateOf(a1, "test.counter", func() *counter { return &counter{n: 1} })
	s1.n = 42
	if got := StateOf(a1, "test.counter", func() *counter { return &counter{n: 99} }); got != s1 || got.n != 42 {
		t.Fatalf("same App returned new state: got=%+v", got)
	}
	if got := StateOf(a2, "test.counter", func() *counter { return &counter{n: 7} }); got.n != 7 {
		t.Fatalf("second App leaked state from first: got=%+v", got)
	}

	a1.ResetPageStates()
	if got := StateOf(a1, "test.counter", func() *counter { return &counter{n: 5} }); got.n != 5 {
		t.Fatalf("ResetPageStates did not clear state: got=%+v", got)
	}
}
