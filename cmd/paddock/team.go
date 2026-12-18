package main

// paddock team: start and follow agent teams on the Hub's agent service;
// paddock mcp-bus: the `paddock` MCP server agentd starts for each
// session (hidden; the app's executable answers to it too).

import (
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"strings"
	"time"

	"paddock/internal/config"
	"paddock/internal/mcpbus"
	"paddock/internal/team"
)

const teamUsage = `paddock team: start and follow agent teams

Usage:
  paddock team start [--template single|lead_workers|versions] [--lead AGENT] [--worker AGENT[:MODEL]]… "task"
  paddock team list [--json]
  paddock team show ID
  paddock team messages ID
  paddock team watch ID

team start flags:
  --dir D            the project folder (default .)
  --lead AGENT       the lead's program (default claude); --lead-model, --lead-mode
  --worker A[:M]     a worker (repeatable)
  --yes              approve every permission request
  --direct           programs other than Claude Code and Codex: their own sign-in, not the quota pool
  --quotas           send the agents through the quota pool even where a program's default is direct
  --only VENDOR      hold the agents to one vendor's own accounts through the gateway (claude, codex)
  --title T          the task's title
They need the Hub's agent service (paddock hub start).

For Agents without MCP:
  An agent in a Paddock conversation whose program cannot use MCP servers
  does the same as the paddock MCP tools with these (they read the
  conversation's PADDOCK_AGENTD, PADDOCK_SESSION and PADDOCK_BUS_TOKEN):
  paddock team send [--attach FILE]… TO "text"      a message to a teammate (name or session id),
                                                    everyone ("*") or the person ("you")
  paddock team report --status done|failed|stuck|working [--task ID]
        [--file F]… [--deliverable F]… "summary"    report on a task to whoever gave it
  paddock team delegate [--to NAME] [--agent A] [--model M] [--name ROLE] "task"
                                                    give a task to a teammate or a new agent`

func init() {
	register(&command{name: "mcp-bus", usage: "paddock mcp-bus: the paddock MCP server (agentd starts it for each session)",
		run: func(cfg *config.Config, log *slog.Logger, args []string) {
			if err := mcpbus.Main(); err != nil {
				fatal("%v", err)
			}
		}})
	register(&command{name: "team", group: groupWork, usage: teamUsage,
		summary: "start and follow agent teams", run: runTeam})
}

func runTeam(cfg *config.Config, log *slog.Logger, args []string) {
	if len(args) == 0 {
		fmt.Println(teamUsage)
		exit(2)
	}
	switch args[0] {
	case "send", "report", "delegate":
		teamBusCmd(args[0], args[1:])
		return
	}
	base := agentdBase()
	switch args[0] {
	case "start":
		fs := flag.NewFlagSet("team start", flag.ExitOnError)
		template := fs.String("template", "", "single | lead_workers | versions (default: lead_workers with workers, else single)")
		dir := fs.String("dir", ".", "project directory")
		lead := fs.String("lead", "claude", "lead agent")
		leadModel := fs.String("lead-model", "", "lead model")
		leadMode := fs.String("lead-mode", "", "lead mode")
		var workers multiFlag
		fs.Var(&workers, "worker", "worker agent[:model] (repeatable)")
		yes := fs.Bool("yes", false, "approve every permission request")
		_ = fs.Bool("gateway", true, "route the agents through Paddock's gateway (the default; see --direct)")
		direct := fs.Bool("direct", false, "programs other than Claude Code and Codex: their own sign-in, not the quota pool")
		pool := fs.Bool("quotas", false, "send the agents through the quota pool even where an agent's default is direct")
		only := fs.String("only", "", "hold the agents to one vendor's own accounts through the gateway (claude, codex)")
		title := fs.String("title", "", "task title")
		_ = fs.Parse(args[1:])
		wd, _ := os.Getwd()
		if *dir == "." {
			*dir = wd
		}
		req := team.CreateTeamRequest{Title: *title, Description: strings.Join(fs.Args(), " "), Dir: *dir, Template: *template,
			Lead: team.MemberSpec{Agent: *lead, Model: *leadModel, Mode: *leadMode}, AutoApprove: *yes, Direct: *direct, Pool: *pool, Only: *only}
		for _, w := range workers {
			a, m, _ := strings.Cut(w, ":")
			req.Workers = append(req.Workers, team.MemberSpec{Agent: a, Model: m})
		}
		var ts team.TeamStatus
		apiDo("POST", base+"/v1/teams", req, &ts)
		fmt.Printf("team %s (%s), lead session %s\n", ts.ID, ts.Template, ts.Lead)
		fmt.Printf("watch: paddock team watch %s\n", ts.ID)
	case "list", "ls":
		_, flags := parseArgs(args[1:], nil, "json")
		var list []team.TeamStatus
		apiDo("GET", base+"/v1/teams", nil, &list)
		if has(flags, "json") {
			if list == nil {
				list = []team.TeamStatus{}
			}
			printJSON(list)
			return
		}
		for _, t := range list {
			fmt.Printf("%s  %-9s %-13s %d members  %s\n", t.ID, t.State, t.Template, len(t.Members), t.Name)
		}
	case "show", "messages":
		pos, _ := parseArgs(args[1:], nil, "json")
		if len(pos) != 1 {
			usageFail("paddock team %s ID", args[0])
		}
		path := "/v1/teams/" + pos[0]
		if args[0] == "messages" {
			path += "/messages"
		}
		var v any
		apiDo("GET", base+path, nil, &v)
		b, _ := json.MarshalIndent(v, "", "  ")
		fmt.Println(string(b))
	case "watch":
		if len(args) != 2 {
			usageFail("paddock team watch ID")
		}
		res, err := http.Get(base + "/v1/teams/" + args[1] + "/events")
		if err != nil {
			fatal("%v", err)
		}
		defer res.Body.Close()
		buf := make([]byte, 64<<10)
		var line bytes.Buffer
		for {
			n, err := res.Body.Read(buf)
			line.Write(buf[:n])
			for {
				b := line.Bytes()
				i := bytes.IndexByte(b, '\n')
				if i < 0 {
					break
				}
				l := string(b[:i])
				line.Next(i + 1)
				if data, ok := strings.CutPrefix(l, "data: "); ok {
					var e struct {
						Time time.Time       `json:"time"`
						Kind string          `json:"kind"`
						Data json.RawMessage `json:"data"`
					}
					_ = json.Unmarshal([]byte(data), &e)
					d := string(e.Data)
					if len(d) > 300 {
						d = d[:300] + "…"
					}
					fmt.Printf("%s %-11s %s\n", e.Time.Local().Format("15:04:05"), e.Kind, d)
				}
			}
			if err != nil {
				return
			}
		}
	default:
		unknownSub("team", args[0])
	}
}

func apiDo(method, url string, body, out any) {
	var r io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		r = bytes.NewReader(b)
	}
	req, _ := http.NewRequest(method, url, r)
	req.Header.Set("Content-Type", "application/json")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		fatal("%v", err)
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(res.Body)
	if res.StatusCode != http.StatusOK {
		fatal("%s %s: %s", method, url, strings.TrimSpace(string(b)))
	}
	if out != nil {
		if err := json.Unmarshal(b, out); err != nil {
			fatal("%v", err)
		}
	}
}
