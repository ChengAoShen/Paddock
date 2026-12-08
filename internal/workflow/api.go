package workflow

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"paddock/internal/agentd"
	"paddock/internal/team"
)

// Install opens the engine on agentd with the team layer and adds its
// routes to agentd's API (call before Manager.Handler).
func Install(m *agentd.Manager, h *team.Hub, opts Options) (*Engine, error) {
	if opts.Runtime == nil {
		opts.Runtime = NewHubRuntime(m, h)
	}
	if opts.Projects == nil {
		opts.Projects = func(id string) (string, error) {
			p, err := h.Store().Project(id)
			if err != nil {
				return "", err
			}
			if c, err := h.Store().Checkout(id, "local"); err == nil && c.Path != "" {
				return c.Path, nil
			}
			if p.Repo == "" {
				return "", fmt.Errorf("project %s has no checkout on this machine", id)
			}
			return p.Repo, nil
		}
	}
	var sink *AgentdSink
	if opts.Sink == nil {
		sink = &AgentdSink{M: m}
		opts.Sink = sink
	}
	e, err := Open(opts)
	if err != nil {
		return nil, err
	}
	if sink != nil {
		sink.Bind(e)
	}
	m.AddRoutes(e.Routes)
	return e, nil
}

// Routes registers the workflow API:
//
//	GET    /v1/workflows                      built-in and saved workflows
//	POST   /v1/workflows                      save a custom template (Definition)
//	GET    /v1/workflows/{id}                 one workflow
//	PUT    /v1/workflows/{id}                 replace a saved template
//	DELETE /v1/workflows/{id}                 delete a saved template
//	POST   /v1/workflows/{id}/start           start it (StartRequest; workflow = id)
//	POST   /v1/workflows/start                start (StartRequest)
//	GET    /v1/workflows/runs                 run history (?workflow=&schedule=&trigger=&status=&team=&project=&limit=)
//	GET    /v1/workflows/runs/{id}            one run with its steps
//	POST   /v1/workflows/runs/{id}/pause      {now?}
//	POST   /v1/workflows/runs/{id}/resume
//	POST   /v1/workflows/runs/{id}/stop
//	GET    /v1/workflows/approvals            pending limit items (the workflow_limit items of /v1/approvals)
//	POST   /v1/workflows/approvals/{id}/answer AnswerRequest (or answer them on /v1/approvals)
//	GET    /v1/workflows/board                badges per team for the board
//	GET    /v1/workflows/events?since=N       SSE of Event
//	GET    /v1/schedules · POST /v1/schedules
//	GET | PUT | DELETE /v1/schedules/{id}
//	POST   /v1/schedules/{id}/run · /pause · /resume
//	GET    /v1/triggers · POST /v1/triggers
//	GET | PUT | DELETE /v1/triggers/{id}
//	POST   /v1/triggers/{id}/fire · /pause · /resume
//	POST   /v1/hooks/{id}                     webhook (token: Authorization: Bearer, X-Paddock-Token or ?token=)
func (e *Engine) Routes(mux *http.ServeMux) {
	mux.HandleFunc("GET /v1/workflows", func(w http.ResponseWriter, r *http.Request) {
		list, err := e.Workflows()
		reply(w, list, err)
	})
	mux.HandleFunc("POST /v1/workflows", func(w http.ResponseWriter, r *http.Request) {
		var d Definition
		if !decode(w, r, &d) {
			return
		}
		d.ID = ""
		out, err := e.SaveWorkflow(d)
		reply(w, out, err)
	})
	mux.HandleFunc("GET /v1/workflows/{id}", func(w http.ResponseWriter, r *http.Request) {
		d, err := e.Workflow(r.PathValue("id"))
		reply(w, d, err)
	})
	mux.HandleFunc("PUT /v1/workflows/{id}", func(w http.ResponseWriter, r *http.Request) {
		var d Definition
		if !decode(w, r, &d) {
			return
		}
		d.ID = r.PathValue("id")
		out, err := e.SaveWorkflow(d)
		reply(w, out, err)
	})
	mux.HandleFunc("DELETE /v1/workflows/{id}", func(w http.ResponseWriter, r *http.Request) {
		reply(w, okMap, e.DeleteWorkflow(r.PathValue("id")))
	})
	start := func(w http.ResponseWriter, r *http.Request, id string) {
		var req StartRequest
		if !decode(w, r, &req) {
			return
		}
		if id != "" {
			req.Workflow = id
		}
		req.Schedule, req.Trigger = "", ""
		run, err := e.Start(req)
		reply(w, run, err)
	}
	mux.HandleFunc("POST /v1/workflows/start", func(w http.ResponseWriter, r *http.Request) { start(w, r, "") })
	mux.HandleFunc("POST /v1/workflows/{id}/start", func(w http.ResponseWriter, r *http.Request) { start(w, r, r.PathValue("id")) })
	mux.HandleFunc("GET /v1/workflows/runs", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		n, _ := strconv.Atoi(q.Get("limit"))
		list, err := e.Runs(RunFilter{Workflow: q.Get("workflow"), Schedule: q.Get("schedule"), Trigger: q.Get("trigger"),
			Status: q.Get("status"), Team: q.Get("team"), Project: q.Get("project"), Limit: n})
		reply(w, list, err)
	})
	mux.HandleFunc("GET /v1/workflows/runs/{id}", func(w http.ResponseWriter, r *http.Request) {
		run, err := e.Run(r.PathValue("id"))
		reply(w, run, err)
	})
	mux.HandleFunc("POST /v1/workflows/runs/{id}/pause", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Now bool `json:"now"`
		}
		_ = json.NewDecoder(io.LimitReader(r.Body, 1<<16)).Decode(&req)
		run, err := e.Pause(r.PathValue("id"), req.Now)
		reply(w, run, err)
	})
	mux.HandleFunc("POST /v1/workflows/runs/{id}/resume", func(w http.ResponseWriter, r *http.Request) {
		run, err := e.Resume(r.PathValue("id"))
		reply(w, run, err)
	})
	mux.HandleFunc("POST /v1/workflows/runs/{id}/stop", func(w http.ResponseWriter, r *http.Request) {
		run, err := e.Stop(r.PathValue("id"))
		reply(w, run, err)
	})
	mux.HandleFunc("GET /v1/workflows/approvals", func(w http.ResponseWriter, r *http.Request) { reply(w, e.Approvals(), nil) })
	mux.HandleFunc("POST /v1/workflows/approvals/{id}/answer", func(w http.ResponseWriter, r *http.Request) {
		var req AnswerRequest
		if !decode(w, r, &req) {
			return
		}
		run, err := e.Answer(r.PathValue("id"), req)
		reply(w, run, err)
	})
	mux.HandleFunc("GET /v1/workflows/board", func(w http.ResponseWriter, r *http.Request) {
		b, err := e.Board()
		reply(w, b, err)
	})
	mux.HandleFunc("GET /v1/workflows/events", func(w http.ResponseWriter, r *http.Request) {
		since, _ := strconv.ParseInt(r.URL.Query().Get("since"), 10, 64)
		if v := r.Header.Get("Last-Event-ID"); v != "" {
			since, _ = strconv.ParseInt(v, 10, 64)
		}
		fl, _ := w.(http.Flusher)
		w.Header().Set("Content-Type", "text/event-stream")
		w.Header().Set("Cache-Control", "no-cache")
		w.WriteHeader(http.StatusOK)
		if fl != nil {
			fl.Flush()
		}
		for ev := range e.Events(r.Context(), since) {
			b, _ := json.Marshal(ev)
			if _, err := fmt.Fprintf(w, "id: %d\ndata: %s\n\n", ev.Seq, b); err != nil {
				return
			}
			if fl != nil {
				fl.Flush()
			}
		}
	})

	// schedules
	mux.HandleFunc("GET /v1/schedules", func(w http.ResponseWriter, r *http.Request) {
		list, err := e.Schedules()
		reply(w, list, err)
	})
	mux.HandleFunc("POST /v1/schedules", func(w http.ResponseWriter, r *http.Request) {
		var s Schedule
		if !decode(w, r, &s) {
			return
		}
		s.ID = ""
		out, err := e.SaveSchedule(s)
		reply(w, out, err)
	})
	mux.HandleFunc("GET /v1/schedules/{id}", func(w http.ResponseWriter, r *http.Request) {
		s, err := e.ScheduleByID(r.PathValue("id"))
		reply(w, s, err)
	})
	mux.HandleFunc("PUT /v1/schedules/{id}", func(w http.ResponseWriter, r *http.Request) {
		var s Schedule
		if !decode(w, r, &s) {
			return
		}
		s.ID = r.PathValue("id")
		if _, err := e.ScheduleByID(s.ID); err != nil {
			reply(w, nil, err)
			return
		}
		out, err := e.SaveSchedule(s)
		reply(w, out, err)
	})
	mux.HandleFunc("DELETE /v1/schedules/{id}", func(w http.ResponseWriter, r *http.Request) {
		reply(w, okMap, e.DeleteSchedule(r.PathValue("id")))
	})
	mux.HandleFunc("POST /v1/schedules/{id}/run", func(w http.ResponseWriter, r *http.Request) {
		run, err := e.RunSchedule(r.PathValue("id"))
		reply(w, run, err)
	})
	mux.HandleFunc("POST /v1/schedules/{id}/pause", func(w http.ResponseWriter, r *http.Request) {
		s, err := e.SetSchedulePaused(r.PathValue("id"), true)
		reply(w, s, err)
	})
	mux.HandleFunc("POST /v1/schedules/{id}/resume", func(w http.ResponseWriter, r *http.Request) {
		s, err := e.SetSchedulePaused(r.PathValue("id"), false)
		reply(w, s, err)
	})

	// triggers
	mux.HandleFunc("GET /v1/triggers", func(w http.ResponseWriter, r *http.Request) {
		list, err := e.Triggers()
		reply(w, list, err)
	})
	mux.HandleFunc("POST /v1/triggers", func(w http.ResponseWriter, r *http.Request) {
		var t Trigger
		if !decode(w, r, &t) {
			return
		}
		t.ID = ""
		out, err := e.SaveTrigger(t)
		reply(w, out, err)
	})
	mux.HandleFunc("GET /v1/triggers/{id}", func(w http.ResponseWriter, r *http.Request) {
		t, err := e.TriggerByID(r.PathValue("id"))
		reply(w, t, err)
	})
	mux.HandleFunc("PUT /v1/triggers/{id}", func(w http.ResponseWriter, r *http.Request) {
		var t Trigger
		if !decode(w, r, &t) {
			return
		}
		t.ID = r.PathValue("id")
		if _, err := e.TriggerByID(t.ID); err != nil {
			reply(w, nil, err)
			return
		}
		out, err := e.SaveTrigger(t)
		reply(w, out, err)
	})
	mux.HandleFunc("DELETE /v1/triggers/{id}", func(w http.ResponseWriter, r *http.Request) {
		reply(w, okMap, e.DeleteTrigger(r.PathValue("id")))
	})
	mux.HandleFunc("POST /v1/triggers/{id}/fire", func(w http.ResponseWriter, r *http.Request) {
		ev := map[string]any{}
		_ = json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&ev)
		if len(ev) == 0 {
			ev["kind"] = "manual"
		}
		run, err := e.FireTrigger(r.PathValue("id"), ev)
		reply(w, run, err)
	})
	mux.HandleFunc("POST /v1/triggers/{id}/pause", func(w http.ResponseWriter, r *http.Request) {
		t, err := e.SetTriggerPaused(r.PathValue("id"), true)
		reply(w, t, err)
	})
	mux.HandleFunc("POST /v1/triggers/{id}/resume", func(w http.ResponseWriter, r *http.Request) {
		t, err := e.SetTriggerPaused(r.PathValue("id"), false)
		reply(w, t, err)
	})
	mux.HandleFunc("POST /v1/hooks/{id}", func(w http.ResponseWriter, r *http.Request) {
		tok := r.Header.Get("X-Paddock-Token")
		if a := r.Header.Get("Authorization"); strings.HasPrefix(a, "Bearer ") {
			tok = strings.TrimPrefix(a, "Bearer ")
		}
		if q := r.URL.Query().Get("token"); q != "" {
			tok = q
		}
		body, _ := io.ReadAll(io.LimitReader(r.Body, 1<<20))
		ev := map[string]any{"kind": TriggerWebhook}
		var payload any
		if json.Unmarshal(body, &payload) == nil {
			ev["payload"] = payload
		} else if len(body) > 0 {
			ev["payload"] = string(body)
		}
		for _, h := range []string{"X-GitHub-Event", "X-GitHub-Delivery", "X-Gitlab-Event", "Content-Type", "User-Agent"} {
			if v := r.Header.Get(h); v != "" {
				ev[strings.ToLower(h)] = v
			}
		}
		run, err := e.Webhook(r.PathValue("id"), tok, ev)
		if errors.Is(err, errBadToken) {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusUnauthorized)
			_ = json.NewEncoder(w).Encode(map[string]string{"error": "bad token"})
			return
		}
		reply(w, run, err)
	})
}

