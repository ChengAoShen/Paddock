package sample

import (
	"context"
	"testing"
	"time"

	"paddock/app/client"
)

// The mock's side thread answers after a moment, continues with a second
// question, leaves the session's conversation alone; Continue forks the
// session with the side conversation in it, Clear ends it.
func TestMockSide(t *testing.T) {
	m := New(false)
	defer m.Close()
	m.delay = 50 * time.Millisecond
	ctx := context.Background()
	before, _ := m.Session(ctx, "a-lead")
	if st, err := m.Side(ctx, "a-lead"); err != nil || st != nil {
		t.Fatalf("a side thread before a question: %+v %v", st, err)
	}
	sid, err := m.AskSide(ctx, "a-lead", client.PromptInput{Text: "how far along is it?"})
	if err != nil || sid == "" {
		t.Fatal(sid, err)
	}
	st, _ := m.Side(ctx, "a-lead")
	if st == nil || !st.Busy || len(st.Items) != 1 || st.Items[0].Kind != "user" {
		t.Fatalf("asked: %+v", st)
	}
	answered := func(n int) *client.SideThread {
		t.Helper()
		deadline := time.Now().Add(3 * time.Second)
		for time.Now().Before(deadline) {
			st, _ := m.Side(ctx, "a-lead")
			agents := 0
			for _, it := range st.Items {
				if it.Kind == "agent" {
					agents++
				}
			}
			if !st.Busy && agents == n {
				return st
			}
			time.Sleep(10 * time.Millisecond)
		}
		t.Fatalf("no answer %d", n)
		return nil
	}
	st = answered(1)
	if st.Items[1].Kind != "tool" || st.Items[1].Tool.Kind != "read" || st.Items[2].Text == "" {
		t.Errorf("the answer %+v", st.Items)
	}
	if _, err := m.AskSide(ctx, "a-lead", client.PromptInput{Text: "and now?"}); err != nil {
		t.Fatal(err)
	}
	st = answered(2)
	if st.SessionID != sid || st.Questions != 2 {
		t.Errorf("the second question started another thread: %+v", st)
	}
	after, _ := m.Session(ctx, "a-lead")
	if len(after.Items) != len(before.Items) || after.Agent.Turns != before.Agent.Turns {
		t.Errorf("the main conversation changed: %d → %d items", len(before.Items), len(after.Items))
	}

	fork, err := m.ContinueSide(ctx, "a-lead")
	if err != nil {
		t.Fatal(err)
	}
	fd, err := m.Session(ctx, fork)
	if err != nil {
		t.Fatal(err)
	}
	has := false
	for _, it := range fd.Items {
		has = has || it.Text == "and now?"
	}
	if !has || fd.Agent.ParentID != "a-lead" {
		t.Errorf("the fork %+v", fd.Agent)
	}
	if st, _ := m.Side(ctx, "a-lead"); st != nil {
		t.Error("the side thread stays after Continue")
	}
	if _, err := m.AskSide(ctx, "a-lead", client.PromptInput{Text: "again"}); err != nil {
		t.Fatal(err)
	}
	if err := m.EndSide(ctx, "a-lead"); err != nil {
		t.Fatal(err)
	}
	if st, _ := m.Side(ctx, "a-lead"); st != nil {
		t.Error("cleared, still there")
	}
}
