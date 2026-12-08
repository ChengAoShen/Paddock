package client

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

// A team's advisor reads as an agent of the team with the advisor's role,
// under the lead, and the task carries its switches and counts.
func TestAdvisorFromTeam(t *testing.T) {
	var ts TeamStatus
	err := json.Unmarshal([]byte(`{"id":"t1","name":"Add","template":"executor_advisor","lead":"s1","state":"idle",
		"members":[{"id":"s1","agent":"codex","role":"lead","name":"lead"},{"id":"s2","agent":"claude","role":"advisor","name":"Advisor","parent":"s1","title":"Advisor","model":"claude-opus-5-5"}],
		"advisor":{"session":"s2","agent":"claude","model":"claude-opus-5-5","status":"idle","review_plan":false,"review_done":true,"cap":5,"rounds":2,"consults":3}}`), &ts)
	if err != nil {
		t.Fatal(err)
	}
	w := &Workspace{}
	(&Live{}).applyTeams(w, teamLayer{teams: []TeamStatus{ts}}, nil, nil)
	if len(w.Tasks) != 1 || w.Tasks[0].Template != TemplateAdvised {
		t.Fatalf("tasks %+v", w.Tasks)
	}
	a := w.Tasks[0].Advisor
	if a == nil || a.Session != "s2" || a.Program != "claude" || a.Model != "claude-opus-5-5" || !a.ReviewDone || a.ReviewPlan || a.Cap != 5 || a.Rounds != 2 || a.Consults != 3 {
		t.Fatalf("advisor %+v", a)
	}
	if adv := w.Agents[1]; adv.Role != RoleAdvisor || adv.ParentID != "s1" || adv.Activity != "" {
		t.Fatalf("advisor agent %+v", adv)
	}
}

// The live source sends the advisor with a new team, and adds, changes,
// removes and asks it on the Hub's team API.
func TestLiveAdvisorAPI(t *testing.T) {
	var mu sync.Mutex
	var got []string
	bodies := map[string]map[string]any{}
	mux := http.NewServeMux()
	record := func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		var m map[string]any
		_ = json.Unmarshal(b, &m)
		mu.Lock()
		got = append(got, r.Method+" "+r.URL.Path)
		bodies[r.Method+" "+r.URL.Path] = m
		mu.Unlock()
		if r.URL.Path == "/v1/teams" {
			io.WriteString(w, `{"id":"t1","lead":"s1","created":"2026-12-08T10:00:00Z","updated":"2026-12-08T10:00:00Z"}`)
			return
		}
		io.WriteString(w, `{"ok":true}`)
	}
	mux.HandleFunc("POST /v1/teams", record)
	mux.HandleFunc("/v1/teams/t1/advisor", record)
	mux.HandleFunc("POST /v1/teams/t1/advisor/ask", record)
	srv := httptest.NewServer(mux)
	defer srv.Close()
	l := NewLive(LiveOptions{Gateway: srv.URL, Agentd: srv.URL})
	defer l.Close()
	ctx := context.Background()

	if _, err := l.CreateTask(ctx, NewTask{Title: "Add", Prompt: "Write add.go", ProjectPath: "/src/x", Template: TemplateAdvised,
		Members: []Member{{Program: "codex", Model: "gpt-6-luna"}}, Advisor: &AdvisorSpec{Program: "claude", Model: "claude-opus-5-5", ReviewDone: true}}); err != nil {
		t.Fatal(err)
	}
	c := bodies["POST /v1/teams"]
	adv, _ := c["advisor"].(map[string]any)
	if c["template"] != "executor_advisor" || adv["agent"] != "claude" || adv["model"] != "claude-opus-5-5" || adv["review_done"] != true || adv["review_plan"] != false {
		t.Fatalf("create %v", c)
	}
	// The template alone gets an advisor with the defaults.
	if _, err := l.CreateTask(ctx, NewTask{Prompt: "x", ProjectPath: "/src/x", Template: TemplateAdvised, Members: []Member{{Program: "codex"}}}); err != nil {
		t.Fatal(err)
	}
	if adv, _ := bodies["POST /v1/teams"]["advisor"].(map[string]any); adv["review_done"] != true {
		t.Fatalf("default advisor %v", bodies["POST /v1/teams"])
	}

	if err := l.AddAdvisor(ctx, "t1", AdvisorSpec{Program: "claude", ReviewPlan: true}); err != nil {
		t.Fatal(err)
	}
	if err := l.SetAdvisor(ctx, "t1", AdvisorSpec{ReviewDone: false, Cap: 3}); err != nil {
		t.Fatal(err)
	}
	if err := l.AskAdvisor(ctx, "t1", "s1", "Is this right?"); err != nil {
		t.Fatal(err)
	}
	if err := l.AskAdvisor(ctx, "t1", "s1", " "); err == nil {
		t.Fatal("asked nothing")
	}
	if err := l.RemoveAdvisor(ctx, "t1"); err != nil {
		t.Fatal(err)
	}
	want := "POST /v1/teams,POST /v1/teams,POST /v1/teams/t1/advisor,PATCH /v1/teams/t1/advisor,POST /v1/teams/t1/advisor/ask,DELETE /v1/teams/t1/advisor"
	if s := strings.Join(got, ","); s != want {
		t.Fatalf("calls %s", s)
	}
	if b := bodies["PATCH /v1/teams/t1/advisor"]; b["review_done"] != false || b["cap"] != float64(3) {
		t.Fatalf("patch %v", b)
	}
	if b := bodies["POST /v1/teams/t1/advisor/ask"]; b["question"] != "Is this right?" || b["session"] != "s1" {
		t.Fatalf("ask %v", b)
	}
}

