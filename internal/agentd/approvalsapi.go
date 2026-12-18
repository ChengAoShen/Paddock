package agentd

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
)

// routes serves the queue, rules, guard and modes:
//
//	GET    /v1/approvals                     the person's pending items (permission, mode, question, workflow_limit) with grouping fields
//	GET    /v1/approvals?all=1               the whole queue: every item, each with its assignee (person, or the agent handling it)
//	POST   /v1/approvals/{id}                answer one: AnswerRequest
//	POST   /v1/approvals/answer              answer many: BatchRequest -> BatchResult
//	GET    /v1/rules                         approval rules
//	POST   /v1/rules                         add a rule (Rule)
//	GET    /v1/rules/{id} · PUT · DELETE     one rule
//	GET    /v1/guard                         {config, checks}
//	PUT    /v1/guard                         replace the guard's configuration
//	POST   /v1/sessions/{id}/mode            switch the permission mode: ModeSetRequest -> Meta
//	POST   /v1/sessions/{id}/mode/request    ask the person for a mode (as request_mode does) -> ModeResult
//	POST   /v1/sessions/{id}/mode/revoke     end a temporary mode now -> Meta
func (svc *approvalSvc) routes(mux *http.ServeMux) {
	mux.HandleFunc("GET /v1/approvals", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("all") != "" {
			reply(w, svc.m.Queue(), nil)
			return
		}
		reply(w, svc.m.HumanApprovals(), nil)
	})
	mux.HandleFunc("POST /v1/approvals/{id}", func(w http.ResponseWriter, r *http.Request) {
		var req AnswerRequest
		if !decode(w, r, &req) {
			return
		}
		// The person may answer anything, an item an agent handles too
		// (they step in): AnswerPolicy.
		reply(w, ok, svc.AnswerWith(r.Context(), r.PathValue("id"), req))
	})
	mux.HandleFunc("POST /v1/approvals/answer", func(w http.ResponseWriter, r *http.Request) {
		var req BatchRequest
		if !decode(w, r, &req) {
			return
		}
		res, err := svc.AnswerBatch(r.Context(), req)
		reply(w, res, err)
	})
	mux.HandleFunc("GET /v1/rules", func(w http.ResponseWriter, r *http.Request) {
		rs, err := svc.needRules()
		if err != nil {
			reply(w, nil, err)
			return
		}
		list, err := rs.ApprovalRules()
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
		saved, err := svc.putApprovalRule(x)
		reply(w, saved, err)
	})
	mux.HandleFunc("GET /v1/rules/{id}", func(w http.ResponseWriter, r *http.Request) {
		rs, err := svc.needRules()
		if err != nil {
			reply(w, nil, err)
			return
		}
		x, err := rs.ApprovalRule(r.PathValue("id"))
		if errors.Is(err, ErrNotFound) {
			err = notFound(fmt.Errorf("no rule %s", r.PathValue("id")))
		}
		reply(w, x, err)
	})
	mux.HandleFunc("PUT /v1/rules/{id}", func(w http.ResponseWriter, r *http.Request) {
		rs, err := svc.needRules()
		if err != nil {
			reply(w, nil, err)
			return
		}
		if _, err := rs.ApprovalRule(r.PathValue("id")); err != nil {
			reply(w, nil, notFound(fmt.Errorf("no rule %s", r.PathValue("id"))))
			return
		}
		x, ok := decodeRule(w, r)
		if !ok {
			return
		}
		x.ID = r.PathValue("id")
		saved, err := svc.putApprovalRule(x)
		reply(w, saved, err)
	})
	mux.HandleFunc("DELETE /v1/rules/{id}", func(w http.ResponseWriter, r *http.Request) {
		reply(w, ok, svc.deleteApprovalRule(r.PathValue("id")))
	})
	mux.HandleFunc("GET /v1/guard", func(w http.ResponseWriter, r *http.Request) {
		reply(w, map[string]any{"config": svc.guard.Config(), "checks": GuardChecks}, nil)
	})
	mux.HandleFunc("PUT /v1/guard", func(w http.ResponseWriter, r *http.Request) {
		var c GuardConfig
		if !decode(w, r, &c) {
			return
		}
		reply(w, map[string]any{"config": c, "checks": GuardChecks}, svc.guard.SetConfig(c))
	})
	mux.HandleFunc("POST /v1/sessions/{id}/mode", func(w http.ResponseWriter, r *http.Request) {
		var req ModeSetRequest
		if !decode(w, r, &req) {
			return
		}
		meta, err := svc.m.SetMode(r.Context(), r.PathValue("id"), req)
		reply(w, meta, err)
	})
	mux.HandleFunc("POST /v1/sessions/{id}/mode/request", func(w http.ResponseWriter, r *http.Request) {
		var req ModeAskRequest
		if !decode(w, r, &req) {
			return
		}
		res, err := svc.m.RequestMode(r.Context(), r.PathValue("id"), req)
		reply(w, res, err)
	})
	mux.HandleFunc("POST /v1/sessions/{id}/mode/revoke", func(w http.ResponseWriter, r *http.Request) {
		id := r.PathValue("id")
		if r.URL.Query().Get("cause") == "task_done" {
			svc.m.EndTask(r.Context(), id)
			meta, err := svc.m.Session(id)
			reply(w, meta, err)
			return
		}
		meta, err := svc.m.RevokeMode(r.Context(), id)
		reply(w, meta, err)
	})
}

func (svc *approvalSvc) needRules() (ApprovalRuleStore, error) {
	rs := svc.ruleStore()
	if rs == nil {
		return nil, errors.New("approval rules live on the Hub (this agentd has no rule store)")
	}
	return rs, nil
}

func (svc *approvalSvc) putApprovalRule(x ApprovalRule) (ApprovalRule, error) {
	rs, err := svc.needRules()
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
	saved, err := rs.PutApprovalRule(x)
	if err == nil {
		svc.m.rulesChanged() // rulecheck.go
	}
	return saved, err
}

// ruleFields are the names a rule body may carry.
const ruleFields = "decision, agent, project, device, session, team, task, tool, kind, command, dir, url, note"

// decodeRule reads a rule body and refuses a field a rule does not have: a
// misspelled selector (pattern, scope) must not be dropped, which would
// leave a wider rule than the body says.
func decodeRule(w http.ResponseWriter, r *http.Request) (ApprovalRule, bool) {
	var x ApprovalRule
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

func (svc *approvalSvc) deleteApprovalRule(id string) error {
	rs, err := svc.needRules()
	if err != nil {
		return err
	}
	if err := rs.DeleteApprovalRule(id); err != nil {
		if errors.Is(err, ErrNotFound) {
			return notFound(fmt.Errorf("no rule %s", id))
		}
		return err
	}
	svc.m.rulesChanged() // rulecheck.go
	return nil
}

// PutApprovalRule adds or replaces a rule after checking it.
func (m *Manager) PutApprovalRule(x ApprovalRule) (ApprovalRule, error) {
	return m.approvalSvc.putApprovalRule(x)
}

// DeleteApprovalRule removes a rule.
func (m *Manager) DeleteApprovalRule(id string) error {
	return m.approvalSvc.deleteApprovalRule(id)
}
