package workflow

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

// checkStop evaluates a loop's stop condition after an iteration.
func (e *Engine) checkStop(ctx context.Context, c StopCondition, goal, session string, t Turn) (bool, string, error) {
	switch c.Kind {
	case StopReport:
		status, sum := e.rt.Report(session)
		if status == "done" {
			return true, firstNonEmpty(sum, "the agent reported done"), nil
		}
		if status == "" {
			return false, "the agent did not report done yet. Its last message:\n" + truncate(t.Text, 2000), nil
		}
		return false, fmt.Sprintf("the agent reported %s: %s", status, sum), nil
	case StopCommand, StopTests:
		cmd := c.Command
		dir := e.rt.Dir(session)
		if cmd == "" {
			cmd = DetectTests(dir)
			if cmd == "" {
				return false, "", errors.New("no test command found (set stop.command)")
			}
		}
		to := c.Timeout.D()
		if to <= 0 {
			to = 10 * time.Minute
		}
		out, code, err := Shell(ctx, dir, cmd, to)
		if err != nil {
			return false, "", err
		}
		if code == 0 {
			return true, "`" + cmd + "` passed", nil
		}
		return false, fmt.Sprintf("`%s` exited %d:\n%s", cmd, code, tail(out, 3000)), nil
	case StopJudge:
		return e.judge(ctx, c, goal, session, t)
	}
	return false, "", fmt.Errorf("unknown stop condition %q", c.Kind)
}

// Shell runs a command line in dir (sh -c; cmd /c on Windows) and returns
// its combined output (the last 64 KiB) and exit code.
func Shell(ctx context.Context, dir, line string, timeout time.Duration) (string, int, error) {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	var cmd *exec.Cmd
	if runtime.GOOS == "windows" {
		cmd = exec.CommandContext(ctx, "cmd", "/c", line)
	} else {
		cmd = exec.CommandContext(ctx, "sh", "-c", line)
	}
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "PADDOCK_WORKFLOW=1", "CI=1")
	cmd.WaitDelay = 5 * time.Second
	var buf tailBuffer
	buf.max = 64 << 10
	cmd.Stdout, cmd.Stderr = &buf, &buf
	err := cmd.Run()
	if ctx.Err() == context.DeadlineExceeded {
		return buf.String(), -1, fmt.Errorf("`%s` timed out after %s", line, timeout)
	}
	if err != nil {
		var ee *exec.ExitError
		if errors.As(err, &ee) {
			return buf.String(), ee.ExitCode(), nil
		}
		if ctx.Err() != nil {
			return buf.String(), -1, ctx.Err()
		}
		return buf.String(), -1, err
	}
	return buf.String(), 0, nil
}

// tailBuffer keeps the last max bytes written.
type tailBuffer struct {
	b   []byte
	max int
}

func (t *tailBuffer) Write(p []byte) (int, error) {
	t.b = append(t.b, p...)
	if len(t.b) > t.max {
		t.b = append(t.b[:0:0], t.b[len(t.b)-t.max:]...)
	}
	return len(p), nil
}

func (t *tailBuffer) String() string { return string(t.b) }

func tail(s string, n int) string {
	if len(s) > n {
		return "…" + s[len(s)-n:]
	}
	return s
}

// DetectTests guesses the project's test command from its files.
func DetectTests(dir string) string {
	has := func(name string) bool { _, err := os.Stat(filepath.Join(dir, name)); return err == nil }
	switch {
	case has("go.mod"):
		return "go test ./..."
	case has("Cargo.toml"):
		return "cargo test"
	case has("package.json"):
		return "npm test --silent"
	case has("pyproject.toml"), has("pytest.ini"), has("setup.py"), has("tox.ini"):
		return "python -m pytest -q"
	case has("Makefile"):
		if b, err := os.ReadFile(filepath.Join(dir, "Makefile")); err == nil && bytes.Contains(b, []byte("\ntest:")) {
			return "make test"
		}
	}
	return ""
}

// judge asks a model through the gateway whether the goal is met.
func (e *Engine) judge(ctx context.Context, c StopCondition, goal, session string, t Turn) (bool, string, error) {
	if e.opts.Gateway == "" {
		return false, "", errors.New("the judge needs Paddock's gateway")
	}
	model := firstNonEmpty(c.Model, e.opts.JudgeModel, os.Getenv("PADDOCK_JUDGE_MODEL"))
	if model == "" {
		model = e.pickModel(ctx)
	}
	if model == "" {
		return false, "", errors.New("no judge model available through the gateway")
	}
	dir := e.rt.Dir(session)
	var changes string
	if dir != "" {
		st, _, _ := Shell(ctx, dir, "git status --short && git diff --stat HEAD", 30*time.Second)
		changes = tail(st, 4000)
	}
	user := "Goal:\n" + goal + "\n\n"
	if c.Criteria != "" {
		user += "Done when:\n" + c.Criteria + "\n\n"
	}
	user += "The agent's last message:\n" + tail(t.Text, 8000) + "\n\nChanged files:\n" + firstNonEmpty(changes, "(none reported)")
	system := "You judge whether a coding agent has fully achieved a goal. Reply with DONE or CONTINUE on the first line, then one short paragraph: why, and what is still missing."
	body, _ := json.Marshal(map[string]any{"model": model, "max_tokens": 600, "stream": false, "system": system,
		"messages": []any{map[string]any{"role": "user", "content": user}}})
	req, err := http.NewRequestWithContext(ctx, "POST", strings.TrimRight(e.opts.Gateway, "/")+"/v1/messages", bytes.NewReader(body))
	if err != nil {
		return false, "", err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("anthropic-version", "2023-06-01")
	req.Header.Set("x-paddock-agent", "paddock-workflow-judge")
	if session != "" {
		req.Header.Set("x-paddock-session", session)
	}
	res, err := e.opts.HTTP.Do(req)
	if err != nil {
		return false, "", fmt.Errorf("gateway: %w", err)
	}
	defer res.Body.Close()
	rb, _ := io.ReadAll(io.LimitReader(res.Body, 4<<20))
	if res.StatusCode != http.StatusOK {
		return false, "", fmt.Errorf("gateway %s: %s", res.Status, truncate(string(rb), 300))
	}
	var out struct {
		Content []struct {
			Type, Text string
		} `json:"content"`
	}
	if err := json.Unmarshal(rb, &out); err != nil {
		return false, "", err
	}
	var text strings.Builder
	for _, b := range out.Content {
		if b.Type == "text" {
			text.WriteString(b.Text)
		}
	}
	verdict := strings.ToUpper(strings.TrimLeft(text.String(), " \n\t*#`"))
	met := strings.HasPrefix(verdict, "DONE") || strings.HasPrefix(verdict, "YES")
	return met, "judge (" + model + "): " + strings.TrimSpace(text.String()), nil
}

// pickModel chooses a capable model from the gateway's list.
func (e *Engine) pickModel(ctx context.Context) string {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, "GET", strings.TrimRight(e.opts.Gateway, "/")+"/v1/models", nil)
	res, err := e.opts.HTTP.Do(req)
	if err != nil {
		return ""
	}
	defer res.Body.Close()
	var list struct {
		Data []struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	if json.NewDecoder(res.Body).Decode(&list) != nil || len(list.Data) == 0 {
		return ""
	}
	for _, hint := range []string{"sonnet", "sol", "gpt-5", "gpt-6", "pro"} {
		for _, m := range list.Data {
			if strings.Contains(strings.ToLower(m.ID), hint) && !strings.HasPrefix(m.ID, "group/") {
				return m.ID
			}
		}
	}
	return list.Data[0].ID
}
