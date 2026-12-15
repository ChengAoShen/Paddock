package sample

import (
	"context"
	"strings"
	"testing"
	"time"

	"paddock/app/client"
)

func TestSuggestAndPreview(t *testing.T) {
	m := New(false)
	ctx := context.Background()
	lines, err := m.SuggestSplit(ctx, "a-lead", client.SplitSelection{})
	if err != nil || len(lines) != 4 {
		t.Fatalf("suggest: %d %v", len(lines), err)
	}
	if lines[0].Agent != "antigravity" || lines[1].Agent != "codex" {
		t.Errorf("recommendations: %s, %s", lines[0].Agent, lines[1].Agent)
	}
	for _, l := range lines {
		if l.Name == "" || l.Goal == "" || l.Pack != nil {
			t.Errorf("suggested line %+v", l)
		}
	}
	pv, err := m.PreviewSplit(ctx, "a-lead", lines)
	if err != nil {
		t.Fatal(err)
	}
	for _, l := range pv {
		if l.Pack == nil || l.Pack.Goal != l.Goal || l.Pack.Tokens == 0 {
			t.Fatalf("pack of %s: %+v", l.Name, l.Pack)
		}
	}
	if len(pv[1].Pack.Excerpts) == 0 || len(pv[1].Pack.Decisions) == 0 {
		t.Errorf("backend pack has no excerpts or decisions: %+v", pv[1].Pack)
	}
	// A selection makes one line.
	one, _ := m.SuggestSplit(ctx, "a-lead", client.SplitSelection{Text: "Measure the perf of the challenge store"})
	if len(one) != 1 || one[0].Agent != "claude" {
		t.Errorf("selection: %+v", one)
	}
}

func TestSplitRunsAndRejoins(t *testing.T) {
	m := New(false)
	m.delay = time.Millisecond
	ctx := context.Background()
	st, _ := m.SplitState(ctx, "a-lead")
	if st.Hint == nil || len(st.Outs) != 0 {
		t.Fatalf("before: %+v", st)
	}
	lines, _ := m.SuggestSplit(ctx, "a-lead", client.SplitSelection{})
	lines, _ = m.PreviewSplit(ctx, "a-lead", lines[:2])
	lines[0].Pack.Excerpts = lines[0].Pack.Excerpts[:0] // edited away
	lines[0].Goal = "Only the button"
	ids, err := m.SplitLines(ctx, "a-lead", client.SplitRequest{Lines: lines, Parent: "lead"})
	if err != nil || len(ids) != 2 {
		t.Fatalf("split: %v %v", ids, err)
	}
	a := agentOf(t, m, ids[0])
	if a.ParentID != "a-lead" || a.SplitAt == "" || a.Name != "Sign-in UI" || a.TaskDesc != "Only the button" || a.DelegatedBy != "a-lead" {
		t.Fatalf("line agent: %+v", a)
	}
	d, _ := m.Session(ctx, ids[0])
	if !strings.Contains(d.Items[1].Text, "Goal: Only the button") {
		t.Errorf("context pack: %q", d.Items[1].Text)
	}
	deadline := time.Now().Add(2 * time.Second)
	for {
		st, _ = m.SplitState(ctx, "a-lead")
		if len(st.Outs) == 2 && st.Outs[0].Result != nil && st.Outs[1].Result != nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("lines did not finish: %+v", st.Outs)
		}
		time.Sleep(5 * time.Millisecond)
	}
	if st.Mode != "lead" || st.Hint != nil || st.Outs[0].Status != client.StatusDone || st.Outs[0].Progress != 1 {
		t.Errorf("after: %+v", st)
	}
	if _, err := m.Rejoin(ctx, "a-lead", client.RejoinInput{Lines: ids}); err == nil {
		t.Error("rejoin with neither code nor digest should fail")
	}
	by, err := m.Rejoin(ctx, "a-lead", client.RejoinInput{Lines: ids[:1], Code: true, Digest: true})
	if err != nil || by != "a-lead" {
		t.Fatalf("rejoin: %q %v", by, err)
	}
	st, _ = m.SplitState(ctx, "a-lead")
	if !st.Outs[0].Rejoined || st.Outs[1].Rejoined {
		t.Errorf("rejoined flags: %+v", st.Outs)
	}
	if _, err := m.Rejoin(ctx, "a-lead", client.RejoinInput{Lines: []string{"a-flaky"}, Digest: true}); err == nil {
		t.Error("rejoining a line of another conversation should fail")
	}
}

func TestSplitValidationAndHint(t *testing.T) {
	m := New(false)
	ctx := context.Background()
	for _, req := range []client.SplitRequest{{}, {Lines: []client.SplitLine{{Name: "", Goal: "x", Agent: "codex"}}},
		{Lines: []client.SplitLine{{Name: "a", Goal: "x", Agent: "codex"}, {Name: "a", Goal: "y", Agent: "codex"}}}} {
		if _, err := m.SplitLines(ctx, "a-lead", req); err == nil {
			t.Errorf("split %+v should fail", req)
		}
	}
	_ = m.DismissSplitHint(ctx, "a-lead")
	if st, _ := m.SplitState(ctx, "a-lead"); st.Hint != nil {
		t.Error("dismissed hint still shows")
	}
	// The sample's pricing split marks its edges and reports a result.
	st, _ := m.SplitState(ctx, "a-pv-claude")
	if len(st.Outs) != 2 || st.Outs[0].Result == nil || agentOf(t, m, "a-pv-agy").SplitAt == "" {
		t.Errorf("seeded split: %+v", st)
	}
}
