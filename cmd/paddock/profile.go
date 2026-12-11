package main

// paddock profile save|use|list|show|delete: named sets of agent wirings.

import (
	"fmt"
	"log/slog"
	"sort"
	"strings"

	"paddock/internal/agentcfg"
	"paddock/internal/config"
	"paddock/internal/profile"
)

func init() {
	register("profile", "profile list | save NAME [AGENT=MODEL…] [--gateway] | use NAME [--dry-run] | show NAME | delete NAME", runProfile)
}

func runProfile(cfg *config.Config, _ *slog.Logger, args []string) {
	pos, flags := parseArgs(args)
	e := agentcfg.System()
	f, err := profile.Load(e)
	if err != nil {
		fatal("profiles: %v", err)
	}
	if len(pos) == 0 {
		pos = []string{"list"}
	}
	name := ""
	if len(pos) > 1 {
		name = pos[1]
	} else if pos[0] != "list" {
		fatal("usage: paddock profile %s NAME", pos[0])
	}
	switch pos[0] {
	case "list", "ls":
		if len(f.Profiles) == 0 {
			fmt.Println("No profiles yet: `paddock profile save NAME` saves the agents wired now.")
		}
		for _, n := range f.Names() {
			mark := " "
			if n == f.Active {
				mark = "*"
			}
			fmt.Printf("%s %-16s %s\n", mark, n, summary(f.Profiles[n]))
		}
	case "save":
		var p profile.Profile
		if len(pos) > 2 { // given on the command line
			p = profile.Profile{Agents: map[string]profile.Wiring{}}
			for _, kv := range pos[2:] {
				id, model, ok := strings.Cut(kv, "=")
				if !ok || model == "" {
					fatal("expected AGENT=MODEL, got %q", kv)
				}
				a := agentArg(id)
				p.Agents[a.ID] = profile.Wiring{Model: model, Gateway: !agentcfg.Cap(a.ID).WireDirect || has(flags, "gateway")}
			}
		} else if p, err = profile.Snapshot(e); err != nil {
			fatal("%v", err)
		}
		if len(p.Agents) == 0 {
			fatal("no agent is wired by Paddock; name them: paddock profile save %s codex=group/coding …", name)
		}
		f.Profiles[name] = p
		if err := f.Save(e); err != nil {
			fatal("%v", err)
		}
		fmt.Printf("saved %s: %s\n", name, summary(p))
	case "use", "switch":
		p, ok := f.Profiles[name]
		if !ok {
			fatal("no profile %q", name)
		}
		dry := has(flags, "dry-run")
		failed := false
		for _, s := range profile.Apply(e, p, gatewayBase(cfg), gatewayKey, dry) {
			if s.Err != nil {
				failed = true
				fmt.Printf("%s %s: %v\n", s.Action, s.Agent, s.Err)
				continue
			}
			fmt.Printf("%s %s\n", s.Action, s.Agent)
			printChanges(s.Changes, dry)
		}
		if !dry {
			f.Active = name
			if err := f.Save(e); err != nil {
				fatal("%v", err)
			}
		}
		if failed {
			fatal("profile %s applied with errors", name)
		}
	case "show":
		p, ok := f.Profiles[name]
		if !ok {
			fatal("no profile %q", name)
		}
		for _, id := range sortedIDs(p) {
			w := p.Agents[id]
			via := ""
			if agentcfg.Cap(id).WireDirect && !w.Gateway {
				via = " (own subscription)"
			}
			fmt.Printf("%-10s %s%s\n", id, w.Model, via)
		}
	case "delete", "rm":
		if _, ok := f.Profiles[name]; !ok {
			fatal("no profile %q", name)
		}
		delete(f.Profiles, name)
		if f.Active == name {
			f.Active = ""
		}
		if err := f.Save(e); err != nil {
			fatal("%v", err)
		}
	default:
		fatal("usage: paddock profile list | save NAME | use NAME | show NAME | delete NAME")
	}
}

func sortedIDs(p profile.Profile) []string {
	var ids []string
	for id := range p.Agents {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	return ids
}

func summary(p profile.Profile) string {
	var parts []string
	for _, id := range sortedIDs(p) {
		parts = append(parts, id+"="+p.Agents[id].Model)
	}
	return strings.Join(parts, " ")
}
