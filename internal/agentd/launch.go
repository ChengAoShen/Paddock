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

// ModelRefusal is a notice's "model": the agent could not be put on the
// model the session asked for, and runs another.
type ModelRefusal struct {
	Agent string `json:"agent"` // the agent's name
	Asked string `json:"asked"` // the model asked for
	// Actual is the model it runs, by its name; "" when the agent names
	// none (its own default).
	Actual string `json:"actual,omitempty"`
}

// startModel puts the session's agent on model once its session is open:
// the row the agent offers by that name, or for one of the pool's models
// (provider/model) the row that runs it (acp.Client.ModelRowFor: Codex's
// gpt-6-luna for codex/gpt-6-luna). A model no row runs that went with the
// launch (a built-in driver's session/new, the adapters' pool models) is
// left as it is. Anything else the agent cannot run: one notice says what
// it runs instead, and the session shows that model, not the one asked
// for.
func (s *Session) startModel(ctx context.Context, c *acp.Client, sid, model string, l agentcfg.Launch) {
	if model == "" || l.OwnModel {
		return
	}
	_, cur := c.Models(sid)
	if cur == model {
		return
	}
	// The agent's own row first, even where it lists the pool model too
	// (the Codex adapter lists the one it was launched on): it keeps the
	// agent's own settings for the model, its efforts.
	if row, ok := c.ModelRowFor(sid, model); ok {
		if row == cur {
			return
		}
		model = row
	} else if _, offered := c.OfferedModel(sid, model); !offered && l.LaunchModel && cur == "" {
		return
	}
	var err error
	if _, offered := c.OfferedModel(sid, model); !offered && l.LaunchModel {
		// Launched on it, yet the agent says it runs another row (the
		// environment's ANTHROPIC_MODEL, a resumed transcript's model):
		// put it back by its id, which Claude Code takes unlisted.
		err = c.SetModelID(ctx, sid, model)
		if err == nil {
			if _, now := c.Models(sid); now != model && now != "" {
				err = fmt.Errorf("the agent stayed on %s", now)
			}
		}
	} else {
		err = c.SetModel(ctx, sid, model)
	}
	if err == nil {
		return
	}
	s.m.log.Info("model not set", "session", s.Meta().ID, "model", model, "err", err)
	avail, cur := c.Models(sid)
	actual := cur
	for _, m := range avail {
		if m.Value == cur && m.Name != "" {
			actual = m.Name
		}
	}
	running := actual
	if running == "" {
		running = "its own default model"
	}
	asked := modelName(model)
	s.publish(EventNotice, map[string]any{
		"message": fmt.Sprintf("%s could not be set to %s; it is running on %s", s.agent.Name, asked, running),
		"model":   ModelRefusal{Agent: s.agent.Name, Asked: asked, Actual: actual},
	})
	s.mu.Lock()
	s.meta.Model = cur
	s.mu.Unlock()
}

// modelName is a model as an agent would name it: a pool model
// (provider/model) without its provider; a group keeps its group/.
func modelName(model string) string {
	if p, m, ok := strings.Cut(model, "/"); ok && p != "group" && m != "" {
		return m
	}
	return model
}

// modelRow is the value of the session's model option to set for model
// in place: the row offered by that name, or the row that runs a pool
// model. Claude Code through the pool takes any pool model in place: its
// own row of the same model (agentcfg.SameModelRow), else the model by its
// name. Any other agent's adapter is refused a pool model no row runs
// rather than handed it to take a row of its own for it or refuse it: only
// a built-in driver switches to any model. A new session started on it
// runs it (the composer hands the conversation over).
func (s *Session) modelRow(c *acp.Client, sid, model string) (string, error) {
	if v, ok := c.OfferedModel(sid, model); ok {
		return v, nil
	}
	if v, ok := c.ModelRowFor(sid, model); ok {
		return v, nil
	}
	if !strings.Contains(model, "/") {
		return model, nil
	}
	meta := s.Meta()
	if !meta.Gateway && poolRef(meta.Agent, model) {
		// A built-in driver would take it, and the program's own sign-in
		// would then be asked for a model it does not have.
		return "", errDirectPool(s.agent.Name, model)
	}
	if claudeCode(s.agent) && meta.Gateway && meta.Only == "" {
		// Claude Code switches itself (its /model) to its own row of the
		// same model (claude/claude-opus-5-5 is its opus row, "Opus 5.5"),
		// and to any other of the pool's by its name, which the gateway
		// serves from the pool as at launch: in place, both ways.
		avail, _ := c.Models(sid)
		rows := make([]agentcfg.Row, len(avail))
		for i, m := range avail {
			rows[i] = agentcfg.Row{Value: m.Value, Name: m.Name}
		}
		if v, ok := agentcfg.SameModelRow(rows, model); ok {
			return v, nil
		}
		return model, nil
	}
	if meta.Driver != "native" {
		return "", badRequest(fmt.Errorf("%s cannot switch to %s in place: start a new session on it", s.agent.Name, model))
	}
	return model, nil
}

// startMode puts a starting agent in the session's mode.
func (s *Session) startMode(ctx context.Context, c *acp.Client, sid string) {
	meta := s.Meta()
	var avail []acp.SessionMode
	cur := ""
	if st := c.Modes(sid); st != nil {
		avail, cur = st.AvailableModes, st.CurrentModeID
	}
	want := meta.Mode
	pm := meta.PermissionMode
	if pm == "" && want == "" {
		// Paddock decides: the agent's own default (Claude Code's
		// permissions.defaultMode) never becomes the session's mode.
		pm = ModeAsk
	}
	if pm != "" {
		want = agentModeFor(s.agent, pm, avail)
	} else if want != "" {
		pm = unifiedFor(s.agent, want, avail)
	}
	if want != "" && want != cur {
		s.mu.Lock()
		s.wantMode = want
		s.mu.Unlock()
		err := c.SetMode(ctx, sid, want)
		if err != nil {
			err = c.SetMode(ctx, sid, want) // once more
		}
		if err != nil {
			s.publish(EventNotice, map[string]string{"message": "The agent is in " + cur + ", not the " + want + " Paddock chose: " + err.Error()})
			want = cur
			pm = unifiedFor(s.agent, cur, avail) // what is in force
		}
	} else if want == "" {
		want = cur
		if pm == "" {
			pm = unifiedFor(s.agent, cur, avail)
		}
	}
	if pm == "" {
		pm = ModeAsk
	}
	s.syncPlan(ctx, c, sid, pm)
	s.mu.Lock()
	s.wantMode = want
	s.meta.Mode, s.meta.PermissionMode = want, pm
	ev := ModeEvent{PermissionMode: pm, AgentMode: want, Cause: "start"}
	s.mu.Unlock()
	s.publish(EventMode, ev)
}
