package agentd

import (
	"os"
	"path/filepath"
	"slices"
	"strings"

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
	agent = NativeAgent(agent, m.self())
	var st agentcfg.Settings
	if meta.Settings != nil {
		st = *meta.Settings
	}
	sl.Launch = agentcfg.Apply(meta.Agent, meta.Model, meta.Mode, meta.Effort, st)
	env := agent.routed(meta.Model).envMap(meta.ID, sl.Gateway, nil)
	m.accountEnv(meta, env) // a direct session's account: its sign-in home
	// The per-session overrides that hold the route against the program's
	// own config (a --settings object, -c keys): never a write to it.
	m.holdRoute(&sl.Launch, meta.Agent, sl.Gateway, env)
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
	m.claudeUnsigned(agent, sl.Gateway, env)
	env["PADDOCK_SESSION"] = meta.ID
	// What the agent's own commands need to act as this session (`paddock
	// team send|report|delegate`, for programs without MCP).
	if x, ok := m.extension().(SessionEnver); ok {
		for k, v := range x.SessionEnv(meta) {
			env[k] = v
		}
	}
	// Claude Code refuses to start inside another Claude Code session,
	// and a Claude Code that sees a session's marks runs as its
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
	gw := agentcfg.GatewayArgsIf(meta.Agent, sl.Gateway, meta.ID, meta.Model)
	sl.Args = append(append(gw, programArgs(agent, meta)...), sl.Launch.Args...)
	sl.Args = append(sl.Args, m.promptFile(agent, meta, &sl.Launch)...)
	sl.Env = env
	return sl
}

// programArgs are the agent's own arguments, with its bypass ones
// (agentcfg's BypassArgs: Grok Build's --always-approve) for a session
// started in bypass.
func programArgs(agent Agent, meta Meta) []string {
	args := slices.Clone(agent.Args)
	c := agentcfg.Find(agentcfg.CanonicalID(meta.Agent))
	if c == nil || len(c.BypassArgs) == 0 || meta.PermissionMode != ModeBypass || agent.Native != "" {
		return args
	}
	at := min(max(c.BypassAt-1, 0), len(args)) // BypassAt counts the command
	return slices.Insert(args, at, c.BypassArgs...)
}

// promptFile puts the session's instructions in a file for an agent that
// takes them only so (agentcfg's PromptFileArg: Droid, Qoder CLI China,
// Oh My Pi), and gives the arguments that name it; the instructions then
// no longer go as a prompt of their own.
func (m *Manager) promptFile(agent Agent, meta Meta, l *agentcfg.Launch) []string {
	c := agentcfg.Find(agentcfg.CanonicalID(meta.Agent))
	if c == nil || c.PromptFileArg == "" || l.Prompt == "" || agent.Native != "" {
		return nil
	}
	dir := m.store.Dir(meta.ID)
	f := filepath.Join(dir, "instructions.md")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil
	}
	if err := os.WriteFile(f, []byte(l.Prompt), 0o600); err != nil {
		return nil
	}
	l.Prompt = ""
	if strings.HasSuffix(c.PromptFileArg, "=") {
		return []string{c.PromptFileArg + f}
	}
	return []string{c.PromptFileArg, f}
}

// programHome is the home folder a session of program id uses: env's
// key (the variable that moves it) when the session sets one, else the
// program's own default on this machine (its config file's folder).
func programHome(id, key string, env map[string]string) string {
	if h := env[key]; h != "" {
		return h
	}
	return filepath.Dir(agentcfg.Find(id).Files(agentcfg.System()).Config)
}
