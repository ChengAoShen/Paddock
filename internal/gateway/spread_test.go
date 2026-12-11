package gateway

import (
	"fmt"
	"sync"
	"testing"
	"time"

	"paddock/internal/pool"
)

// count is how many requests each key served so far.
func (k *keyed) count() map[string]int {
	k.mu.Lock()
	defer k.mu.Unlock()
	n := map[string]int{}
	for _, s := range k.served {
		n[s]++
	}
	return n
}

// TestConcurrentConversationsSpread: 20 conversations at once, 3 turns
// each, under smart. Windows are read every few minutes, so between two
// reads every new conversation went to the same account (GROUPS-TEST
// scenario 8: 60 of 60 requests on one, with windows and without). New
// conversations now count those already on each account, so they spread;
// each conversation still stays on its account.
func TestConcurrentConversationsSpread(t *testing.T) {
	for _, windows := range []bool{false, true} {
		t.Run(fmt.Sprint("windows=", windows), func(t *testing.T) {
			gw, g, _ := keyedGW(t, pool.Smart, "key-one", "key-two", "key-three")
			if windows {
				now := pool.Now()
				as := g.Providers()[0].Accounts()
				as[0].State.SetWindow("5h", pool.Window{UsedPercent: 50, ResetAt: now.Add(4 * time.Hour)})
				as[1].State.SetWindow("5h", pool.Window{UsedPercent: 20, ResetAt: now.Add(time.Hour)})
				as[2].State.SetWindow("5h", pool.Window{UsedPercent: 80, ResetAt: now.Add(30 * time.Minute)})
			}
			var wg sync.WaitGroup
			for i := range 20 {
				wg.Add(1)
				go func() {
					defer wg.Done()
					for range 3 {
						if code, body := askAs(t, gw.URL, fmt.Sprintf("c%d", i), fmt.Sprintf("conversation %d", i)); code != 200 {
							t.Errorf("c%d: %d %s", i, code, body)
						}
					}
				}()
			}
			wg.Wait()
			onAcct := map[string]map[string]bool{} // account -> conversations
			convAcct := map[string]string{}
			for _, e := range g.Routes() {
				if prev, ok := convAcct[e.Session]; ok && prev != e.AccountID {
					t.Errorf("%s moved from %s to %s", e.Session, prev, e.AccountID)
				}
				convAcct[e.Session] = e.AccountID
				if onAcct[e.AccountID] == nil {
					onAcct[e.AccountID] = map[string]bool{}
				}
				onAcct[e.AccountID][e.Session] = true
			}
			if len(convAcct) != 20 || len(onAcct) != 3 {
				t.Fatalf("%d conversations on %d accounts: %v", len(convAcct), len(onAcct), onAcct)
			}
			minN, maxN := 20, 0
			for _, cs := range onAcct {
				minN = min(minN, len(cs))
				maxN = max(maxN, len(cs))
			}
			if maxN-minN > pool.LoadStep {
				t.Errorf("uneven spread across accounts (min=%d max=%d, LoadStep=%d): %v", minN, maxN, pool.LoadStep, onAcct)
			}
		})
	}
}

// TestKeysWithNoWindowShareTheWork: three API keys (no usage window
// read) and 30 new conversations one after another. Under least used,
// smart and pace every one went to the first key (GROUPS-TEST scenario
// 5: 30/0/0, the unknown use read as 0 % alike); they now go by what
// the gateway sent each key lately, so the keys share them. In order
// still keeps the list.
func TestKeysWithNoWindowShareTheWork(t *testing.T) {
	for _, s := range []string{pool.LeastUsed, pool.Smart, pool.Pace, pool.Ordered} {
		t.Run(s, func(t *testing.T) {
			gw, _, k := keyedGW(t, s, "key-one", "key-two", "key-three")
			for i := range 30 {
				if code, body := askAs(t, gw.URL, fmt.Sprintf("s%d", i), fmt.Sprintf("conversation %d", i)); code != 200 {
					t.Fatalf("request %d: %d %s", i, code, body)
				}
			}
			n := k.count()
			if s == pool.Ordered {
				if n["key-one"] != 30 {
					t.Fatalf("in order: %v, want all on key-one", n)
				}
				return
			}
			for _, key := range []string{"key-one", "key-two", "key-three"} {
				if n[key] < 8 || n[key] > 12 {
					t.Fatalf("%s: %v, want about 10 each", s, n)
				}
			}
		})
	}
}
