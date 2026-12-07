package main

// paddock library [init] | sync [--dry-run] [--agent a,b]: instructions,
// MCP servers and skills written once and given to every agent.

import (
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"

	"paddock/internal/agentcfg"
	"paddock/internal/agentcfg/edit"
	"paddock/internal/config"
	"paddock/internal/library"
)

func init() {
	register("library", "library [init] | library sync [--dry-run] [--agent ID,…]", runLibrary)
}

func runLibrary(_ *config.Config, _ *slog.Logger, args []string) {
	pos, flags := parseArgs(args, "agent")
	e := agentcfg.System()
	dir := filepath.Join(e.Paddock, "library")
	if len(pos) == 0 {
		l, err := library.Load(dir)
		if err != nil {
			fatal("%v", err)
		}
		fmt.Printf("library: %s\n  instructions: %d bytes (AGENTS.md)\n  MCP servers:  %d (mcp.json)\n  skills:       %d (skills/)\n",
			dir, len(l.Instructions), len(l.Servers), len(l.Skills))
		fmt.Println("`paddock library sync` gives them to every agent found here.")
		return
	}
	switch pos[0] {
	case "init":
		for name, body := range map[string]string{
			"AGENTS.md": "",
			"mcp.json":  "{\n  // \"name\": {\"command\": \"npx\", \"args\": [\"-y\", \"pkg\"], \"env\": {}}\n  // \"name\": {\"url\": \"https://…/mcp\", \"transport\": \"http\", \"headers\": {}}\n  \"servers\": {}\n}\n",
		} {
			p := filepath.Join(dir, name)
			if _, err := os.Stat(p); err == nil {
				continue
			}
			if err := edit.WriteAtomic(p, []byte(body)); err != nil {
				fatal("%v", err)
			}
		}
		if err := os.MkdirAll(filepath.Join(dir, "skills"), 0o755); err != nil {
			fatal("%v", err)
		}
		fmt.Println("library ready at", dir)
	case "sync":
		l, err := library.Load(dir)
		if err != nil {
			fatal("%v", err)
		}
		var agents []*agentcfg.Agent
		if ids := flags["agent"]; ids != "" {
			for _, id := range strings.Split(ids, ",") {
				agents = append(agents, agentArg(strings.TrimSpace(id)))
			}
		} else {
			agents = present(e)
		}
		dry := has(flags, "dry-run")
		r, err := library.Sync(e, l, agents, dry)
		if err != nil {
			fatal("%v", err)
		}
		verb := ""
		if dry {
			verb = "would: "
		}
		for _, c := range r.Changes {
			fmt.Printf("%s%-9s %-16s %s\n", verb, c.Agent, c.What, c.Path)
		}
		for _, p := range r.Problems {
			fmt.Println("note:", p)
		}
		if len(r.Changes) == 0 {
			fmt.Println("every agent is up to date")
		}
	default:
		fatal("usage: paddock library [init] | library sync [--dry-run] [--agent ID,…]")
	}
}

// present is the agents installed here or with a config folder.
func present(e agentcfg.Env) []*agentcfg.Agent {
	var out []*agentcfg.Agent
	for _, a := range agentcfg.Agents {
		if _, err := os.Stat(filepath.Dir(a.Files(e).Config)); err == nil || agentcfg.Detect(e, a).Installed {
			out = append(out, a)
		}
	}
	return out
}
