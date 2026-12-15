package codex

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"paddock/internal/acp"
	"paddock/internal/proc"
)

// appServer is one `codex app-server` child spoken to over JSON-RPC on its
// stdin/stdout. The ACP layer's Conn doubles as the JSON-RPC client.
type appServer struct {
	cmd    *exec.Cmd
	stdin  io.WriteCloser
	conn   *acp.Conn
	tail   *tailBuffer
	exited chan struct{} // closed once the child has been reaped
	err    error         // why it exited, set before exited closes
}

// startAppServer runs bin with args in dir and initializes it. h serves
// what the app-server sends (notifications, approval requests).
func startAppServer(ctx context.Context, opts Options, dir string, args, env []string, h acp.Handlers) (*appServer, error) {
	cmd := proc.Hide(exec.Command(opts.bin(), args...))
	cmd.Dir = dir
	cmd.Env = append(append(os.Environ(), opts.Env...), env...)
	tail := &tailBuffer{max: 4 << 10}
	var errOut io.Writer = os.Stderr
	if opts.Stderr != nil {
		errOut = opts.Stderr
	}
	cmd.Stderr = io.MultiWriter(errOut, tail)
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("start codex app-server: %w", err)
	}
	p := &appServer{cmd: cmd, stdin: stdin, tail: tail, exited: make(chan struct{})}
	p.conn = acp.NewConn(stdout, stdin, h)
	go func() {
		<-p.conn.Done() // stdout must be drained before Wait
		p.err = cmd.Wait()
		close(p.exited)
	}()
	// The experimental API has the background terminals (tasks.go).
	init := map[string]any{"clientInfo": map[string]any{"name": "paddock", "title": "Paddock", "version": "0.1.0"},
		"capabilities": map[string]any{"experimentalApi": true}}
	if err := p.call(ctx, "initialize", init, nil); err != nil {
		p.close()
		return nil, err
	}
	if err := p.conn.Notify("initialized", map[string]any{}); err != nil {
		p.close()
		return nil, err
	}
	return p, nil
}

// call is conn.Call that reports a dead child with its stderr.
func (p *appServer) call(ctx context.Context, method string, params, out any) error {
	err := p.conn.Call(ctx, method, params, out)
	if err != nil && errors.Is(err, acp.ErrClosed) {
		return p.exitError()
	}
	return err
}

// exitError says that the child is gone, with the end of its stderr.
func (p *appServer) exitError() error {
	select {
	case <-p.exited:
	case <-time.After(2 * time.Second):
	}
	msg := "codex app-server exited"
	select {
	case <-p.exited:
		if p.err != nil {
			msg += ": " + p.err.Error()
		}
	default:
	}
	if t := strings.TrimSpace(p.tail.String()); t != "" {
		msg += "\n" + t
	}
	return &acp.RPCError{Code: acp.CodeInternal, Message: msg}
}

// close ends the child: stdin first so it can exit cleanly, then a kill.
func (p *appServer) close() {
	_ = p.stdin.Close()
	select {
	case <-p.exited:
	case <-time.After(3 * time.Second):
		_ = p.cmd.Process.Kill()
		<-p.exited
	}
}

// tailBuffer keeps the last max bytes written to it.
type tailBuffer struct {
	mu  sync.Mutex
	max int
	b   []byte
}

func (t *tailBuffer) Write(p []byte) (int, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.b = append(t.b, p...)
	if over := len(t.b) - t.max; over > 0 {
		t.b = append(t.b[:0], t.b[over:]...)
	}
	return len(p), nil
}

func (t *tailBuffer) String() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	return string(t.b)
}

