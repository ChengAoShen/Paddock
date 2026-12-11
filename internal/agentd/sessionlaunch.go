package agentd

import (
	"os"

	"paddock/internal/agentcfg"
	"paddock/internal/shellenv"
)

// SessionLaunch is everything one session's program is started with: the
// command, its arguments and environment, and the inherited variables it
// must not see. It is worked out in one place, from the session's meta and
// the program's row of agentcfg's capability table, and given to the
// process alone: nothing of it is written to the user's own config of the
// program, so a session that stops or crashes leaves nothing to put back.
type SessionLaunch struct {
	Command string
	Args    []string
	Env     map[string]string
	Unset   []string
	// Gateway is the gateway URL the session is given ("" for a direct one).
	Gateway string
	// Launch is what the working settings came to (agentcfg.Apply), with
	// the route's overrides over the program's own config: the parts of
	// it that go with session/new and after are used once the program runs.
	Launch agentcfg.Launch
	// PoolList: the program's model list is the pool's, not its own.
	PoolList bool
}

// SessionLaunch is how agent is started for the session meta; extra are
// more variables of the session's own (they win).
func (m *Manager) SessionLaunch(agent Agent, meta Meta, extra map[string]string) SessionLaunch {
	sl := SessionLaunch{Gateway: gatewayFor(m.opts.Gateway, meta)}
	if meta.Driver == "native" {
		agent = NativeAgent(agent, m.self())
	}
	var st agentcfg.Settings
	if meta.Settings != nil {
		st = *meta.Settings
	}
	sl.Launch = agentcfg.Apply(meta.Agent, meta.Driver, meta.Model, meta.Mode, meta.Effort, st)
	env := agent.routed(meta.Model).envMap(meta.ID, sl.Gateway, nil)
	// The per-session overrides that hold the route against the program's
	// own config (a --settings object, -c keys): never a write to it.
	m.holdRoute(&sl.Launch, meta.Agent, meta.Driver, sl.Gateway, env)
	sl.PoolList = m.poolFacts(&sl.Launch, meta, sl.Gateway, env)
	for k, obj := range sl.Launch.JSONEnv {
		if v, err := agentcfg.MergeJSON(env[k], obj); err == nil {
			env[k] = v
		}
	}
	for _, more := range []map[string]string{sl.Launch.Env, extra} {
		for k, v := range more {
			setEnv(env, k, v)
		}
	}
	codexUnsigned(meta, sl.Gateway, env)
	m.claudeUnsigned(agent, sl.Gateway, env)
	env["PADDOCK_SESSION"] = meta.ID
	// A Claude Code adapter refuses to start inside another Claude Code
	// session, and a Claude Code that sees a session's marks runs as its
	// child, on its model: agentd sessions are top-level. A session that
	// names its model runs that one, not the environment's.
	sl.Unset = shellenv.ParentSessionNames(os.Environ())
	if meta.Model != "" {
		sl.Unset = append(sl.Unset, "ANTHROPIC_MODEL")
	}
	// A direct session never sees the gateway's variables, a pool one
	// never those that send the program past it.
	sl.Unset = append(sl.Unset, inheritedUnset(m.opts.Gateway, sl.Gateway, meta.Agent, env)...)
	sl.Unset = append(sl.Unset, proxyEnv(env, sl.Gateway)...)
	sl.Command = agent.Command
	// The gateway's arguments are the program's global ones: before its
	// own, which may begin with a subcommand (agy --settings … acp).
	sl.Args = append(append(agentcfg.GatewayArgsIf(meta.Agent, sl.Gateway, meta.ID, meta.Model),
		agent.Args...), sl.Launch.Args...)
	sl.Env = env
	return sl
}
