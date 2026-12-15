package client

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"strings"
)

// AddAgentInput is the new teammate: its program, model, mode, effort and
// machine, an optional name (generated from the task when empty) and what
// it should do (required).
type AddAgentInput struct {
	Program string `json:"agent,omitempty"`
	Model   string `json:"model,omitempty"`
	Mode    string `json:"mode,omitempty"`
	Effort  string `json:"effort,omitempty"`
	Device  string `json:"device,omitempty"`
	Name    string `json:"name,omitempty"`
	Task    string `json:"task"`
	// Parent is the agent it works under and reports to (default the lead).
	Parent string `json:"parent,omitempty"`
}

func (l *Live) AddAgent(ctx context.Context, id string, in AddAgentInput) (string, error) {
	in.Task, in.Name = strings.TrimSpace(in.Task), strings.TrimSpace(in.Name)
	if in.Task == "" {
		return "", errors.New("describe what the agent should do")
	}
	in.Device = l.nodeName(in.Device)
	var out struct {
		Session string `json:"session"`
	}
	if err := l.agentd.doNew(ctx, http.MethodPost, "/v1/sessions/"+url.PathEscape(id)+"/delegate", in, &out); err != nil {
		return "", err
	}
	l.notify(Change{Kind: "workspace"})
	l.wake()
	return out.Session, nil
}

// KnownProgramName is the name of a program the sample knows.
func KnownProgramName(id string) string {
	return map[string]string{"claude": "Claude Code", "codex": "Codex", "antigravity": "Antigravity CLI", "opencode": "OpenCode", "kimi": "Kimi CLI", "qwen": "Qwen Code", "gemini": "Gemini CLI"}[id]
}
