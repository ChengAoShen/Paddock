package agentd

import (
	"os"
	"strings"

	"paddock/internal/agentcfg"
	"paddock/internal/netproxy"
)

// A session goes the way its meta says and no other: a direct one never
// through Paddock's gateway, a pool one never past it. Paddock gives the
// gateway at launch (environment, arguments), never by writing the
// program's config, so nothing is left to restore when a session stops or
// crashes. What could still send it the wrong way is what the session
// inherits: the Hub's own environment (one started from a shell that ran
// `paddock env` carries the gateway's variables) and the program's own
// config (agentcfg.DirectOverrides, PoolOverrides).

// gatewayVars are the inherited variables that can point a program at
// Paddock's gateway.
var gatewayVars = []string{"ANTHROPIC_BASE_URL", "ANTHROPIC_AUTH_TOKEN", "ANTHROPIC_CUSTOM_HEADERS",
	"OPENAI_BASE_URL", "CODEX_CONFIG", "PADDOCK_CODEX_BASE_URL"}

// routeUnset names the inherited variables (environ, KEY=value) a session
// must not see: for a direct one (gateway "") those pointing at the
// gateway at base; for a pool one of Claude Code the switches that send
// it to a cloud past any base URL. set are the variables the session is
// given itself, which stay whatever they say.
func routeUnset(environ []string, base, gateway, agent string, set map[string]string) []string {
	var out []string
	add := func(k string) {
		if _, given := set[k]; !given {
			out = append(out, k)
		}
	}
	ours := func(v string) bool {
		b := strings.TrimRight(base, "/")
		return b != "" && strings.Contains(v, b)
	}
	for _, kv := range environ {
		k, v, _ := strings.Cut(kv, "=")
		if gateway == "" {
			switch k {
			case "PADDOCK_CODEX_BASE_URL":
				add(k) // Paddock's own: only a pool session is given it
			case "ANTHROPIC_AUTH_TOKEN":
				if v == gatewayKey {
					add(k)
				}
			case "ANTHROPIC_CUSTOM_HEADERS":
				if strings.Contains(strings.ToLower(v), "x-paddock-session") {
					add(k)
				}
			default:
				for _, g := range gatewayVars {
					if k == g && ours(v) {
						add(k)
					}
				}
			}
			continue
		}
		if agent == "claude" {
			for _, c := range agentcfg.ClaudeCloudSwitches {
				if k == c {
					add(k)
				}
			}
		}
	}
	return out
}

// holdRoute puts over the launch of a session of agent through driver
// what keeps it on its way despite the program's own config: the pool's
// gateway again over it, or for a direct session whose program is wired
// to the gateway, the program's own endpoint.
func (m *Manager) holdRoute(l *agentcfg.Launch, agent, driver, gateway string, env map[string]string) {
	var o agentcfg.Overrides
	if gateway != "" {
		o = agentcfg.PoolOverrides(agent, env)
	} else {
		o = agentcfg.DirectOverrides(m.defaultsEnv(), agent, m.opts.Gateway)
	}
	l.Over(agent, driver, o)
}

// withoutVars is env (KEY=value) without the variables names.
func withoutVars(env, names []string) []string {
	if len(names) == 0 {
		return env
	}
	drop := map[string]bool{}
	for _, n := range names {
		drop[n] = true
	}
	out := env[:0:0]
	for _, kv := range env {
		if k, _, _ := strings.Cut(kv, "="); !drop[k] {
			out = append(out, kv)
		}
	}
	return out
}

// inheritedUnset is routeUnset of the Hub's own environment.
func inheritedUnset(base, gateway, agent string, set map[string]string) []string {
	return routeUnset(os.Environ(), base, gateway, agent, set)
}

// proxyEnv gives a session this machine's network proxy setting
// (netproxy) where its own variables name none, NO_PROXY naming the
// gateway's host so a pool session reaches it directly, and returns the
// proxy variables it is not given: those inherited from the Hub's own
// environment must go ("不使用" means none, and the setting replaces
// them).
func proxyEnv(env map[string]string, gateway string) (unset []string) {
	for _, kv := range netproxy.ChildEnv(gateway) {
		k, v, _ := strings.Cut(kv, "=")
		if _, ok := env[k]; !ok {
			env[k] = v
		}
	}
	for _, n := range netproxy.Names {
		if _, ok := env[n]; !ok {
			unset = append(unset, n)
		}
	}
	return unset
}
