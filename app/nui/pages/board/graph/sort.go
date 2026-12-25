package graph

import (
	"math"
	"sort"
	"strings"
	"time"

	"paddock/app/client"
)

// ── Sorting ───────────────────────────────────────────────

// Lively: running, starting, waiting, error or with approvals pending.
func Lively(a *client.Agent, approvals map[string]int) bool {
	switch a.Status {
	case client.StatusRunning, client.StatusStarting, client.StatusWaiting, client.StatusError:
		return true
	}
	return approvals[a.ID] > 0
}

func finished(s client.Status) bool {
	return s == client.StatusDone || s == client.StatusStopped || s == client.StatusIdle
}

// Rank is the attention rank: waiting for approval > error > running > idle > stopped > done.
func Rank(a *client.Agent, approvals map[string]int) int {
	switch {
	case a.Shown() == client.StatusWaiting:
		return 0
	case a.Shown() == client.StatusError:
		return 1
	case client.Busy(a.State) || a.Status == client.StatusRunning || a.Status == client.StatusStarting:
		return 2
	case a.Status == client.StatusIdle || a.Status == client.StatusQueued:
		return 3
	case a.Status == client.StatusStopped:
		// Waiting to be resumed, not finished work: a region of its own
		// (it read "Done" after agentd restarted, when every session is).
		return 4
	}
	return 5
}

// rankNames are the status regions, in rank order.
var rankNames = []string{"waiting", "error", "running", "idle", "stopped", "done"}

type keyed struct {
	key     string
	rank    int
	recent  int64
	name    string
	cost    float64
	created int64
	done    bool
}

func ms(t time.Time) int64 {
	if t.IsZero() {
		return 0
	}
	return t.UnixMilli()
}

func keyedAgent(a *client.Agent, approvals map[string]int) keyed {
	return keyed{key: a.ID, rank: Rank(a, approvals), recent: ms(a.Updated), name: a.Name, cost: a.CostUSD, created: ms(a.Started), done: finished(a.Status)}
}

func keyedGroup(key, title string, list []*client.Agent, approvals map[string]int) keyed {
	list = working(list)
	r, recent, cost, created := 9, int64(0), 0.0, int64(math.MaxInt64)
	done := true
	for _, a := range list {
		r = min(r, Rank(a, approvals))
		recent = max(recent, ms(a.Updated))
		cost += a.CostUSD
		created = min(created, ms(a.Started))
		done = done && finished(a.Status)
	}
	if created == math.MaxInt64 {
		created = 0
	}
	return keyed{key: key, rank: r, recent: recent, name: title, cost: cost, created: created, done: done}
}

// localeCompare approximates JS's String.localeCompare: case folded
// first, then exact.
func localeCompare(a, b string) int {
	if c := strings.Compare(strings.ToLower(a), strings.ToLower(b)); c != 0 {
		return c
	}
	return strings.Compare(a, b)
}

func sign64(v int64) int {
	switch {
	case v < 0:
		return -1
	case v > 0:
		return 1
	}
	return 0
}

func signF(v float64) int {
	switch {
	case v < 0:
		return -1
	case v > 0:
		return 1
	}
	return 0
}

func cmpKeyed(mode SortMode, a, b keyed) int {
	d := 0
	switch mode {
	case SortAttention:
		d = a.rank - b.rank
		if d == 0 {
			d = sign64(b.recent - a.recent)
		}
	case SortRecent:
		d = sign64(b.recent - a.recent)
	case SortName:
		d = localeCompare(a.name, b.name)
	case SortCost:
		d = signF(b.cost - a.cost)
	case SortCreated:
		d = sign64(b.created - a.created)
	case SortManual: // what has no place in the person's order: the new last
		d = sign64(a.created - b.created)
	}
	if d != 0 {
		return d
	}
	if d = localeCompare(a.name, b.name); d != 0 {
		return d
	}
	return strings.Compare(a.key, b.key)
}

// SortAgents orders a flat list the board's way (timeline lanes, kanban cards).
func SortAgents(list []client.Agent, mode SortMode, approvals map[string]int) []client.Agent {
	out := append([]client.Agent(nil), list...)
	ks := make(map[string]keyed, len(out))
	for i := range out {
		ks[out[i].ID] = keyedAgent(&out[i], approvals)
	}
	sort.SliceStable(out, func(i, j int) bool { return cmpKeyed(mode, ks[out[i].ID], ks[out[j].ID]) < 0 })
	return out
}

// arrange orders items: pinned first, then (done trees last when
// sinkDone) the applied snapshot, then the newcomers in the wanted order.
// It records the wanted order in desired.
func arrange[T any](items []T, k func(T) keyed, mode SortMode, order map[string]int, pin []string, desired *[]string, sinkDone bool) []T {
	type kv struct {
		x T
		k keyed
	}
	ks := make([]kv, len(items))
	for i, x := range items {
		ks[i] = kv{x, k(x)}
	}
	pinIdx := func(key string) int {
		for i, p := range pin {
			if p == key {
				return i
			}
		}
		return math.MaxInt32
	}
	b2i := func(b bool) int {
		if b {
			return 1
		}
		return 0
	}
	want := append([]kv(nil), ks...)
	sort.SliceStable(want, func(i, j int) bool {
		a, b := want[i].k, want[j].k
		if d := pinIdx(a.key) - pinIdx(b.key); d != 0 {
			return d < 0
		}
		if sinkDone {
			if d := b2i(a.done) - b2i(b.done); d != 0 {
				return d < 0
			}
		}
		return cmpKeyed(mode, a, b) < 0
	})
	for _, w := range want {
		*desired = append(*desired, w.k.key)
	}
	out := make([]T, len(want))
	if order == nil {
		for i, w := range want {
			out[i] = w.x
		}
		return out
	}
	wi := make(map[string]int, len(want))
	for i, w := range want {
		wi[w.k.key] = i
	}
	ord := func(key string) int {
		if v, ok := order[key]; ok {
			return v
		}
		return math.MaxInt32
	}
	sorted := append([]kv(nil), ks...)
	sort.SliceStable(sorted, func(i, j int) bool {
		a, b := sorted[i].k.key, sorted[j].k.key
		if pa, pb := pinIdx(a), pinIdx(b); pa != pb {
			return pa < pb
		}
		if oa, ob := ord(a), ord(b); oa != ob {
			return oa < ob
		}
		return wi[a] < wi[b]
	})
	for i, s := range sorted {
		out[i] = s.x
	}
	return out
}
