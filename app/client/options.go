package client

import (
	"context"
	"net/http"
	"strings"
)

// SetConfig sets one of a session's config options.
func (a *Agentd) SetConfig(ctx context.Context, id, option string, value any) error {
	return a.do(ctx, http.MethodPost, "/v1/sessions/"+id+"/config", map[string]any{"id": option, "value": value}, nil)
}

func (l *Live) SetConfig(ctx context.Context, sessionID, id string, value any) error {
	err := l.agentd.SetConfig(ctx, sessionID, id, value)
	if err == nil {
		l.notify(Change{Kind: "workspace"})
		l.notify(Change{Kind: "session", SessionID: sessionID})
	}
	return err
}

// unsetLevel reports whether an effort choice stands for "nothing chosen"
// (Claude Code's "default": no --effort given), not for a level.
func unsetLevel(c ConfigChoice) bool {
	v := strings.ToLower(strings.TrimSpace(c.Value))
	return v == "" || v == "default" || v == "auto"
}

// EffortLevels are the real levels of an effort option: the placeholder
// for "nothing chosen" is not among them.
func EffortLevels(o ConfigOption) []ConfigChoice {
	var out []ConfigChoice
	for _, c := range o.Choices {
		if !unsetLevel(c) {
			out = append(out, c)
		}
	}
	return out
}

// EffortInForce is the effort level the session is running at: the one
// the agent reports as current; when that is "nothing chosen", the level
// the session was started with, then the level Paddock's defaults for the
// agent set. ok is false when none of them names one of the agent's
// levels (Claude Code then uses its own, which it does not tell).
func EffortInForce(o ConfigOption, started, agentDefault string) (ConfigChoice, bool) {
	levels := EffortLevels(o)
	for _, v := range []string{o.Value, started, agentDefault} {
		for _, c := range levels {
			if v != "" && c.Value == v {
				return c, true
			}
		}
	}
	return ConfigChoice{}, false
}
