package main

// paddock agents: the agent programs on this machine, and how they reach
// models (defaults.go, profile.go).

import (
	"bufio"
	"encoding/json"
	"fmt"
	"log/slog"
	"os"
	"slices"
	"strings"
	"text/tabwriter"

	"paddock/internal/agentcfg"
	"paddock/internal/config"
)

const agentsUsage = `paddock agents: the agent programs on this machine, and how they reach models

Usage:
  paddock agents [list] [--json]                 detected programs, versions, wiring
  paddock agents install AGENT [--via npm|brew|script|winget] [--yes]
  paddock agents use AGENT MODEL|group/NAME [--direct] [--dry-run]
  paddock agents restore AGENT [--force] [--dry-run]
  paddock agents defaults [AGENT [MODEL] [--mode M] [--effort E] [--direct] [--device D] [--no-wire]] [--json]
  paddock agents defaults AGENT --clear
  paddock agents profiles [list] [--json]
  paddock agents profiles save NAME [AGENT=MODEL…] [--gateway]
  paddock agents profiles use NAME [--dry-run]
  paddock agents profiles show NAME [--json]
  paddock agents profiles remove NAME
  paddock agents env AGENT [MODEL]

use points a program's own config at a model through Paddock's gateway (backed
up first; restore puts it back; --direct leaves Claude Code on its own sign-in).
defaults are the model, mode and effort Paddock starts a program with; giving a
MODEL also wires the program's own config unless --no-wire. profiles are named
sets of wirings. env prints the shell lines that point a program at the gateway.`

func init() {
	register(&command{name: "agents", group: groupSetup, usage: agentsUsage,
		summary: "the agent programs here: install, wire to models, defaults", run: runAgents})
}

func runAgents(cfg *config.Config, log *slog.Logger, args []string) {
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		switch rest := args[1:]; args[0] {
		case "list", "ls":
			listAgents(cfg, rest)
		case "install":
			pos, flags := parseArgs(rest, []string{"via"}, "yes")
			if len(pos) != 1 {
				usageFail("paddock agents install AGENT [--via npm|brew|script|winget] [--yes]")
			}
			install(agentArg(pos[0]), flags["via"], has(flags, "yes"))
		case "use":
			runUse(cfg, rest)
		case "restore":
			runRestore(rest)
		case "defaults", "default":
			runDefault(cfg, rest)
		case "profiles", "profile":
			runProfile(cfg, rest)
		case "env":
			env(cfg, rest)
		default:
			unknownSub("agents", args[0])
		}
		return
	}
	listAgents(cfg, args)
}

// gatewayKey is the token agents send the gateway (it takes any).
const gatewayKey = agentcfg.GatewayKey

func gatewayBase(cfg *config.Config) string { return "http://" + cfg.Listen }

// parseArgs splits args into positionals and --flags. The flags named in
// valued take a value ("--via npm" or "--via=npm"), those in bools none;
// any other flag is a usage error (exit 2). A lone "--" ends the flags.
func parseArgs(args []string, valued []string, bools ...string) ([]string, map[string]string) {
	var pos []string
	flags := map[string]string{}
	for i := 0; i < len(args); i++ {
		a := args[i]
		if a == "--" {
			pos = append(pos, args[i+1:]...)
			break
		}
		if !strings.HasPrefix(a, "-") || a == "-" {
			pos = append(pos, a)
			continue
		}
		k, v, hasValue := strings.Cut(strings.TrimLeft(a, "-"), "=")
		switch {
		case slices.Contains(valued, k):
			if !hasValue {
				if i+1 >= len(args) {
					usageFail("--%s wants a value", k)
				}
				i++
				v = args[i]
			}
		case slices.Contains(bools, k):
		default:
			fmt.Fprintf(os.Stderr, "paddock: unknown flag %s\n", a)
			exit(2)
		}
		flags[k] = v
	}
	return pos, flags
}

func has(flags map[string]string, k string) bool { _, ok := flags[k]; return ok }

func agentArg(name string) *agentcfg.Agent {
	a := agentcfg.Find(name)
	if a == nil {
		var ids []string
		for _, x := range agentcfg.Agents {
			ids = append(ids, x.ID)
		}
		usageFail("unknown agent %q (%s)", name, strings.Join(ids, " | "))
	}
	return a
}