// appServerArgs is the app-server command line: Paddock's gateway as the
// OpenAI base URL when set, and the session's MCP servers, both as -c
// config overrides so Codex's own config files stay untouched. The MCP
// servers' env values and HTTP headers are not on the command line, where
// any user's ps shows them (the bus token is one): env is the child's
// environment those values go in, and the overrides only name them (Codex's
// env_vars and env_http_headers). A value whose name another server gives
// a different value stays in the overrides.
func appServerArgs(baseURL string, servers []acp.McpServer) (args, env []string) {
	args = []string{"app-server"}
	if baseURL != "" {
		args = append(args, "-c", "openai_base_url="+tomlString(baseURL))
	}
	given := map[string]string{}
	// byEnv puts vs in the environment, by name; those it can't stay inline.
	byEnv := func(vs []acp.EnvVariable) (named []string, inline []acp.EnvVariable) {
		for _, v := range vs {
			if !envName.MatchString(v.Name) {
				inline = append(inline, v)
				continue
			}
			if old, ok := given[v.Name]; ok && old != v.Value {
				inline = append(inline, v)
				continue
			}
			if _, ok := given[v.Name]; !ok {
				given[v.Name] = v.Value
				env = append(env, v.Name+"="+v.Value)
			}
			named = append(named, v.Name)
		}
		return named, inline
	}
	for i, s := range servers {
		key := "mcp_servers." + mcpKey(s.Name)
		switch {
		case s.Command != "":
			args = append(args, "-c", key+".command="+tomlString(s.Command))
			args = append(args, "-c", key+".args="+tomlArray(s.Args))
			named, inline := byEnv(s.Env)
			if len(named) > 0 {
				args = append(args, "-c", key+".env_vars="+tomlArray(named))
			}
			if len(inline) > 0 {
				args = append(args, "-c", key+".env="+tomlTable(inline))
			}
			if s.Name == "paddock" {
				// Paddock's own tools can wait longer than Codex's 60 s
				// default: the browser waits up to 90 s for the Chrome
				// extension's next check-in (internal/browser/extwake.go).
				args = append(args, "-c", key+".tool_timeout_sec="+strconv.Itoa(paddockToolTimeout))
			}
		case s.URL != "" && s.Type != "sse": // Codex speaks streamable HTTP, not SSE
			args = append(args, "-c", key+".url="+tomlString(s.URL))
			if len(s.Headers) > 0 {
				// each header's value in a variable of its own: a header's
				// name is no variable's
				refs := make([]acp.EnvVariable, len(s.Headers))
				for j, h := range s.Headers {
					v := fmt.Sprintf("PADDOCK_MCP_HEADER_%d_%d", i, j)
					env = append(env, v+"="+h.Value)
					refs[j] = acp.EnvVariable{Name: h.Name, Value: v}
				}
				args = append(args, "-c", key+".env_http_headers="+tomlTable(refs))
			}
		default:
			fmt.Fprintf(os.Stderr, "codex: skipping MCP server %q: unsupported transport %q\n", s.Name, s.Type)
		}
	}
	return args, env
}

// envName is a name an environment variable can have everywhere.
var envName = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

var unsafeKey = regexp.MustCompile(`[^A-Za-z0-9_-]`)

// mcpKey makes an MCP server name usable as one segment of a dotted -c
// key, which Codex splits on dots without TOML quoting.
// paddockToolTimeout is the tool timeout, in seconds, Codex gets for
// Paddock's own MCP server.
const paddockToolTimeout = 180

func mcpKey(name string) string {
	if k := unsafeKey.ReplaceAllString(name, "_"); k != "" {
		return k
	}
	return "mcp"
}

// tomlString quotes s as a TOML basic string; JSON's escapes are a subset
// of TOML's.
func tomlString(s string) string {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(s)
	return strings.TrimSuffix(b.String(), "\n")
}

func tomlArray(ss []string) string {
	q := make([]string, len(ss))
	for i, s := range ss {
		q[i] = tomlString(s)
	}
	return "[" + strings.Join(q, ", ") + "]"
}

// tomlTable is an inline table of string values, keys sorted.
func tomlTable(vs []acp.EnvVariable) string {
	vs = append([]acp.EnvVariable(nil), vs...)
	sort.Slice(vs, func(i, j int) bool { return vs[i].Name < vs[j].Name })
	q := make([]string, len(vs))
	for i, v := range vs {
		q[i] = tomlString(v.Name) + " = " + tomlString(v.Value)
	}
	return "{" + strings.Join(q, ", ") + "}"
}
