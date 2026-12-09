package gateway

import (
	"fmt"
	"testing"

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
