package claude

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"paddock/internal/acp"
)

// Reject rules in every mode (0.0.23). In acceptEdits and
// bypassPermissions Claude Code runs what the mode allows without asking
// (no can_use_tool, no PermissionRequest), so a reject rule of Paddock's
// would not be heard. Its PreToolUse hook runs before every tool call, in
// every mode: the driver asks the client there (acp.RuleCheckMethod) and
// denies what a reject rule refuses. Nothing is allowed from here: the
// mode decides the rest.
//
// The -p child gets the hook through a settings file of the session's own
// (0600, in its folder; the person's settings.json is never written),
// given with --settings and merged with the settings the session was
// given; an HTTP hook on a loopback port of the session's own, its token
// only in the child's environment.

// ruleCheck asks the client whether a rule refuses tool call id (name,
// input) before it runs; the message is the agent's when it does.
func (s *session) ruleCheck(ctx context.Context, id, name string, input json.RawMessage) (bool, string) {
	if s.a.conn == nil || s.a.noRuleCheck.Load() || name == "" {
		return false, ""
	}
	if len(input) == 0 || string(input) == "null" {
		input = json.RawMessage("{}")
	}
	if id == "" {
		id = "toolu_paddock_" + randomHex(8)
	}
	tc := s.describe(id, &toolUse{name: name, input: input})
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	var resp acp.RuleCheckResponse
	if err := s.a.conn.Call(ctx, acp.RuleCheckMethod, acp.RuleCheckRequest{SessionID: s.id, ToolCall: tc}, &resp); err != nil {
		if acp.IsCode(err, acp.CodeMethodNotFound) {
			s.a.noRuleCheck.Store(true)
			return false, ""
		}
		if s.rulesReach.Load() {
			// a reject rule could refuse it, and Paddock can't say: refused
			return true, ruleCheckFailed
		}
		return false, ""
	}
	s.rulesReach.Store(resp.Reach || resp.Reject)
	return resp.Reject, resp.Message
}

// ruleCheckFailed is the agent's words for a call refused because Paddock
// couldn't be asked whether a rule refuses it.
const ruleCheckFailed = "Paddock couldn't check this step against the person's reject rules just now, so it is refused. Try it again in a moment."

// preToolDeny is PreToolUse's answer refusing the call.
func preToolDeny(msg string) map[string]any {
	if msg == "" {
		msg = "A Paddock rule refuses this."
	}
	return map[string]any{"hookSpecificOutput": map[string]any{"hookEventName": "PreToolUse",
		"permissionDecision": "deny", "permissionDecisionReason": msg}}
}

// ruleHook is the -p child's PreToolUse hook server.
type ruleHook struct {
	srv   *http.Server
	url   string
	token string
}

// startRuleHook serves the PreToolUse hook of session s on a loopback
// port.
func startRuleHook(s *session) (*ruleHook, error) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}
	h := &ruleHook{token: randomHex(24)}
	path := "/hook/" + randomHex(8)
	h.url = "http://" + ln.Addr().String() + path
	mux := http.NewServeMux()
	mux.HandleFunc(path, func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+h.token {
			http.Error(w, "no", http.StatusForbidden)
			return
		}
		var in struct {
			Event     string          `json:"hook_event_name"`
			Tool      string          `json:"tool_name"`
			Input     json.RawMessage `json:"tool_input"`
			ToolUseID string          `json:"tool_use_id"`
		}
		_ = json.NewDecoder(io.LimitReader(r.Body, 64<<20)).Decode(&in)
		w.Header().Set("Content-Type", "application/json")
		out := map[string]any{}
		if in.Event == "PreToolUse" {
			if no, msg := s.ruleCheck(r.Context(), in.ToolUseID, in.Tool, in.Input); no {
				out = preToolDeny(msg)
			}
		}
		_ = json.NewEncoder(w).Encode(out)
	})
	h.srv = &http.Server{Handler: mux, ReadHeaderTimeout: 10 * time.Second}
	go func() { _ = h.srv.Serve(ln) }()
	return h, nil
}

func (h *ruleHook) close() {
	if h != nil {
		_ = h.srv.Close()
	}
}

// printArgs are the -p arguments with the rule hook's settings file: the
// settings the session was given (dropped from the arguments) merged with
// the PreToolUse hook, written to the session's folder dir. The settings
// are left as they are when they turn hooks off (the session is then
// enforced by Paddock, agentd mustEnforce), when the given settings
// can't be read here (merged they would be lost: Claude Code takes one
// --settings) or the file can't be written.
func printArgs(args []string, dir, url string) []string {
	given := givenSettings(args)
	if given["disableAllHooks"] == true || settingsUnread(args) {
		return args
	}
	f := filepath.Join(dir, "settings-p.json")
	if err := os.WriteFile(f, settingsWithHooks(given, url, map[string]int{"PreToolUse": 30}), 0o600); err != nil {
		return args
	}
	_ = os.Chmod(f, 0o600)
	out := make([]string, 0, len(args)+2)
	for i := 0; i < len(args); i++ {
		if args[i] == "--settings" {
			i++
			continue
		}
		out = append(out, args[i])
	}
	return append(out, "--settings", f)
}

// settingsUnread reports whether args give --settings that can't be read
// as settings here (a file that can't be read, or isn't JSON).
func settingsUnread(args []string) bool {
	for i := 0; i+1 < len(args); i++ {
		if args[i] == "--settings" {
			return givenSettings(args) == nil
		}
	}
	return false
}

// hookTokenEnv names the hook's token in Claude Code's environment.
const hookTokenEnv = "PADDOCK_HOOK_TOKEN"

// givenSettings is the --settings the session was given (a file or JSON),
// as a map; nil when none.
func givenSettings(pargs []string) map[string]any {
	for i := 0; i+1 < len(pargs); i++ {
		if pargs[i] != "--settings" {
			continue
		}
		raw := []byte(pargs[i+1])
		if t := strings.TrimSpace(pargs[i+1]); !strings.HasPrefix(t, "{") {
			b, err := os.ReadFile(t)
			if err != nil {
				return nil
			}
			raw = b
		}
		var m map[string]any
		if json.Unmarshal(raw, &m) == nil {
			return m
		}
	}
	return nil
}

// settingsWithHooks is given with HTTP hooks to url for events (their
// timeouts in seconds), as a settings file's content.
func settingsWithHooks(given map[string]any, url string, events map[string]int) []byte {
	b, _ := json.MarshalIndent(withHooks(given, url, events), "", " ")
	return b
}

// withHooks is a copy of given with an HTTP hook to url, its token from
// the environment, added to each of events' own.
func withHooks(given map[string]any, url string, events map[string]int) map[string]any {
	m := map[string]any{}
	for k, v := range given {
		m[k] = v
	}
	hooks, _ := m["hooks"].(map[string]any)
	if hooks == nil {
		hooks = map[string]any{}
	}
	entry := func(timeout int) map[string]any {
		return map[string]any{"matcher": "", "hooks": []any{map[string]any{"type": "http", "url": url,
			"headers":        map[string]any{"Authorization": "Bearer $" + hookTokenEnv},
			"allowedEnvVars": []any{hookTokenEnv}, "timeout": timeout}}}
	}
	for ev, timeout := range events {
		list, _ := hooks[ev].([]any)
		hooks[ev] = append(list, entry(timeout))
	}
	m["hooks"] = hooks
	return m
}

func randomHex(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}