var okMap = map[string]bool{"ok": true}

// BoardItem is what the board shows on a workflow's tree or card.
type BoardItem struct {
	Run       string     `json:"run"`
	Team      string     `json:"team,omitempty"`
	Kind      string     `json:"kind"`
	Badges    Badges     `json:"badges,omitempty"`
	Name      string     `json:"name"`
	Status    string     `json:"status"`
	Reason    string     `json:"reason,omitempty"`
	Iteration int        `json:"iteration"`
	Limit     int        `json:"limit,omitempty"`
	Cost      float64    `json:"cost"`
	Steps     []StepInfo `json:"steps"`
	Schedule  string     `json:"schedule,omitempty"`
	Trigger   string     `json:"trigger,omitempty"`
	Approval  string     `json:"approval,omitempty"`
	Asking    []Ask      `json:"asking,omitempty"` // approval items its agents wait on (Run.Asking)
}

// StepInfo is a step on the board (per-iteration status).
type StepInfo struct {
	N       int    `json:"n"`
	Kind    string `json:"kind"`
	Name    string `json:"name,omitempty"`
	Session string `json:"session,omitempty"`
	Status  string `json:"status"`
	Verdict string `json:"verdict,omitempty"`
}

// Board is the board's view: recent runs by team, and the schedule and
// trigger cards (next run times, last results).
type Board struct {
	Runs      []BoardItem `json:"runs"`
	Schedules []Schedule  `json:"schedules"`
	Triggers  []Trigger   `json:"triggers"`
	Approvals []Pending   `json:"approvals"`
	NextRun   *time.Time  `json:"next_run,omitempty"`
}