func listAgents(cfg *config.Config, args []string) {
	pos, flags := parseArgs(args, nil, "json")
	if len(pos) > 0 {
		usageFail("paddock agents [list] [--json]")
	}
	e := agentcfg.System()
	var all []agentcfg.Status
	for _, a := range agentcfg.Agents {
		all = append(all, agentcfg.StatusOf(e, a, gatewayBase(cfg)))
	}
	if has(flags, "json") {
		type row struct {
			ID, Name, Icon string
			Detected       agentcfg.Detection
			State          agentcfg.State
			WiredBy        bool     `json:"wired_by_paddock"`
			ACP            []string `json:"acp"`
			ACPBuiltin     bool     `json:"acp_native"`
			Files          agentcfg.Files
			// Capability is the program's row of the one table every
			// command and the app read (agentcfg.Capabilities).
			Capability agentcfg.Capability `json:"capability"`
		}
		var out []row
		for _, s := range all {
			a := s.Agent
			out = append(out, row{a.ID, a.Name, a.Icon, s.Detected, s.State, s.Wired != nil, a.ACP, a.ACPBuiltin, a.Files(e), agentcfg.Cap(a.ID)})
		}
		b, _ := json.MarshalIndent(out, "", "  ")
		fmt.Println(string(b))
		return
	}
	tw := tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', 0)
	fmt.Fprintln(tw, "AGENT\tNAME\tVERSION\tROUTE\tMODEL\tACP\tGATEWAY\tPOOL MODELS\tTESTED")
	for _, s := range all {
		ver := "-"
		if s.Detected.Installed {
			ver = s.Detected.Version
			if ver == "" {
				ver = "installed"
			}
		}
		route := "own"
		if s.State.Gateway {
			route = "gateway"
		}
		if s.Wired != nil {
			route += " (paddock)"
		}
		acp := "adapter"
		switch {
		case s.Agent.Native != "":
			acp = "paddock" // Paddock's driver of its own protocol
		case s.Agent.ACPBuiltin:
			acp = "native"
		case len(s.Agent.ACP) == 0:
			acp = "-"
		}
		model := s.State.Model
		if model == "" {
			model = "-"
		}
		c := agentcfg.Cap(s.Agent.ID)
		via, pool := c.Via, "own, one wired"
		if via == "" {
			via, pool = "-", "own"
		}
		if c.PoolModels {
			pool = "any"
		}
		tested := "approvals"
		if c.Experimental {
			tested = "experimental"
		}
		fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\n", s.Agent.ID, s.Agent.Name, ver, route, model, acp, via, pool, tested)
	}
	tw.Flush()
}

func install(a *agentcfg.Agent, via string, yes bool) {
	e := agentcfg.System()
	ins := agentcfg.Installers(e, a)
	if len(ins) == 0 {
		fatal("no installer for %s on %s; see %s", a.Name, e.GOOS, a.Docs)
	}
	pick := ins[0]
	if via != "" {
		found := false
		for _, in := range ins {
			if in.Via == via {
				pick, found = in, true
				break
			}
		}
		if !found {
			fatal("%s has no %s installer on %s", a.Name, via, e.GOOS)
		}
	}
	if d := agentcfg.Detect(e, a); d.Installed {
		fmt.Printf("%s is already installed (%s %s); installing again updates it.\n", a.Name, d.Path, d.Version)
	}
	fmt.Printf("Install %s with %s:\n\n    %s\n\n", a.Name, pick.Via, pick.Cmd)
	for _, in := range ins {
		if in.Cmd != pick.Cmd {
			mark := ""
			if !agentcfg.Usable(e, in) {
				mark = " (needs " + in.Via + ")"
			}
			fmt.Printf("  other: --via %-7s %s%s\n", in.Via, in.Cmd, mark)
		}
	}
	if !agentcfg.Usable(e, pick) {
		fatal("%s is not installed here", pick.Via)
	}
	if !yes {
		if fi, err := os.Stdin.Stat(); err != nil || fi.Mode()&os.ModeCharDevice == 0 {
			fatal("not a terminal: pass --yes to run it")
		}
		fmt.Print("\nRun it? [y/N] ")
		ans, _ := bufio.NewReader(os.Stdin).ReadString('\n')
		if a := strings.ToLower(strings.TrimSpace(ans)); a != "y" && a != "yes" {
			fmt.Println("Not installed.")
			return
		}
	}
	if err := agentcfg.Install(e, pick, os.Stdout, os.Stderr); err != nil {
		fatal("install failed: %v", err)
	}
	if d := agentcfg.Detect(e, a); d.Installed {
		fmt.Printf("%s %s installed at %s\n", a.Name, d.Version, d.Path)
	} else {
		fmt.Printf("Done; open a new terminal if %s is not on PATH yet.\n", a.Bin)
	}
}

