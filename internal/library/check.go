package library

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"paddock/internal/proc"
	"sync"
	"time"
)

// checkTimeout bounds the start of a server being checked.
var checkTimeout = 15 * time.Second

// checkServers: imports start stdio servers to check them (the package's
// tests turn it off: their servers are made up).
var checkServers = true

// checkPlan starts each stdio server the plan adds or replaces, all at
// once, and notes the tools it lists or why it could not be started.
func checkPlan(ctx context.Context, p *Plan) {
	if !checkServers {
		return
	}
	var wg sync.WaitGroup
	for i := range p.MCP {
		it := &p.MCP[i]
		if (it.Action != Add && it.Action != Replace) || it.Server.remote() {
			continue
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			tools, err := checkStdio(ctx, it.Server)
			if err != nil {
				it.CheckError = err.Error()
				return
			}
			it.Tools = tools
		}()
	}
	wg.Wait()
}

// checkStdio starts a stdio server the way an agent would, asks it to
// initialize and to list its tools, and stops it: what it offers, before
// it is saved. ${VAR} references take this machine's environment. Its
// output other than the answers, and its environment, are never logged or
// returned (they may hold keys).
func checkStdio(ctx context.Context, s Server) ([]string, error) {
	if s.Command == "" {
		return nil, errors.New("no command")
	}
	ctx, cancel := context.WithTimeout(ctx, checkTimeout)
	defer cancel()
	cmd := proc.Hide(exec.CommandContext(ctx, s.Command, s.Args...))
	cmd.Env = os.Environ()
	for k, v := range s.Env {
		cmd.Env = append(cmd.Env, k+"="+os.Expand(v, os.Getenv))
	}
	cmd.Stderr = io.Discard
	cmd.WaitDelay = time.Second
	in, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("it does not start: %s", shortErr(err))
	}
	defer func() {
		in.Close()
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
	}()
	lines := make(chan []byte)
	go func() {
		defer close(lines)
		sc := bufio.NewScanner(out)
		sc.Buffer(make([]byte, 1<<20), 16<<20)
		for sc.Scan() {
			select {
			case lines <- append([]byte(nil), sc.Bytes()...):
			case <-ctx.Done():
				return
			}
		}
	}()
	send := func(v any) {
		b, _ := json.Marshal(v)
		_, _ = in.Write(append(b, '\n'))
	}
	answer := func(id int) (json.RawMessage, error) {
		for {
			select {
			case <-ctx.Done():
				return nil, errors.New("it did not answer within " + checkTimeout.String())
			case l, ok := <-lines:
				if !ok {
					return nil, errors.New("it exited before answering")
				}
				var m struct {
					ID     *int            `json:"id"`
					Result json.RawMessage `json:"result"`
					Error  *struct {
						Message string `json:"message"`
					} `json:"error"`
				}
				if json.Unmarshal(l, &m) != nil || m.ID == nil || *m.ID != id {
					continue // a log line or a notification
				}
				if m.Error != nil {
					return nil, errors.New(m.Error.Message)
				}
				return m.Result, nil
			}
		}
	}
	send(map[string]any{"jsonrpc": "2.0", "id": 1, "method": "initialize", "params": map[string]any{
		"protocolVersion": "2025-06-18", "capabilities": map[string]any{}, "clientInfo": map[string]any{"name": "paddock-library", "version": "1"}}})
	if _, err := answer(1); err != nil {
		return nil, fmt.Errorf("initialize: %w", err)
	}
	send(map[string]any{"jsonrpc": "2.0", "method": "notifications/initialized"})
	send(map[string]any{"jsonrpc": "2.0", "id": 2, "method": "tools/list"})
	res, err := answer(2)
	if err != nil {
		return nil, fmt.Errorf("tools/list: %w", err)
	}
	var tl struct {
		Tools []struct {
			Name string `json:"name"`
		} `json:"tools"`
	}
	if err := json.Unmarshal(res, &tl); err != nil {
		return nil, fmt.Errorf("tools/list: %w", err)
	}
	names := make([]string, 0, len(tl.Tools))
	for _, t := range tl.Tools {
		names = append(names, t.Name)
	}
	return names, nil
}
