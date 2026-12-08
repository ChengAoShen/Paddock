package agentd

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"

	"paddock/internal/acp"
	"paddock/internal/store"
)

// approvalRoutes serves the queue, rules, guard and modes:
//
//	GET    /v1/approvals                     pending items (permission, mode, question, workflow_limit) with grouping fields
//	POST   /v1/approvals/{id}                answer one: AnswerRequest
//	POST   /v1/approvals/answer              answer many: BatchRequest -> BatchResult
//	GET    /v1/approvals/events              SSE feed: snapshot, approval, resolved, mode, rule, rule_deleted
//	GET    /v1/rules                         approval rules
//	POST   /v1/rules                         add a rule (store.Rule)
//	GET    /v1/rules/{id} · PUT · DELETE     one rule
//	GET    /v1/guard                         {config, checks}
//	PUT    /v1/guard                         replace the guard's configuration
//	POST   /v1/guard/check                   {tool_call, session?, dir?} -> {facts, danger}
//	POST   /v1/sessions/{id}/mode            switch the permission mode: ModeSetRequest -> Meta
//	POST   /v1/sessions/{id}/mode/request    ask the person for a mode (as request_mode does) -> ModeResult
//	POST   /v1/sessions/{id}/mode/revoke     end a temporary mode now -> Meta
func (m *Manager) approvalRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /v1/approvals", func(w http.ResponseWriter, r *http.Request) { reply(w, m.Approvals(), nil) })
	mux.HandleFunc("POST /v1/approvals/{id}", func(w http.ResponseWriter, r *http.Request) {
		var req AnswerRequest
		if !decode(w, r, &req) {
			return
		}
		reply(w, ok, m.AnswerWith(r.Context(), r.PathValue("id"), req))
	})
	mux.HandleFunc("POST /v1/approvals/answer", func(w http.ResponseWriter, r *http.Request) {
		var req BatchRequest
		if !decode(w, r, &req) {
			return
		}
		res, err := m.AnswerBatch(r.Context(), req)
		reply(w, res, err)
	})
	mux.HandleFunc("GET /v1/approvals/events", func(w http.ResponseWriter, r *http.Request) {
		fl, _ := w.(http.Flusher)
		w.Header().Set("Content-Type", "text/event-stream")
		w.Header().Set("Cache-Control", "no-cache")
		w.WriteHeader(http.StatusOK)
		if fl != nil {
			fl.Flush()
		}
		for e := range m.ApprovalFeed(r.Context()) {
			b, _ := json.Marshal(e)
			if _, err := fmt.Fprintf(w, "event: %s\ndata: %s\n\n", e.Kind, b); err != nil {
				return
			}
			if fl != nil {
				fl.Flush()
			}
		}
	})
	mux.HandleFunc("GET /v1/rules", func(w http.ResponseWriter, r *http.Request) {
		rs, err := m.needRules()
		if err != nil {
			reply(w, nil, err)
			return
		}
		list, err := rs.Rules()
		reply(w, list, err)
	})
	mux.HandleFunc("POST /v1/rules", func(w http.ResponseWriter, r *http.Request) {
		x, ok := decodeRule(w, r)
		if !ok {
			return
		}
		x.ID = ""
		if x.Source == "" {
			x.Source = "manual"
		}
		saved, err := m.PutRule(x)
		reply(w, saved, err)
	})
	mux.HandleFunc("GET /v1/rules/{id}", func(w http.ResponseWriter, r *http.Request) {
		rs, err := m.needRules()
		if err != nil {
			reply(w, nil, err)
			return
		}
		x, err := rs.Rule(r.PathValue("id"))
		if errors.Is(err, store.ErrNotFound) {
			err = notFound(fmt.Errorf("no rule %s", r.PathValue("id")))
		}
		reply(w, x, err)
	})
	mux.HandleFunc("PUT /v1/rules/{id}", func(w http.ResponseWriter, r *http.Request) {
		rs, err := m.needRules()
		if err != nil {
			reply(w, nil, err)
			return
		}
		if _, err := rs.Rule(r.PathValue("id")); err != nil {
			reply(w, nil, notFound(fmt.Errorf("no rule %s", r.PathValue("id"))))
			return
		}
		x, ok := decodeRule(w, r)
		if !ok {
			return
		}
		x.ID = r.PathValue("id")
		saved, err := m.PutRule(x)
		reply(w, saved, err)
	})
	mux.HandleFunc("DELETE /v1/rules/{id}", func(w http.ResponseWriter, r *http.Request) {
		reply(w, ok, m.DeleteRule(r.PathValue("id")))
	})
	mux.HandleFunc("GET /v1/guard", func(w http.ResponseWriter, r *http.Request) {
		reply(w, map[string]any{"config": m.guard.Config(), "checks": GuardChecks}, nil)
	})
	mux.HandleFunc("PUT /v1/guard", func(w http.ResponseWriter, r *http.Request) {
		var c GuardConfig
		if !decode(w, r, &c) {
			return
		}
		reply(w, map[string]any{"config": c, "checks": GuardChecks}, m.guard.SetConfig(c))
	})
	mux.HandleFunc("POST /v1/guard/check", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			ToolCall acp.ToolCall `json:"tool_call"`
			Session  string       `json:"session,omitempty"`
			Dir      string       `json:"dir,omitempty"`
		}
		if !decode(w, r, &req) {
			return
		}
		meta := Meta{Dir: req.Dir}
		if req.Session != "" {
			var err error
			if meta, err = m.Session(req.Session); err != nil {
				reply(w, nil, err)
				return
			}
		}
		f := ExtractFacts(req.ToolCall, meta.Dir)
		hits := m.guard.Check(f, guardScope(meta))
		if hits == nil {
			hits = []GuardHit{}
		}
		reply(w, map[string]any{"facts": f, "danger": hits}, nil)
	})
	mux.HandleFunc("POST /v1/sessions/{id}/mode", func(w http.ResponseWriter, r *http.Request) {
		var req ModeSetRequest
		if !decode(w, r, &req) {
			return
		}
		meta, err := m.SetMode(r.Context(), r.PathValue("id"), req)
		reply(w, meta, err)
	})
	mux.HandleFunc("POST /v1/sessions/{id}/mode/request", func(w http.ResponseWriter, r *http.Request) {
		var req ModeAskRequest
		if !decode(w, r, &req) {
			return
		}
		res, err := m.RequestMode(r.Context(), r.PathValue("id"), req)
		reply(w, res, err)
	})
	mux.HandleFunc("POST /v1/sessions/{id}/mode/revoke", func(w http.ResponseWriter, r *http.Request) {
		id := r.PathValue("id")
		if r.URL.Query().Get("cause") == "task_done" {
			m.EndTask(r.Context(), id)
			meta, err := m.Session(id)
			reply(w, meta, err)
			return
		}
		meta, err := m.RevokeMode(r.Context(), id)
		reply(w, meta, err)
	})
}

