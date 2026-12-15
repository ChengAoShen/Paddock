package secretary

import (
	"testing"
	"time"
)

// withTick makes the briefing loop's tick d for the env made after it.
func withTick(t *testing.T, d time.Duration) {
	old := secretaryTick
	secretaryTick = d
	t.Cleanup(func() { secretaryTick = old })
}

// Off, the secretary's briefing loop runs nothing: no look at what needs
// the person however short its tick. On, it looks; off again, it stops.
func TestSecretaryOffRunsNothing(t *testing.T) {
	withTick(t, 20*time.Millisecond)
	e := newEnv(t)
	time.Sleep(300 * time.Millisecond) // 15 ticks, were it ticking
	if n := e.sec.looks.Load(); n != 0 {
		t.Fatalf("off, it looked %d times", n)
	}
	e.enableSecretary(t, SecretarySettings{Brief: true})
	waitFor(t, "a look once on", 5*time.Second, func() bool { return e.sec.looks.Load() > 1 })
	r := e.sec.secRecord()
	r.Enabled = false
	if err := e.sec.putSecRecord(r); err != nil {
		t.Fatal(err)
	}
	time.Sleep(100 * time.Millisecond) // a look under way ends
	at := e.sec.looks.Load()
	time.Sleep(300 * time.Millisecond)
	if n := e.sec.looks.Load() - at; n != 0 {
		t.Fatalf("off again, it looked %d times", n)
	}
}

// Turned on, it looks at once, not at its next tick.
func TestSecretaryOnLooksAtOnce(t *testing.T) {
	withTick(t, time.Hour)
	e := newEnv(t)
	e.enableSecretary(t, SecretarySettings{Brief: true})
	waitFor(t, "a look at once", 5*time.Second, func() bool { return e.sec.looks.Load() > 0 })
}
