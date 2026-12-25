package client

import (
	"context"
	"net/http"
	"slices"
	"sync"
	"testing"
	"testing/synctest"
	"time"
)

// What another device (the person's phone) does while this one's window
// stays as it is, open but unattended: this one shows it soon after, and
// not what it had.

// otherDevice runs f against this machine's own Hub (agentd in the
// process, saying what changed) and against one this computer joined.
// changed is agentd's signal of what; until does do and waits for a change
// it brings, at most a few seconds.
func otherDevice(t *testing.T, f func(t *testing.T, fake *trafficHub, l *Live, changed func(what string), until func(do func(), is func(Change) bool) bool, rig *trafficRig)) {
	run := func(name string, f func(t *testing.T)) {
		t.Run(name, func(t *testing.T) {
			t.Setenv("PADDOCK_HOME", t.TempDir())
			synctest.Test(t, func(t *testing.T) {
				freshForeground()
				f(t)
			})
			freshForeground()
		})
	}
	until := func(ctx context.Context, l *Live) func(func(), func(Change) bool) bool {
		var mu sync.Mutex
		var got []Change
		ch := l.Changes(ctx)
		go func() {
			for {
				select {
				case <-ctx.Done():
					return
				case c := <-ch:
					mu.Lock()
					got = append(got, c)
					mu.Unlock()
				}
			}
		}()
		return func(do func(), is func(Change) bool) bool {
			synctest.Wait()
			mu.Lock()
			got = nil
			mu.Unlock()
			do()
			for range 60 {
				mu.Lock()
				ok := slices.ContainsFunc(got, is)
				mu.Unlock()
				if ok {
					return true
				}
				time.Sleep(100 * time.Millisecond)
			}
			return false
		}
	}
	run("this machine", func(t *testing.T) {
		fake := newTrafficHub()
		var signal func(string)
		fake.changed = func() { signal("event") }
		l := NewLive(LiveOptions{Agentd: "http://agentd", Gateway: "http://gateway",
			HTTP: streamClient(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Host == "agentd" {
					fake.agentd().ServeHTTP(w, r)
				} else {
					fake.gateway().ServeHTTP(w, r)
				}
			})),
			Changes: func(fn func(string)) func() { signal = fn; return func() {} }})
		defer l.Close()
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		f(t, fake, l, func(what string) { signal(what) }, until(ctx, l), nil)
	})
	run("a joined Hub", func(t *testing.T) {
		r := newTrafficRig(t)
		defer r.stop()
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		f(t, r.fake, r.live, func(string) { r.srv.Changed() }, until(ctx, r.live), r)
	})
}

// The lists kept a while (the agent programs, their defaults, the
// library) are read again after another device's action too.
func TestOtherDevicesActionReadsKeptLists(t *testing.T) {
	otherDevice(t, func(t *testing.T, fake *trafficHub, l *Live, changed func(string), until func(do func(), is func(Change) bool) bool, _ *trafficRig) {
		time.Sleep(time.Minute) // its first reads are over
		if !until(func() {
			fake.mu.Lock()
			fake.more = []AgentdAgent{{ID: "qwen", Name: "Qwen Code", Installed: true}}
			fake.mu.Unlock()
			changed("write")
		}, func(c Change) bool {
			return c.Workspace != nil && slices.ContainsFunc(c.Workspace.Programs, func(p Program) bool { return p.ID == "qwen" })
		}) {
			t.Error("the program added on the phone does not show")
		}
	})
}

// A conversation open on this computer, quiet for a while (its stream is
// no longer followed): what is said in it on the phone is told, so the
// page reads it again.
func TestOtherDevicesMessageInAQuietConversation(t *testing.T) {
	otherDevice(t, func(t *testing.T, fake *trafficHub, l *Live, changed func(string), until func(do func(), is func(Change) bool) bool, _ *trafficRig) {
		if _, err := l.Session(t.Context(), "s3"); err != nil {
			t.Fatal(err)
		}
		time.Sleep(10 * time.Minute)
		if !until(func() { fake.setStatus("s3", "running") }, func(c Change) bool { return c.Kind == "session" && c.SessionID == "s3" }) {
			t.Error("the open conversation is not told it went on")
		}
	})
}

// A computer that slept with its window open missed its Hub's notices,
// and the app believes it was in front all along: waking reads.
func TestWokenReadsWhatItMissed(t *testing.T) {
	otherDevice(t, func(t *testing.T, fake *trafficHub, l *Live, changed func(string), until func(do func(), is func(Change) bool) bool, r *trafficRig) {
		if r == nil {
			t.Skip("its own Hub slept with it")
		}
		time.Sleep(time.Minute)
		r.asleep.Store(true)
		fake.setStatus("s3", "running")
		time.Sleep(5 * time.Second)
		r.asleep.Store(false)
		if !until(Woke, func(c Change) bool {
			return c.Workspace != nil && slices.ContainsFunc(c.Workspace.Agents, func(a Agent) bool { return a.ID == "s3" && a.Status == StatusRunning })
		}) {
			t.Error("what changed while the computer slept does not show")
		}
	})
}
