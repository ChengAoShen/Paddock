package convfold

import "testing"

// A sub-agent sent to the background: its call returns "Async agent
// launched" at once, the card keeps running, and the task's end finishes
// it with the summary instead of adding a line to the conversation.
func TestFoldBackgroundSubagent(t *testing.T) {
	f := newFolder()
	cc := map[string]any{"claudeCode": map[string]any{"toolName": "Agent"}}
	f.update(map[string]any{"sessionUpdate": "tool_call", "toolCallId": "a1", "title": "Agent", "status": "in_progress",
		"rawInput": map[string]any{"subagent_type": "general-purpose", "description": "Investigate sync", "prompt": "go", "run_in_background": true}, "_meta": cc})
	f.update(map[string]any{"sessionUpdate": "tool_call_update", "toolCallId": "a1", "status": "completed",
		"content": textOut("Async agent launched successfully. agentId: x"), "_meta": cc})
	if s := subOf(t, f, 0); s.Status != StatusRunning || s.Final != "" || !s.Background {
		t.Fatalf("after launch: %+v", s)
	}
	f.update(map[string]any{"sessionUpdate": "async_task_spawned", "asyncTaskId": "k1", "name": "Investigate sync", "taskType": "agent", "toolCallId": "a1"})
	f.update(map[string]any{"sessionUpdate": "async_task_state_update", "asyncTaskId": "k1", "state": "completed", "summary": "Found the cache bug"})
	s := subOf(t, f, 0)
	if s.Status != StatusDone || s.Final != "Found the cache bug" {
		t.Fatalf("after the task ended: %+v", s)
	}
	if len(f.c.items) != 1 {
		t.Fatalf("the task's end added items: %d", len(f.c.items))
	}
}
