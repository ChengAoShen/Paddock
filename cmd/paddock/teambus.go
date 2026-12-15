package main

// paddock team send|report|delegate: the paddock MCP server's team tools
// for a program that cannot use MCP servers. They make the same call the
// MCP server makes (POST /v1/bus/call, internal/mcpbus), as the
// conversation they run in: agentd gives every agent PADDOCK_AGENTD,
// PADDOCK_SESSION and PADDOCK_BUS_TOKEN.

import (
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"

	"paddock/internal/mcpbus"
)

// busEnv is the conversation this process runs in, from its environment.
func busEnv() (base, session, token string) {
	base, session, token = os.Getenv(mcpbus.EnvURL), os.Getenv(mcpbus.EnvSession), os.Getenv(mcpbus.EnvToken)
	if base == "" || session == "" || token == "" {
		fatal("paddock team %s works inside a Paddock conversation (it needs %s, %s and %s)", "send|report|delegate", mcpbus.EnvURL, mcpbus.EnvSession, mcpbus.EnvToken)
	}
	return strings.TrimRight(base, "/"), session, token
}

// busCall runs one of the paddock MCP server's tools as this conversation.
func busCall(tool string, args map[string]any) (string, bool) {
	base, session, token := busEnv()
	body, _ := json.Marshal(map[string]any{"tool": tool, "arguments": args})
	req, err := http.NewRequest("POST", base+"/v1/bus/call", bytes.NewReader(body))
	if err != nil {
		fatal("%v", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("X-Paddock-Session", session)
	res, err := (&http.Client{Timeout: 10 * time.Minute}).Do(req)
	if err != nil {
		fatal("the agent service is not answering at %s: %v", base, err)
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(res.Body, 16<<20))
	if res.StatusCode != http.StatusOK {
		var e struct {
			Error string `json:"error"`
		}
		if json.Unmarshal(b, &e) == nil && e.Error != "" {
			fatal("%s", e.Error)
		}
		fatal("%s: %s", res.Status, strings.TrimSpace(string(b)))
	}
	var r mcpbus.Result
	if err := json.Unmarshal(b, &r); err != nil {
		fatal("%v", err)
	}
	return r.Joined(), r.IsError
}

func teamBusCmd(cmd string, args []string) {
	fs := flag.NewFlagSet("team "+cmd, flag.ExitOnError)
	var files, deliverables, attach multiFlag
	var call map[string]any
	var tool string
	switch cmd {
	case "send":
		fs.Var(&attach, "attach", "a file in your working directory to attach (repeatable)")
		_ = fs.Parse(args)
		if fs.NArg() < 2 {
			usageFail(`paddock team send [--attach FILE]… TO "text"`)
		}
		tool = "send_message"
		call = map[string]any{"to": fs.Arg(0), "text": strings.Join(fs.Args()[1:], " ")}
		if len(attach) > 0 {
			call["attachments"] = []string(attach)
		}
	case "report":
		task := fs.String("task", "", "the task's id")
		status := fs.String("status", "", "done | failed | stuck | working")
		fs.Var(&files, "file", "a file you changed (repeatable)")
		fs.Var(&deliverables, "deliverable", "a file or URL you made (repeatable)")
		_ = fs.Parse(args)
		switch *status {
		case "done", "failed", "stuck", "working":
		default:
			usageFail(`paddock team report --status done|failed|stuck|working [--task ID] "summary"`)
		}
		if fs.NArg() == 0 {
			usageFail(`paddock team report --status done|failed|stuck|working [--task ID] "summary"`)
		}
		tool = "report"
		call = map[string]any{"status": *status, "summary": strings.Join(fs.Args(), " ")}
		if *task != "" {
			call["task_id"] = *task
		}
		if len(files) > 0 {
			call["files"] = []string(files)
		}
		if len(deliverables) > 0 {
			call["deliverables"] = []string(deliverables)
		}
	case "delegate":
		to := fs.String("to", "", "a teammate's name or session id")
		agent := fs.String("agent", "", "a new agent's program (claude, codex, …)")
		model := fs.String("model", "", "its model")
		name := fs.String("name", "", "a new teammate's role name")
		mode := fs.String("mode", "", "plan | ask | edit | auto | bypass")
		_ = fs.Parse(args)
		if fs.NArg() == 0 {
			usageFail(`paddock team delegate [--to NAME] [--agent A] [--model M] [--name ROLE] "task"`)
		}
		tool = "delegate"
		call = map[string]any{"task": strings.Join(fs.Args(), " ")}
		for k, v := range map[string]string{"to": *to, "agent": *agent, "model": *model, "name": *name, "mode": *mode} {
			if v != "" {
				call[k] = v
			}
		}
	}
	text, failed := busCall(tool, call)
	if failed {
		fatal("%s", text)
	}
	if text != "" {
		fmt.Println(text)
	}
}