// The advisor's notices fold into notes; a consult result reads as the
// advisor's model and answer.
func TestAdvisorFold(t *testing.T) {
	c := newConversation()
	c.apply(AgentdEvent{Seq: 1, Kind: "notice", Time: time.Now(), Data: json.RawMessage(
		`{"message":"The advisor asked for changes","advisor":{"kind":"held","model":"claude-opus-5-5","answer":"Retry only on 5xx.","verdict":"revise"}}`)}, nil)
	items := c.window()
	if len(items) != 1 || items[0].Note == nil {
		t.Fatalf("items %+v", items)
	}
	if n := items[0].Note; n.Kind != NoteAdvisorHeld || n.Severity != "warning" || n.Detail != "Retry only on 5xx." || n.Agent != "claude-opus-5-5" {
		t.Fatalf("note %+v", n)
	}
	if m, a := ConsultAnswer("Advisor (gpt-6.2-sol):\n\nUse a table test."); m != "gpt-6.2-sol" || a != "Use a table test." {
		t.Fatalf("consult %q %q", m, a)
	}
	if m, _ := ConsultAnswer("Your team has no advisor."); m != "" {
		t.Fatal("not an answer")
	}
}

// The sample has a team with an advisor, a consultation and a held
// report in its executor's conversation; its advisor can be asked,
// changed, removed and added again; a new team of the template has one.
func TestMockAdvisor(t *testing.T) {
	m := NewMock(false)
	m.SetTurnTime(10 * time.Millisecond)
	defer m.Close()
	ctx := context.Background()
	w, _ := m.Workspace(ctx)
	var task *Task
	for i := range w.Tasks {
		if w.Tasks[i].Advisor != nil {
			task = &w.Tasks[i]
		}
	}
	if task == nil || task.Template != TemplateAdvised || task.Advisor.Program != "claude" {
		t.Fatalf("no team with an advisor: %+v", task)
	}
	d, err := m.Session(ctx, task.Lead)
	if err != nil {
		t.Fatal(err)
	}
	consults, held := 0, 0
	for _, it := range d.Items {
		if it.Tool != nil && strings.HasSuffix(it.Tool.Title, "consult") {
			if model, _ := ConsultAnswer(it.Tool.Output); model == "claude-opus-5-5" {
				consults++
			}
		}
		if it.Note != nil && it.Note.Kind == NoteAdvisorHeld {
			held++
		}
	}
	if consults != 1 || held != 1 {
		t.Fatalf("consults %d held %d", consults, held)
	}
	if err := m.AskAdvisor(ctx, task.ID, task.Lead, "Anything else?"); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(5 * time.Second)
	for {
		d, _ = m.Session(ctx, task.Lead)
		if n := d.Items[len(d.Items)-1].Note; n != nil && n.Kind == NoteAdvisorAnswer && n.Title == "Anything else?" {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("no answer")
		}
		time.Sleep(20 * time.Millisecond)
	}
	if err := m.SetAdvisor(ctx, task.ID, AdvisorSpec{ReviewPlan: true, Cap: 2}); err != nil {
		t.Fatal(err)
	}
	if err := m.RemoveAdvisor(ctx, task.ID); err != nil {
		t.Fatal(err)
	}
	w, _ = m.Workspace(ctx)
	for _, a := range w.Agents {
		if a.Role == RoleAdvisor && a.TaskID == task.ID {
			t.Fatal("removed advisor still there")
		}
	}
	if err := m.AddAdvisor(ctx, task.ID, AdvisorSpec{Program: "codex", ReviewDone: true}); err != nil {
		t.Fatal(err)
	}
	nt, err := m.CreateTask(ctx, NewTask{Title: "Add", Prompt: "Write add.go", ProjectPath: "web", Template: TemplateAdvised, Members: []Member{{Program: "codex", Model: "gpt-6-luna"}}})
	if err != nil {
		t.Fatal(err)
	}
	w, _ = m.Workspace(ctx)
	for _, x := range w.Tasks {
		if x.ID == nt.ID && (x.Advisor == nil || !x.Advisor.ReviewDone || x.Advisor.Model != "claude-opus-5-5") {
			t.Fatalf("new team's advisor %+v", x.Advisor)
		}
	}
}
