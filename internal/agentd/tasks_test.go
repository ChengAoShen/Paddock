package agentd

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"paddock/internal/acp"
	"paddock/internal/acp/acptest"
)

// The agent's background tasks are listed by GET .../tasks as its async
// task updates tell them; POST .../tasks/{tid}/stop asks the agent to stop
// one (_session/async_task/stop), refused for a task it cannot stop and
// not found for one it never told; POST .../goal goes to its goal request.
func TestBackgroundTasksAndGoalRoutes(t *testing.T) {
	m := newManager(t)
	srv := httptest.NewServer(m.Handler())
	defer srv.Close()
	r := &Remote{Base: srv.URL, HTTP: srv.Client()}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	meta, err := r.Create(ctx, CreateRequest{Agent: "fake", Dir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	ch, err := r.Events(ctx, meta.ID, 0)
	if err != nil {
		t.Fatal(err)
	}
	if err := r.Prompt(ctx, meta.ID, PromptRequest{Text: "bg"}); err != nil {
		t.Fatal(err)
	}
	until(t, r, ch, "", isKind(EventTurnEnd))
	var list []BackgroundTask
	if err := r.do(ctx, "GET", "/v1/sessions/"+meta.ID+"/tasks", nil, &list); err != nil {
		t.Fatal(err)
	}
	if len(list) != 2 {
		t.Fatalf("tasks = %+v", list)
	}
	t1, t2 := list[0], list[1]
	if t1.ID != "t1" || t1.Title != "Start the dev server" || t1.Command != "npm run dev" || t1.Type != "shell" || t1.Status != TaskRunning ||
		t1.Output != "ready on :5173" || t1.ToolCall != "tc1" || !t1.CanStop || t1.Started.IsZero() || !t1.Ended.IsZero() {
		t.Errorf("t1 = %+v", t1)
	}
	if t2.ID != "t2" || t2.Title != "Watch the logs" || t2.CanStop || t2.Status != TaskRunning {
		t.Errorf("t2 = %+v", t2)
	}

	if err := r.do(ctx, "POST", "/v1/sessions/"+meta.ID+"/tasks/t1/stop", struct{}{}, nil); err != nil {
		t.Fatal(err)
	}
	var end acp.AsyncTask
	until(t, r, ch, "", func(e Event) bool {
		var n acp.SessionNotification
		_ = json.Unmarshal(e.Data, &n)
		if n.Update.Kind == acp.UpdateAsyncTaskState {
			end = *n.Update.Task
			return true
		}
		return false
	})
	// The request the agent got, exactly (the fake says it as the summary).
	if want := `{"sessionId":"` + meta.ACPSession + `","asyncTaskId":"t1"}`; meta.ACPSession != "" && end.Summary != want {
		t.Errorf("stop request = %s, want %s", end.Summary, want)
	}
	if !strings.Contains(end.Summary, `"asyncTaskId":"t1"`) {
		t.Errorf("stop request = %s", end.Summary)
	}
	_ = r.do(ctx, "GET", "/v1/sessions/"+meta.ID+"/tasks", nil, &list)
	if list[0].Status != TaskStopped || list[0].Ended.IsZero() || list[0].Summary == "" {
		t.Errorf("t1 after stop = %+v", list[0])
	}
	// Stopping it again is nothing; t2 cannot be; t9 was never told.
	if err := r.do(ctx, "POST", "/v1/sessions/"+meta.ID+"/tasks/t1/stop", struct{}{}, nil); err != nil {
		t.Errorf("an ended task: %v", err)
	}
	if err := r.do(ctx, "POST", "/v1/sessions/"+meta.ID+"/tasks/t2/stop", struct{}{}, nil); err == nil || !strings.Contains(err.Error(), "cannot stop") {
		t.Errorf("a task that cannot be stopped: %v", err)
	}
	res, err := srv.Client().Post(srv.URL+"/v1/sessions/"+meta.ID+"/tasks/t9/stop", "application/json", strings.NewReader("{}"))
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusNotFound {
		t.Errorf("an unknown task: %d", res.StatusCode)
	}

	// The goal goes to the agent at once.
	if err := r.do(ctx, "POST", "/v1/sessions/"+meta.ID+"/goal", GoalRequest{Action: "set", Objective: "ship it"}, nil); err != nil {
		t.Fatal(err)
	}
	if err := r.do(ctx, "POST", "/v1/sessions/"+meta.ID+"/goal", GoalRequest{Action: "pause"}, nil); err != nil {
		t.Fatal(err)
	}
	var said []string
	until(t, r, ch, "", func(e Event) bool {
		var n acp.SessionNotification
		_ = json.Unmarshal(e.Data, &n)
		if n.Update.Kind == acp.UpdateAgentMessage && n.Update.Content != nil {
			said = append(said, n.Update.Content.Text)
		}
		return len(said) == 2
	})
	if strings.Join(said, ",") != "goal: set ship it,goal: pause" {
		t.Errorf("goal requests = %q", said)
	}
	for bad, why := range map[string]string{`{"action":"explode"}`: "unknown goal action", `{"action":"set"}`: "needs an objective"} {
		res, err := srv.Client().Post(srv.URL+"/v1/sessions/"+meta.ID+"/goal", "application/json", strings.NewReader(bad))
		if err != nil {
			t.Fatal(err)
		}
		b, _ := io.ReadAll(res.Body)
		res.Body.Close()
		if res.StatusCode != http.StatusBadRequest || !strings.Contains(string(b), why) {
			t.Errorf("goal %s: %d %s", bad, res.StatusCode, b)
		}
	}

	// A stopped session has none running.
	if err := r.Stop(ctx, meta.ID); err != nil {
		t.Fatal(err)
	}
	list = nil
	if err := r.do(ctx, "GET", "/v1/sessions/"+meta.ID+"/tasks", nil, &list); err != nil || list == nil || len(list) != 0 {
		t.Errorf("a stopped session's tasks = %+v, %v", list, err)
	}
	if err := r.do(ctx, "POST", "/v1/sessions/"+meta.ID+"/tasks/t1/stop", struct{}{}, nil); err == nil {
		t.Error("stopped a task of a stopped session")
	}
}

// A goal answers at once (F7): an agent that answers its goal request only
// when the goal's turn ends (the Claude adapter) is answered as having
// taken it after acceptWait, not minutes later; one without the request is
// told 501 "does not support goals" at once.
func TestGoalAnswersAtOnce(t *testing.T) {
	defer func(d time.Duration) { acceptWait = d }(acceptWait)
	acceptWait = 300 * time.Millisecond
	for _, c := range []struct {
		env  map[string]string
		code int
	}{{nil, http.StatusOK}, {map[string]string{acptest.NoGoalEnv: "1"}, http.StatusNotImplemented}} {
		m := fakeWith(t, c.env)
		srv := httptest.NewServer(m.Handler())
		meta, err := m.Create(context.Background(), CreateRequest{Agent: "fake", Dir: t.TempDir()})
		if err != nil {
			t.Fatal(err)
		}
		waitStatus(t, m, meta.ID, StatusIdle)
		start := time.Now()
		res, err := srv.Client().Post(srv.URL+"/v1/sessions/"+meta.ID+"/goal", "application/json", strings.NewReader(`{"action":"set","objective":"hold on"}`))
		if err != nil {
			t.Fatal(err)
		}
		b, _ := io.ReadAll(res.Body)
		res.Body.Close()
		if took := time.Since(start); took > 5*time.Second {
			t.Errorf("goal answered after %v", took)
		}
		if res.StatusCode != c.code || (c.code == http.StatusNotImplemented && !strings.Contains(string(b), "Fake does not support goals")) {
			t.Errorf("goal: %d %s, want %d", res.StatusCode, b, c.code)
		}
		srv.Close()
	}
}
