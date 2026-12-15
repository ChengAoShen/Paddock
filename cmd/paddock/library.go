package main

// paddock library: instructions, MCP servers and skills written once and
// given to every agent.

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/signal"
	"path/filepath"
	"strings"

	"paddock/internal/agentcfg"
	"paddock/internal/agentcfg/edit"
	"paddock/internal/config"
	"paddock/internal/library"
)

const libraryUsage = `paddock library: instructions, MCP servers and skills given to every agent

Usage:
  paddock library [list] [--json]                what the library has, with where imports came from
  paddock library init
  paddock library sync [--dry-run] [--agent ID,…]
  paddock library import mcp FILE|-|URL [--from AGENT,…|all] [--project DIR] [--name N]
        [--header "K: V"]… [--transport http|sse] [--no-probe] [--replace] [--env-refs] [--only A,B] [--dry-run]
  paddock library import skill DIR|ZIP|GIT-URL [--ref R] [--path SUB] [--from AGENT,…|all]
        [--replace] [--only A,B] [--dry-run]
  paddock library update [NAME…] [--force] [--dry-run]
  paddock library remove mcp|skill NAME

sync gives the library to every agent program found here (or --agent's).
import brings servers or skills in from a file, a URL, or the programs'
own setup (--from); it shows what it found and what each runs or reaches.`

func init() {
	register(&command{name: "library", group: groupSetup, usage: libraryUsage,
		summary: "instructions, MCP servers and skills given to every agent", run: runLibrary})
}

func runLibrary(_ *config.Config, _ *slog.Logger, args []string) {
	headers, args := takeRepeated(args, "header")
	pos, flags := parseArgs(args, []string{"agent", "from", "project", "name", "transport", "ref", "path", "only"},
		"dry-run", "replace", "env-refs", "no-probe", "force", "json")
	e := agentcfg.System()
	dir := library.Dir(e)
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	if len(pos) == 0 || pos[0] == "list" || pos[0] == "ls" {
		listLibrary(e, has(flags, "json"))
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
			agents = library.Present(e)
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
	case "import":
		if len(pos) < 2 {
			usageFail("paddock library import mcp|skill SOURCE [--from AGENT,…|all] [--dry-run]")
		}
		o := library.Options{DryRun: has(flags, "dry-run"), Replace: has(flags, "replace"), EnvRefs: has(flags, "env-refs"), Only: splitList(flags["only"])}
		var p *library.Plan
		var err error
		switch pos[1] {
		case "mcp", "server", "servers":
			src := library.MCPSource{Agents: splitList(flags["from"]), Project: flags["project"], Name: flags["name"],
				Transport: flags["transport"], NoProbe: has(flags, "no-probe")}
			if len(src.Agents) > 0 && src.Project == "" {
				src.Project, _ = os.Getwd()
			}
			for _, h := range headers {
				k, v, ok := strings.Cut(h, ":")
				if !ok {
					fatal("--header %q: give it as \"Name: value\"", h)
				}
				if src.Headers == nil {
					src.Headers = map[string]string{}
				}
				src.Headers[strings.TrimSpace(k)] = strings.TrimSpace(v)
			}
			if len(pos) > 2 {
				switch arg := pos[2]; {
				case arg == "-":
					b, rerr := io.ReadAll(io.LimitReader(os.Stdin, 8<<20))
					if rerr != nil {
						fatal("%v", rerr)
					}
					src.Text = string(b)
				case strings.HasPrefix(arg, "http://") || strings.HasPrefix(arg, "https://"):
					src.URL = arg
				default:
					src.File = arg
				}
			} else if len(src.Agents) == 0 {
				usageFail("paddock library import mcp FILE|-|URL | --from AGENT,…|all")
			}
			p, err = library.ImportMCP(ctx, e, src, o)
		case "skill", "skills":
			src := library.SkillSource{Agents: splitList(flags["from"]), Ref: flags["ref"], Subpath: flags["path"]}
			if len(pos) > 2 {
				arg := pos[2]
				if fi, serr := os.Stat(arg); serr == nil && (fi.IsDir() || strings.EqualFold(filepath.Ext(arg), ".zip")) {
					src.Path = arg
				} else {
					src.URL = arg
				}
			} else if len(src.Agents) == 0 {
				usageFail("paddock library import skill DIR|ZIP|GIT-URL | --from AGENT,…|all")
			}
			p, err = library.ImportSkills(ctx, e, src, o)
		default:
			usageFail("import what? mcp or skill, not %q", pos[1])
		}
		if err != nil {
			fatal("%v", err)
		}
		printPlan(p)
	case "update":
		p, err := library.Update(ctx, e, pos[1:], library.Options{DryRun: has(flags, "dry-run"), Replace: has(flags, "force")})
		if err != nil {
			fatal("%v", err)
		}
		printPlan(p)
	case "remove", "rm", "delete":
		if len(pos) != 3 {
			usageFail("paddock library remove mcp|skill NAME")
		}
		if err := library.Remove(e, pos[1], pos[2]); err != nil {
			fatal("%v", err)
		}
		fmt.Printf("removed %s %s; `paddock library sync` takes it out of the agents\n", pos[1], pos[2])
	default:
		unknownSub("library", pos[0])
	}
}