func runUse(cfg *config.Config, args []string) {
	pos, flags := parseArgs(args, nil, "direct", "dry-run")
	if len(pos) != 2 {
		usageFail("paddock agents use AGENT MODEL|group/NAME [--direct] [--dry-run]")
	}
	a := agentArg(pos[0])
	dry := has(flags, "dry-run")
	t := agentcfg.Target{Model: pos[1], Gateway: !has(flags, "direct"), Base: gatewayBase(cfg), Key: gatewayKey}
	if !agentcfg.Cap(a.ID).WireDirect {
		t.Gateway = true
	}
	if t.Gateway {
		t.SetPool(agentcfg.PoolAt(t.Base))
	}
	ch, err := agentcfg.Use(agentcfg.System(), a, t, dry)
	if err != nil {
		fatal("%v", err)
	}
	printChanges(ch, dry)
	switch {
	case len(ch) == 0:
		fmt.Printf("%s already uses %s.\n", a.Name, t.Model)
	case !dry:
		fmt.Printf("%s now uses %s; `paddock agents restore %s` undoes it.\n", a.Name, t.Model, a.ID)
	}
	if a.LaunchEnv != nil {
		fmt.Println("start it with:", strings.Join(a.LaunchEnv(t), " "), a.Bin)
	}
	if a.Note != "" {
		fmt.Println("note:", a.Note)
	}
}

func runRestore(args []string) {
	pos, flags := parseArgs(args, nil, "force", "dry-run")
	if len(pos) != 1 {
		usageFail("paddock agents restore AGENT [--force] [--dry-run]")
	}
	a := agentArg(pos[0])
	dry := has(flags, "dry-run")
	ch, err := agentcfg.Restore(agentcfg.System(), a, has(flags, "force"), dry)
	if err != nil {
		fatal("%v", err)
	}
	printChanges(ch, dry)
	if !dry {
		fmt.Printf("%s is back on its own settings.\n", a.Name)
	}
}

// printChanges lists the files written, with the lines that changed.
func printChanges(ch []agentcfg.Change, dry bool) {
	verb := "wrote"
	if dry {
		verb = "would write"
	}
	for _, c := range ch {
		switch {
		case c.After == nil:
			fmt.Printf("%s: remove %s\n", verb, c.Path)
		default:
			fmt.Printf("%s %s", verb, c.Path)
			if c.Note != "" {
				fmt.Printf(" (%s)", c.Note)
			}
			fmt.Println()
		}
		for _, l := range lineDiff(string(c.Before), string(c.After)) {
			fmt.Println("    " + l)
		}
	}
}

// lineDiff shows the lines between the common head and tail of a and b.
func lineDiff(a, b string) []string {
	x, y := strings.Split(a, "\n"), strings.Split(b, "\n")
	if a == "" {
		x = nil
	}
	if b == "" {
		y = nil
	}
	i := 0
	for i < len(x) && i < len(y) && x[i] == y[i] {
		i++
	}
	j := 0
	for j < len(x)-i && j < len(y)-i && x[len(x)-1-j] == y[len(y)-1-j] {
		j++
	}
	var out []string
	for _, l := range x[i : len(x)-j] {
		out = append(out, "- "+redact(l))
	}
	for _, l := range y[i : len(y)-j] {
		out = append(out, "+ "+redact(l))
	}
	if len(out) > 40 {
		out = append(out[:40], fmt.Sprintf("… %d more lines", len(out)-40))
	}
	return out
}

// redact hides what looks like a secret in a printed line: the value of a
// key whose name has a word like key, token or secret in it ("apiKey",
// "access_token"), not a count named after tokens ("maxTokens").
func redact(l string) string {
	i := strings.IndexAny(l, ":=")
	if i < 0 || strings.Contains(l, gatewayKey) {
		return l
	}
	for _, w := range keyWords(l[:i]) {
		switch w {
		case "key", "keys", "apikey", "token", "secret", "password", "passwd", "authorization", "bearer", "credential", "credentials":
			return l[:i+1] + " ***"
		}
	}
	return l
}

// keyWords splits a config key into lower-case words at case changes and
// at anything not a letter or digit: "x-api_maxTokens" is x api max tokens.
func keyWords(k string) []string {
	var out []string
	var cur []rune
	flush := func() {
		if len(cur) > 0 {
			out = append(out, strings.ToLower(string(cur)))
			cur = cur[:0]
		}
	}
	for _, r := range k {
		switch {
		case r >= 'A' && r <= 'Z':
			if len(cur) > 0 && cur[len(cur)-1] >= 'a' && cur[len(cur)-1] <= 'z' {
				flush()
			}
			cur = append(cur, r)
		case r >= 'a' && r <= 'z' || r >= '0' && r <= '9':
			cur = append(cur, r)
		default:
			flush()
		}
	}
	flush()
	return out
}

// env prints the shell lines (or config) that point a program at the
// gateway.
func env(cfg *config.Config, args []string) {
	pos, _ := parseArgs(args, nil)
	if len(pos) == 0 || len(pos) > 2 {
		usageFail("paddock agents env AGENT [MODEL]")
	}
	a := agentArg(pos[0])
	model := ""
	if len(pos) > 1 {
		model = pos[1]
	}
	lines, ok := agentcfg.ShellLines(a.ID, gatewayBase(cfg), model)
	if !ok {
		fatal("%s reads the gateway from its own config: paddock agents use %s MODEL", a.Name, a.ID)
	}
	for _, l := range lines {
		fmt.Println(l)
	}
}