func (m *Manager) needRules() (RuleStore, error) {
	rs := m.ruleStore()
	if rs == nil {
		return nil, errors.New("approval rules live on the Hub (this agentd has no rule store)")
	}
	return rs, nil
}

// PutRule adds or replaces a rule after checking it.
func (m *Manager) PutRule(x store.Rule) (store.Rule, error) {
	rs, err := m.needRules()
	if err != nil {
		return x, err
	}
	x.Decision = strings.ToLower(strings.TrimSpace(x.Decision))
	switch x.Decision {
	case "", "allow":
		x.Decision = "allow"
	case "reject", "deny":
		x.Decision = "reject"
	default:
		return x, badRequest(fmt.Errorf("decision is allow or reject, not %q", x.Decision))
	}
	if x.Agent == "" && x.Project == "" && x.Device == "" && x.Session == "" && x.Team == "" && x.Task == "" &&
		x.Tool == "" && x.Kind == "" && x.Command == "" && x.Dir == "" && x.URL == "" {
		return x, badRequest(errors.New("a rule must say something (agent, project, device, session, team, task, tool, kind, command, dir or url)"))
	}
	saved, err := rs.PutRule(x)
	if err == nil {
		m.feed(FeedRule, "", saved)
	}
	return saved, err
}

// ruleFields are the names a rule body may carry.
const ruleFields = "decision, agent, project, device, session, team, task, tool, kind, command, dir, url, note"

// decodeRule reads a rule body and refuses a field a rule does not have: a
// misspelled selector (pattern, scope) must not be dropped, which would
// leave a wider rule than the body says.
func decodeRule(w http.ResponseWriter, r *http.Request) (store.Rule, bool) {
	var x store.Rule
	dec := json.NewDecoder(io.LimitReader(r.Body, 1<<20))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&x); err != nil {
		if f, found := strings.CutPrefix(err.Error(), "json: unknown field "); found {
			err = fmt.Errorf("a rule has no field %s; its fields are: %s", f, ruleFields)
		}
		reply(w, nil, badRequest(err))
		return x, false
	}
	return x, true
}

// DeleteRule removes a rule.
func (m *Manager) DeleteRule(id string) error {
	rs, err := m.needRules()
	if err != nil {
		return err
	}
	if err := rs.DeleteRule(id); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return notFound(fmt.Errorf("no rule %s", id))
		}
		return err
	}
	m.feed(FeedRuleDeleted, "", map[string]string{"id": id})
	return nil
}
