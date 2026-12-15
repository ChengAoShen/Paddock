package main

import (
	"fmt"
	"os"
	"strings"
)

// Old command names (0.0.21 and before) keep working. Each says once, on
// stderr, what it is called now, for one version (removedIn). The service
// names (gateway, serve, agentd, bare hub, hub --all) stay for good: the
// service records an update restarts from, the Windows "Paddock Hub" task
// and older machines' Hubs run them; they only log the note.

// removedIn is the release the old names go in.
const removedIn = "0.0.24"

// resolved is a command line with old names put in their new form.
type resolved struct {
	args      []string // the command line in its new form
	old, now  string   // the old and new spellings; "" when nothing changed
	permanent bool     // a service name: kept for good, the note is only logged
	quiet     bool     // say nothing: an agent session calls it this way
}

// note is the one line an old name prints.
func (r resolved) note() string {
	if r.permanent {
		return fmt.Sprintf("%q is now \"paddock %s\"", r.old, r.now)
	}
	return fmt.Sprintf("paddock: %q is now \"paddock %s\"; the old name goes in %s", r.old, r.now, removedIn)
}

// hubSubs are the subcommands of hub (anything else after hub is the old
// service form).
var hubSubs = map[string]bool{"start": true, "stop": true, "status": true, "join": true, "connect": true, "hubs": true, "call": true}

// agentSession: this process runs inside a Paddock agent session
// (agentd sets PADDOCK_SESSION in every agent's environment).
func agentSession() bool { return os.Getenv("PADDOCK_SESSION") != "" }

// resolve puts an old command line in its new form.
func resolve(args []string) resolved {
	r := resolved{args: args}
	if len(args) == 0 {
		return r
	}
	rest := args[1:]
	to := func(old, now string, newArgs ...string) resolved {
		return resolved{args: append(newArgs, rest...), old: old, now: now}
	}
	sub := func(n int) string {
		if len(args) > n {
			return args[n]
		}
		return ""
	}
	switch args[0] {
	case "gateway", "serve":
		return resolved{args: []string{"hub", "start", "--only", "gateway"}, old: args[0], now: "hub start --only gateway", permanent: true}
	case "agentd":
		r = to("agentd", "hub start --only agents", "hub", "start", "--only", "agents")
		r.permanent = true
		return r
	case "hub":
		if s := sub(1); s != "" && (hubSubs[s] || isHelpFlag(s) || !strings.HasPrefix(s, "-")) {
			return r // a subcommand (or an unknown one, said so later)
		}
		var kept []string
		all := false
		for _, a := range rest {
			switch a {
			case "--all", "-all", "--all=true", "-all=true":
				all = true
			case "--all=false", "-all=false":
			default:
				kept = append(kept, a)
			}
		}
		if all {
			return resolved{args: append([]string{"hub", "start"}, kept...), old: "hub --all", now: "hub start", permanent: true}
		}
		return resolved{args: append([]string{"hub", "start", "--only", "devices"}, kept...), old: "hub", now: "hub start --only devices", permanent: true}
	case "join":
		return to("join", "hub connect", "hub", "connect")
	case "node":
		s := sub(1)
		if s == "join" {
			return resolved{args: append([]string{"hub", "join"}, args[2:]...), old: "node join", now: "hub join"}
		}
		now := map[string]string{"status": "show", "ls": "list", "rm": "remove", "log": "logs", "dial-in": "add"}[s]
		if now == "" {
			now = s
		}
		if s == "" {
			return resolved{args: []string{"devices", "machines"}, old: "node", now: "devices machines"}
		}
		return resolved{args: append([]string{"devices", "machines", now}, args[2:]...), old: "node " + s, now: "devices machines " + now}
	case "remote":
		var pos []string
		for i := 0; i < len(rest); i++ {
			switch a := rest[i]; {
			case a == "--hub" || a == "-hub" || a == "--via" || a == "-via" || a == "-X" || a == "-d":
				i++
			case !strings.HasPrefix(a, "-"):
				pos = append(pos, a)
			}
		}
		if len(pos) == 1 && pos[0] == "hubs" {
			return resolved{args: []string{"hub", "hubs"}, old: "remote hubs", now: "hub hubs"}
		}
		return to("remote", "hub call", "hub", "call")
	case "pair":
		return to("pair", "devices pair", "devices", "pair")
	case "devices":
		switch s := sub(1); s {
		case "list", "ls", "revoke", "rm", "remove", "delete", "perm", "rename":
			return resolved{args: append([]string{"devices", "phones"}, rest...), old: "devices " + s, now: "devices phones " + s}
		}
	case "models":
		return to("models", "accounts models", "accounts", "models")
	case "presets":
		return to("presets", "accounts vendors", "accounts", "vendors")
	case "routing":
		return to("routing", "accounts routing", "accounts", "routing")
	case "usage":
		return to("usage", "quotas", "quotas")
	case "warmup":
		return to("warmup", "quotas warmup", "quotas", "warmup")
	case "use", "restore", "env":
		return to(args[0], "agents "+args[0], "agents", args[0])
	case "default":
		return to("default", "agents defaults", "agents", "defaults")
	case "profile":
		return to("profile", "agents profiles", "agents", "profiles")
	case "run":
		for _, a := range rest {
			if a == "--list" || a == "-list" {
				return resolved{args: []string{"agents"}, old: "run --list", now: "agents"}
			}
		}
	case "sessions":
		return to("sessions", "conversations", "conversations", "list")
	case "term":
		return to("term", "conversations attach", "conversations", "attach")
	case "goal", "review":
		r = to(args[0], "conversations "+args[0], "conversations", args[0])
		r.quiet = agentSession() // agents call goal and review by their old names
		return r
	case "rule":
		return to("rule", "rules", "rules")
	case "workflow":
		return to("workflow", "workflows", "workflows")
	case "diagnose":
		return to("diagnose", "doctor", "doctor")
	case "team":
		for i, a := range rest {
			if a == "--pool" || a == "-pool" || a == "--pool=true" || a == "-pool=true" {
				out := append([]string{"team"}, rest...)
				out[i+1] = "--quotas"
				return resolved{args: out, old: "team --pool", now: "team start --quotas"}
			}
		}
	}
	return r
}
