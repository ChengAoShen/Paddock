package agentd

import (
	"testing"
	"time"

	"paddock/internal/acp"
)

// A background task running keeps the session working (the goal waits, a
// member is not taken as idle); its end, by itself, tells the agent once
// it is idle. A session that is not ready takes no note (nothing panics).
func TestBackgroundTaskKeepsWorking(t *testing.T) {
	old := wakeAfter
	wakeAfter = time.Millisecond
	t.Cleanup(func() { wakeAfter = old })
	s := &Session{stopped: true}
	s.noteTask(acp.UpdateAsyncTaskSpawned, &acp.AsyncTask{ID: "k1", Name: "CI", ToolCallID: "tc"})
	if !s.tasksRunningLocked() {
		t.Fatal("a running task does not count")
	}
	if n := s.Meta().Background; n != 1 {
		t.Fatalf("Meta.Background = %d, want 1", n)
	}
	s.noteTask(acp.UpdateAsyncTaskState, &acp.AsyncTask{ID: "k1", State: acp.TaskCompleted, Summary: "all green"})
	if s.tasksRunningLocked() {
		t.Fatal("an ended task still counts")
	}
	if n := s.Meta().Background; n != 0 {
		t.Fatalf("Meta.Background = %d after it ended", n)
	}
	time.Sleep(20 * time.Millisecond)
	if len(s.queue) != 0 {
		t.Fatalf("a stopped session took a note: %+v", s.queue)
	}
}
