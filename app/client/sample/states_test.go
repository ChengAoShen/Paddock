package sample

import (
	"bytes"
	"context"
	"flag"
	"fmt"
	"os"
	"strings"
	"testing"

	"paddock/app/client"
)

// testdata/states.txt is what the sample workspace showed of states and
// numbers before the App read them from the Hub's snapshot alone: the
// sample, which plays a Hub, must show the same.
//
//	go test ./client/sample -run TestSampleStates -update-states

var updateStates = flag.Bool("update-states", false, "write testdata/states.txt")

// sampleStates is what the sample workspace shows of states and numbers:
// each agent's and task's state, the counts, the queues. Its clocks are
// left out (the sample is seeded from now).
func sampleStates(w *client.Workspace) []byte {
	var b strings.Builder
	fmt.Fprintf(&b, "counts %+v needs-you %d\n", w.Counts, client.NeedsYouOf(w))
	for _, a := range w.Agents {
		fmt.Fprintf(&b, "agent %s status=%s state=%s waiting=%d background=%v shown=%s\n", a.ID, a.Status, a.State, a.Waiting, a.Background, a.Shown())
	}
	for _, a := range w.EndedSubs {
		fmt.Fprintf(&b, "ended %s status=%s state=%s\n", a.ID, a.Status, a.State)
	}
	for _, t := range w.Tasks {
		fmt.Fprintf(&b, "task %s status=%s state=%s progress=%v\n", t.ID, t.Status, t.State, t.Progress)
	}
	for _, a := range w.Approvals {
		fmt.Fprintf(&b, "approval %s %s\n", a.ID, a.SessionID)
	}
	for _, a := range w.Routed {
		fmt.Fprintf(&b, "routed %s %s\n", a.ID, a.SessionID)
	}
	for _, it := range w.Attention {
		fmt.Fprintf(&b, "attention %s %s needs-you=%v\n", it.ID, it.Kind, it.NeedsYou())
	}
	return []byte(b.String())
}

// TestSampleStates: the sample workspace shows the states and numbers
// recorded with it.
func TestSampleStates(t *testing.T) {
	client.SetLanguage("en", false)
	m := New(false)
	defer m.Close()
	w, err := m.Workspace(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	got := sampleStates(w)
	const file = "testdata/states.txt"
	if *updateStates {
		if err := os.WriteFile(file, got, 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, want) {
		t.Errorf("the sample's states changed:\n%s", lineDiff(string(want), string(got)))
	}
}

// lineDiff is a line diff of want and got (- want, + got), with the
// numbers of got's lines, enough to see which field moved.
func lineDiff(want, got string) string {
	a, b := strings.Split(want, "\n"), strings.Split(got, "\n")
	// lcs[i][j]: the longest common subsequence of a[i:] and b[j:]
	lcs := make([][]int, len(a)+1)
	for i := range lcs {
		lcs[i] = make([]int, len(b)+1)
	}
	for i := len(a) - 1; i >= 0; i-- {
		for j := len(b) - 1; j >= 0; j-- {
			if a[i] == b[j] {
				lcs[i][j] = lcs[i+1][j+1] + 1
			} else {
				lcs[i][j] = max(lcs[i+1][j], lcs[i][j+1])
			}
		}
	}
	var out []string
	i, j := 0, 0
	for (i < len(a) || j < len(b)) && len(out) < 120 {
		switch {
		case i < len(a) && j < len(b) && a[i] == b[j]:
			i, j = i+1, j+1
		case j < len(b) && (i == len(a) || lcs[i][j+1] >= lcs[i+1][j]):
			out = append(out, fmt.Sprintf("%4d + %s", j+1, b[j]))
			j++
		default:
			out = append(out, fmt.Sprintf("%4d - %s", j+1, a[i]))
			i++
		}
	}
	return strings.Join(out, "\n")
}
