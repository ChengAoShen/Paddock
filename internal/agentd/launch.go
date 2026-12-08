package agentd

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strings"

	"paddock/internal/acp"
	"paddock/internal/agentcfg"
)

// launch is what the session's working settings come to for its agent:
// more environment and arguments, more of session/new, and the options to
// set once the session is open (agentcfg.Apply).
func (s *Session) launch(meta Meta) agentcfg.Launch {
	var st agentcfg.Settings
	if meta.Settings != nil {
		st = *meta.Settings
	}
	return agentcfg.Apply(meta.Agent, meta.Driver, meta.Model, meta.Mode, meta.Effort, st)
}

// setEnv sets a variable of the agent's environment. A JSON object given
// for a variable that already holds one is merged into it (CODEX_CONFIG
// carries the gateway's address besides what the user adds).
func setEnv(env map[string]string, k, v string) {
	if old := strings.TrimSpace(env[k]); strings.HasPrefix(old, "{") && strings.HasPrefix(strings.TrimSpace(v), "{") {
		var obj map[string]any
		if json.Unmarshal([]byte(v), &obj) == nil {
			if merged, err := agentcfg.MergeJSON(old, obj); err == nil {
				env[k] = merged
				return
			}
		}
	}
	env[k] = v
}

// sessionExtras is what a launch adds to session/new (and session/load)
// for this agent: more directories and a system prompt where it
// advertises them, and the _meta.
func sessionExtras(c *acp.Client, l agentcfg.Launch) (dirs []string, prompt string, meta json.RawMessage) {
	m := map[string]any{}
	for k, v := range l.Meta {
		m[k] = v
	}
	if len(l.Dirs) > 0 && c.Has("additionalDirectories") {
		dirs = l.Dirs
	}
	if l.Prompt != "" {
		if c.Has("systemPrompt") {
			prompt = l.Prompt
		} else {
			for k, v := range l.PromptMeta {
				m[k] = v
			}
		}
	}
	if len(m) > 0 {
		meta, _ = json.Marshal(m)
	}
	return dirs, prompt, meta
}

// startOptions sets the config options the settings name, and says what
// of the settings this agent could not take.
func (s *Session) startOptions(ctx context.Context, c *acp.Client, sid string, l agentcfg.Launch) {
	missed := append([]string(nil), l.Skipped...)
	if len(l.Dirs) > 0 && !c.Has("additionalDirectories") {
		missed = append(missed, "more directories")
	}
	if l.Prompt != "" && !c.Has("systemPrompt") && l.PromptMeta == nil {
		missed = append(missed, "instructions")
	}
	ids := make([]string, 0, len(l.Options))
	for id := range l.Options {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	for _, id := range ids {
		var opt *acp.ConfigOption
		opts := c.ConfigOptions(sid)
		for i := range opts {
			if opts[i].ID == id {
				opt = &opts[i]
			}
		}
		if opt == nil {
			missed = append(missed, "option "+id)
			continue
		}
		var value any = l.Options[id]
		if opt.Type == "boolean" {
			on, err := boolValue(value)
			if err != nil {
				missed = append(missed, "option "+id)
				continue
			}
			if on == opt.On() {
				continue
			}
			value = on
		} else {
			v, ok := value.(string)
			if !ok {
				v = fmt.Sprint(value)
			}
			if v == opt.Current() {
				continue
			}
			value = v
		}
		if err := c.SetConfigOption(ctx, sid, id, value); err != nil {
			s.publish(EventNotice, map[string]string{"message": opt.Name + " not set: " + err.Error()})
		}
	}
	if len(missed) > 0 {
		s.publish(EventNotice, map[string]string{"message": s.agent.Name + " has no way to take these settings, left out: " + strings.Join(missed, ", ")})
	}
}
