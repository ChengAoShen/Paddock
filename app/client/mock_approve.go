package client

import (
	"context"
	"fmt"
	"path"
	"slices"
	"strings"
	"time"
)

// The mock's approval rules and permission modes (client.Approver).

var _ Approver = (*Mock)(nil)

func (m *Mock) AnswerWith(ctx context.Context, in AnswerInput) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	i := slices.IndexFunc(m.st.ws.Approvals, func(a Approval) bool { return a.ID == in.ID })
	if i < 0 {
		return fmt.Errorf("no pending approval %s", in.ID)
	}
	ap := m.st.ws.Approvals[i]
	if in.Scope != "" && (in.Decision == "allow_always" || in.Decision == "always") && ap.Kind != "mode" {
		r := ruleFor(ap, in.Scope, in.Pattern)
		r.ID = fmt.Sprintf("r-%d", time.Now().UnixNano())
		r.Decision = "allow"
		r.Created = time.Now().UTC().Truncate(time.Second)
		if a := m.agentLocked(ap.SessionID); a != nil {
			r.Agent = a.Program
			if in.Scope == "session" {
				r.Session = a.ID
			}
		}
		m.st.rules = append(m.st.rules, r)
	}
	if ap.Kind == "question" && len(in.Answers) > 0 {
		in.Decision = "allow_once"
		if d := m.st.sessions[ap.SessionID]; d != nil {
			var b strings.Builder
			for _, q := range ap.Questions {
				if a := in.Answers[q.ID]; len(a) > 0 {
					fmt.Fprintf(&b, "%s: %s\n", q.Text, strings.Join(a, ", "))
				}
			}
			d.Items = append(d.Items, Item{ID: fmt.Sprintf("%s-ans-%d", ap.SessionID, time.Now().UnixNano()), Kind: "user", Time: time.Now().UTC(), Text: strings.TrimSpace(b.String())})
		}
	}
	sid, err := m.answerLocked(in.ID, in.Decision, in.Reason)
	if err != nil {
		return err
	}
	// The new rule answers what else is waiting and matches it.
	m.applyRulesLocked()
	m.recomputeTasksLocked()
	m.notify(Change{Kind: "workspace"})
	m.notify(Change{Kind: "session", SessionID: sid})
	return nil
}

// ruleFor makes the rule "always allow" with a scope means.
func ruleFor(ap Approval, scope, pattern string) Rule {
	r := Rule{Tool: ap.Tool}
	switch scope {
	case "command":
		r.Pattern = ap.Command
	case "pattern":
		r.Pattern = pattern
		if r.Pattern == "" {
			r.Pattern = CommandPattern(ap.Command)
		}
	case "dir":
		r.Dir = ap.Dir
	case "session":
		r.Tool = ""
	}
	return r
}

// CommandPattern generalizes a command to its program and subcommand:
// "go test ./internal/auth/..." → "go test *".
func CommandPattern(cmd string) string {
	f := strings.Fields(cmd)
	switch {
	case len(f) == 0:
		return ""
	case len(f) == 1:
		return f[0]
	case strings.HasPrefix(f[1], "-") || strings.ContainsAny(f[1], "/.\"'"):
		return f[0] + " *"
	default:
		return f[0] + " " + f[1] + " *"
	}
}

// Matches tells whether a rule answers an approval. Dangerous operations
// and mode requests never match: they always ask.
func (r Rule) Matches(ap Approval, a *Agent) bool {
	if ap.Danger || ap.Kind == "mode" || ap.Kind == "question" {
		return false
	}
	if r.Session != "" && r.Session != ap.SessionID {
		return false
	}
	if a != nil {
		if r.Agent != "" && r.Agent != a.Program {
			return false
		}
		if r.Device != "" && r.Device != a.Device {
			return false
		}
		if r.Project != "" && !strings.Contains(a.Dir+" "+a.Branch, r.Project) {
			return false
		}
	}
	if r.Tool != "" && r.Tool != ap.Tool {
		return false
	}
	if r.Dir != "" && !strings.HasPrefix(ap.Dir, r.Dir) {
		return false
	}
	if r.Pattern != "" {
		if ok, _ := path.Match(r.Pattern, ap.Command); !ok && r.Pattern != ap.Command && !(strings.HasSuffix(r.Pattern, " *") && strings.HasPrefix(ap.Command, strings.TrimSuffix(r.Pattern, "*"))) {
			return false
		}
	}
	return true
}