func splitList(s string) []string {
	var out []string
	for _, x := range strings.Split(s, ",") {
		if x = strings.TrimSpace(x); x != "" {
			out = append(out, x)
		}
	}
	return out
}

// takeRepeated pulls every --name value (or --name=value) out of args.
func takeRepeated(args []string, name string) (vals, rest []string) {
	for i := 0; i < len(args); i++ {
		a := args[i]
		switch {
		case a == "--"+name || a == "-"+name:
			if i+1 < len(args) {
				vals = append(vals, args[i+1])
				i++
			}
		case strings.HasPrefix(a, "--"+name+"="):
			vals = append(vals, strings.TrimPrefix(a, "--"+name+"="))
		default:
			rest = append(rest, a)
		}
	}
	return vals, rest
}

func listLibrary(e agentcfg.Env, asJSON bool) {
	l, err := library.List(e)
	if err != nil {
		fatal("%v", err)
	}
	if asJSON {
		printJSON(l)
		return
	}
	fmt.Printf("library: %s\n  instructions: %d bytes (AGENTS.md)\n", l.Dir, l.Instructions)
	fmt.Printf("  MCP servers:  %d (mcp.json)\n", len(l.MCP))
	for _, m := range l.MCP {
		what := m.Runs
		if what == "" {
			what = m.Server.URL
		}
		fmt.Printf("    %-20s %s%s\n", m.Name, what, provText(e, m.Source))
	}
	fmt.Printf("  skills:       %d (skills/)\n", len(l.Skills))
	for _, s := range l.Skills {
		ed := ""
		if s.Edited {
			ed = " (edited since import)"
		}
		fmt.Printf("    %-20s %s%s%s\n", s.Name, clip(s.Description, 60), provText(e, s.Source), ed)
	}
	fmt.Println("`paddock library sync` gives them to every agent found here; `paddock library import` brings more in.")
}

func provText(e agentcfg.Env, p *library.Provenance) string {
	if p == nil {
		return ""
	}
	s := "  ← " + p.Kind
	if p.Source != "" {
		s += " " + strings.Replace(p.Source, e.Home, "~", 1)
	}
	if p.Ref != "" {
		s += "@" + p.Ref
	}
	if p.Commit != "" {
		s += " (" + p.Commit[:min(12, len(p.Commit))] + ")"
	}
	return s
}

func clip(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n-1]) + "…"
	}
	return s
}

func printPlan(p *library.Plan) {
	verb := map[string]string{library.Add: "add", library.Replace: "replace"}
	if p.DryRun {
		verb = map[string]string{library.Add: "would add", library.Replace: "would replace"}
	}
	act := func(a string) string {
		if v, ok := verb[a]; ok {
			return v
		}
		return a
	}
	for _, m := range p.MCP {
		fmt.Printf("MCP %-11s %s", act(m.Action), m.Name)
		if m.From != "" {
			fmt.Printf("  from %s", m.From)
		}
		fmt.Println()
		if m.Reason != "" {
			fmt.Println("    ", m.Reason)
		}
		if m.Runs != "" {
			fmt.Println("     runs:", m.Runs)
		}
		for _, n := range m.Network {
			fmt.Println("     reaches:", n)
		}
		for _, s := range m.Secrets {
			fmt.Println("     secret:", s)
		}
		if len(m.EnvNeeded) > 0 {
			fmt.Println("     needs in the environment:", strings.Join(m.EnvNeeded, ", "))
		}
		if m.OAuth != "" {
			fmt.Println("     sign-in:", m.OAuth)
		}
		for _, n := range m.Notes {
			fmt.Println("     note:", n)
		}
	}
	for _, s := range p.Skills {
		fmt.Printf("skill %-9s %s", act(s.Action), s.Name)
		if s.Files > 0 {
			fmt.Printf("  (%d files, %d KB)", s.Files, (s.Bytes+1023)/1024)
		}
		fmt.Println()
		if s.Description != "" {
			fmt.Println("    ", clip(s.Description, 100))
		}
		if s.Reason != "" {
			fmt.Println("    ", s.Reason)
		}
		for _, sc := range s.Scripts {
			x := ""
			if sc.Exec {
				x = ", executable"
			}
			fmt.Printf("     script: %s (%s%s)\n", sc.Path, sc.Kind, x)
		}
		for _, f := range s.Findings {
			fmt.Printf("     %s: %s:%d %s\n", f.Kind, f.File, f.Line, f.Text)
		}
		for _, n := range s.Network {
			fmt.Println("     reaches:", n)
		}
		for _, n := range s.Notes {
			fmt.Println("     note:", n)
		}
	}
	for _, pr := range p.Problems {
		fmt.Println("note:", pr)
	}
	switch {
	case p.DryRun:
		fmt.Println("(dry run: nothing written)")
	case p.Changed():
		fmt.Println("written to the library; `paddock library sync` gives it to the agents")
	}
}
