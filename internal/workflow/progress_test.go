package workflow

import (
	"sync"
	"testing"
	"time"
)

// Progress reads the live runs while their steps run: go test -race
// checks it holds the engine's lock against the runners' updates.
func TestProgressWhileRunning(t *testing.T) {
	rt := newFakeRT()
	e := openTest(t, rt, nil)
	defer e.Close()
	stop := make(chan struct{})
	var wg sync.WaitGroup
	var seen [2]int
	wg.Add(1)
	go func() {
		defer wg.Done()
		for {
			select {
			case <-stop:
				return
			default:
				for _, p := range e.Progress() {
					seen = max2(seen, p)
				}
			}
		}
	}()
	r, err := e.Start(StartRequest{Dir: t.TempDir(), Goal: "never done", Definition: stages(6, Limits{MaxIterations: 3})})
	if err != nil {
		t.Fatal(err)
	}
	r = waitStatus(t, e, r.ID, RunWaiting, 5*time.Second)
	close(stop)
	wg.Wait()
	// The run can end between two samples, so seeing it is not certain;
	// what is seen must be right (the exact numbers: TestProgressUnboundedLoop).
	if seen[1] != 0 && seen[1] != 6 || seen[0] > 3 {
		t.Fatalf("progress seen %v, want up to 3 of 6", seen)
	}
}

func max2(a, b [2]int) [2]int {
	if b[0] > a[0] || b[1] > a[1] {
		return b
	}
	return a
}

// A loop with no round limit has no "of": it is left out (the board then
// shows the lead's plan) rather than reported as round n of 0.
func TestProgressUnboundedLoop(t *testing.T) {
	e := openTest(t, newFakeRT(), nil)
	defer e.Close()
	e.mu.Lock()
	e.runs["free"] = &runCtl{run: &Run{ID: "free", Team: "tf", Status: RunRunning, Iteration: 4}}
	e.runs["capped"] = &runCtl{run: &Run{ID: "capped", Team: "tc", Status: RunRunning, Iteration: 2, Limits: Limits{MaxIterations: 5}}}
	e.runs["over"] = &runCtl{run: &Run{ID: "over", Team: "to", Status: RunRunning, Iteration: 7, Limits: Limits{MaxIterations: 5}}}
	e.mu.Unlock()
	p := e.Progress()
	if v, ok := p["tf"]; ok {
		t.Errorf("unbounded loop reported %v", v)
	}
	if p["tc"] != [2]int{2, 5} {
		t.Errorf("capped loop %v, want 2 of 5", p["tc"])
	}
	if p["to"] != [2]int{5, 5} {
		t.Errorf("loop past its limit %v, want 5 of 5", p["to"])
	}
	e.mu.Lock()
	delete(e.runs, "free")
	delete(e.runs, "capped")
	delete(e.runs, "over")
	e.mu.Unlock()
}