func (m *Mock) applyRulesLocked() {
	for _, ap := range slices.Clone(m.st.ws.Approvals) {
		a := m.agentLocked(ap.SessionID)
		for i, r := range m.st.rules {
			if r.Matches(ap, a) {
				d := "allow_once"
				if r.Decision == "deny" {
					d = "reject_once"
				}
				if _, err := m.answerLocked(ap.ID, d, ""); err == nil {
					m.st.rules[i].Uses++
					m.notify(Change{Kind: "session", SessionID: ap.SessionID})
				}
				break
			}
		}
	}
}

func (m *Mock) AnswerBatch(ctx context.Context, ids []string, decision string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	var errs []string
	for _, id := range ids {
		sid, err := m.answerLocked(id, decision, "")
		if err != nil {
			errs = append(errs, err.Error())
			continue
		}
		m.notify(Change{Kind: "session", SessionID: sid})
	}
	m.recomputeTasksLocked()
	m.notify(Change{Kind: "workspace"})
	if len(errs) > 0 {
		return fmt.Errorf("%s", strings.Join(errs, "; "))
	}
	return nil
}

func (m *Mock) Rules(ctx context.Context) ([]Rule, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return slices.Clone(m.st.rules), nil
}

func (m *Mock) SaveRule(ctx context.Context, r Rule) (*Rule, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if r.Decision != "allow" && r.Decision != "deny" {
		return nil, fmt.Errorf("a rule allows or denies, not %q", r.Decision)
	}
	if r.ID == "" {
		r.ID = fmt.Sprintf("r-%d", time.Now().UnixNano())
		r.Created = time.Now().UTC().Truncate(time.Second)
		m.st.rules = append(m.st.rules, r)
	} else {
		i := slices.IndexFunc(m.st.rules, func(o Rule) bool { return o.ID == r.ID })
		if i < 0 {
			return nil, fmt.Errorf("no rule %s", r.ID)
		}
		r.Uses, r.Created = m.st.rules[i].Uses, m.st.rules[i].Created
		m.st.rules[i] = r
	}
	m.applyRulesLocked()
	m.recomputeTasksLocked()
	m.notify(Change{Kind: "workspace"})
	return &r, nil
}

func (m *Mock) DeleteRule(ctx context.Context, id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	i := slices.IndexFunc(m.st.rules, func(o Rule) bool { return o.ID == id })
	if i < 0 {
		return fmt.Errorf("no rule %s", id)
	}
	m.st.rules = slices.Delete(m.st.rules, i, i+1)
	m.notify(Change{Kind: "workspace"})
	return nil
}

// Modes are ask, edits, plan, auto and bypass.
var Modes = []string{"ask", "edits", "plan", "auto", "bypass"}

func (m *Mock) SetMode(ctx context.Context, sessionID, mode string, minutes int) error {
	if !slices.Contains(Modes, mode) {
		return fmt.Errorf("unknown permission mode %q", mode)
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	a := m.agentLocked(sessionID)
	if a == nil {
		return fmt.Errorf("no session %s", sessionID)
	}
	a.Mode, a.ModeUntil = mode, time.Time{}
	if minutes > 0 {
		a.ModeUntil = time.Now().Add(time.Duration(minutes) * time.Minute).UTC().Truncate(time.Second)
	}
	m.notify(Change{Kind: "workspace"})
	m.notify(Change{Kind: "session", SessionID: sessionID})
	return nil
}

// RevokeMode: the mock keeps no mode before a bypass; it returns to ask.
func (m *Mock) RevokeMode(ctx context.Context, sessionID string) error {
	return m.SetMode(ctx, sessionID, "ask", 0)
}