// Board collects the board's view.
func (e *Engine) Board() (Board, error) {
	runs, err := e.Runs(RunFilter{Limit: 200})
	if err != nil {
		return Board{}, err
	}
	b := Board{Runs: []BoardItem{}, Approvals: e.Approvals()}
	for _, r := range runs {
		it := BoardItem{Run: r.ID, Team: r.Team, Kind: r.Kind, Badges: r.Badges, Name: r.Name, Status: r.Status, Reason: r.Reason,
			Iteration: r.Iteration, Limit: r.Limits.MaxIterations, Cost: r.Cost, Schedule: r.Schedule, Trigger: r.Trigger, Approval: r.Approval, Asking: r.Asking, Steps: []StepInfo{}}
		for _, s := range r.Steps {
			it.Steps = append(it.Steps, StepInfo{N: s.N, Kind: s.Kind, Name: s.Name, Session: s.Session, Status: s.Status, Verdict: s.Verdict})
		}
		b.Runs = append(b.Runs, it)
	}
	if b.Schedules, err = e.Schedules(); err != nil {
		return b, err
	}
	for _, s := range b.Schedules {
		if !s.Paused && s.NextRun != nil && (b.NextRun == nil || s.NextRun.Before(*b.NextRun)) {
			t := *s.NextRun
			b.NextRun = &t
		}
	}
	ts, err := e.Triggers()
	for i := range ts {
		ts[i].State = nil
	}
	b.Triggers = ts
	return b, err
}

func reply(w http.ResponseWriter, v any, err error) {
	w.Header().Set("Content-Type", "application/json")
	if err != nil {
		code := http.StatusBadRequest
		switch {
		case errors.Is(err, ErrNotFound), strings.HasPrefix(err.Error(), "no pending"):
			code = http.StatusNotFound
		}
		w.WriteHeader(code)
		_ = json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
		return
	}
	_ = json.NewEncoder(w).Encode(v)
}

func decode(w http.ResponseWriter, r *http.Request, v any) bool {
	if err := json.NewDecoder(io.LimitReader(r.Body, 8<<20)).Decode(v); err != nil {
		reply(w, nil, err)
		return false
	}
	return true
}
