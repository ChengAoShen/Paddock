//go:build darwin || linux

package claude

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"golang.org/x/sys/unix"
)

// fakeTUIMain is enough of Claude Code's interactive mode for the driver's
// Save mode, as 2.1.347 behaves: a prompt between two rules, the
// permission mode in the footer (Shift+Tab cycles it), bracketed pastes,
// Enter sends; each turn written to the session's transcript
// (<config>/projects/<folder>/<session>.jsonl) with turn_duration, and the
// hooks of --settings called over HTTP. Each message's first word picks a
// script:
//
//	hello   a text reply
//	run     PreToolUse and PermissionRequest for Bash; it runs only when
//	        allowed, and the reply says the decision
//	mode    the permission mode the footer shows
//	slow    a reply after 1.5s, reading a message queued meanwhile into
//	        its turn
//	wait    nothing until Esc, then "[Request interrupted by user]"
//	sub     an Agent call whose sub-agent writes its own transcript
//	limit   an API error with the plan's limit
//
// FAKE_TUI_FAIL=1 ends it at once; FAKE_IGNORE=<word> leaves a message
// holding the word unsent (Enter does nothing).
func fakeTUIMain() {
	if os.Getenv("FAKE_TUI_FAIL") == "1" {
		fmt.Print("something went wrong\r\n")
		os.Exit(3)
	}
	f := &fakeTUI{mode: "default"}
	for i := 0; i+1 < len(os.Args); i++ {
		switch os.Args[i] {
		case "--session-id", "--resume":
			f.sid = os.Args[i+1]
		case "--permission-mode":
			f.mode = os.Args[i+1]
		case "--settings":
			f.readSettings(os.Args[i+1])
		}
	}
	f.cwd, _ = os.Getwd()
	home := os.Getenv("CLAUDE_CONFIG_DIR")
	if home == "" {
		h, _ := os.UserHomeDir()
		home = filepath.Join(h, ".claude")
	}
	f.dir = filepath.Join(home, "projects", projectDir(f.cwd))
	_ = os.MkdirAll(f.dir, 0o700)
	f.rows = filepath.Join(f.dir, f.sid+".jsonl")
	_ = os.WriteFile(filepath.Join(f.dir, f.sid+".args"), []byte(strings.Join(os.Args[1:], "\n")), 0o600)
	if tio, err := unix.IoctlGetTermios(0, ioctlGet); err == nil {
		tio.Lflag &^= unix.ECHO | unix.ICANON
		tio.Iflag &^= unix.ICRNL
		_ = unix.IoctlSetTermios(0, ioctlSet, tio)
	}
	keys := make(chan string, 64)
	go func() {
		r := bufio.NewReader(os.Stdin)
		var paste strings.Builder
		pasting := false
		for {
			c, err := r.ReadByte()
			if err != nil {
				close(keys)
				return
			}
			switch {
			case c == 0x1b:
				// an escape: a paste's start or end, Shift+Tab, or Esc alone
				time.Sleep(5 * time.Millisecond)
				if r.Buffered() == 0 {
					keys <- "esc"
					continue
				}
				seq := []byte{}
				for r.Buffered() > 0 && len(seq) < 5 {
					b, _ := r.ReadByte()
					seq = append(seq, b)
					if len(seq) == 2 && string(seq) == "[Z" {
						break
					}
				}
				switch string(seq) {
				case "[200~":
					pasting = true
					paste.Reset()
				case "[201~":
					pasting = false
					keys <- "paste:" + paste.String()
				case "[Z":
					keys <- "shift-tab"
				}
			case pasting:
				paste.WriteByte(c)
			case c == '\r':
				keys <- "enter"
			default:
				keys <- "key:" + string(c)
			}
		}
	}()
	f.draw("")
	var typed strings.Builder
	for k := range keys {
		f.mu.Lock()
		switch {
		case k == "shift-tab":
			f.mode = map[string]string{"default": "acceptEdits", "acceptEdits": "plan", "plan": "bypassPermissions",
				"bypassPermissions": "auto", "auto": "default"}[f.mode]
			f.row(map[string]any{"type": "permission-mode", "permissionMode": f.mode})
			f.draw(typed.String())
		case k == "esc":
			f.interrupted = true
		case strings.HasPrefix(k, "paste:"):
			typed.WriteString(strings.TrimPrefix(k, "paste:"))
			f.draw(typed.String())
		case strings.HasPrefix(k, "key:"):
			typed.WriteString(strings.TrimPrefix(k, "key:"))
			f.draw(typed.String())
		case k == "enter":
			line := typed.String()
			if w := os.Getenv("FAKE_IGNORE"); w != "" && strings.Contains(line, w) {
				break
			}
			typed.Reset()
			if f.busy {
				f.queued = append(f.queued, line)
				f.draw("")
				break
			}
			f.busy = true
			f.draw("")
			go func(line string) {
				f.answer(line, keys)
			}(line)
		}
		f.mu.Unlock()
	}
}

type fakeTUI struct {
	sid, cwd, dir, rows string
	hookURL, token      string
	mode                string
	mu                  sync.Mutex
	busy, interrupted   bool
	queued              []string
	turn                int
}

func (f *fakeTUI) readSettings(path string) {
	b, err := os.ReadFile(path)
	if err != nil {
		return
	}
	var s struct {
		Hooks map[string][]struct {
			Hooks []struct {
				URL string `json:"url"`
			} `json:"hooks"`
		} `json:"hooks"`
	}
	_ = json.Unmarshal(b, &s)
	for _, list := range s.Hooks["PermissionRequest"] {
		for _, h := range list.Hooks {
			f.hookURL = h.URL
		}
	}
	f.token = os.Getenv(hookTokenEnv)
}

func (f *fakeTUI) draw(typed string) {
	label := map[string]string{"default": "⏸ manual mode on", "acceptEdits": "⏵⏵ accept edits on", "plan": "⏸ plan mode on",
		"bypassPermissions": "⏵⏵ bypass permissions on", "auto": "⏵⏵ auto mode on"}[f.mode]
	rule := strings.Repeat("─", 80)
	fmt.Print("\x1b[2J\x1b[H" + rule + "\r\n❯ " + typed + "\r\n" + rule + "\r\n  " + label + " · ? for shortcuts\r\n")
}

func (f *fakeTUI) row(v any) {
	b, _ := json.Marshal(v)
	w, _ := os.OpenFile(f.rows, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	w.Write(append(b, '\n'))
	w.Close()
}

// hook calls a hook and returns its answer.
func (f *fakeTUI) hook(event string, fields map[string]any) map[string]any {
	f.mu.Lock()
	in := map[string]any{"hook_event_name": event, "session_id": f.sid, "permission_mode": f.mode}
	f.mu.Unlock()
	for k, v := range fields {
		in[k] = v
	}
	b, _ := json.Marshal(in)
	req, _ := http.NewRequest("POST", f.hookURL, bytes.NewReader(b))
	req.Header.Set("Authorization", "Bearer "+f.token)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil
	}
	defer resp.Body.Close()
	var out map[string]any
	raw, _ := io.ReadAll(resp.Body)
	_ = json.Unmarshal(raw, &out)
	return out
}

func (f *fakeTUI) say(id, text string) {
	f.row(map[string]any{"type": "assistant", "message": map[string]any{"id": id, "model": "fake", "role": "assistant",
		"content":     []any{map[string]any{"type": "text", "text": text}},
		"stop_reason": "end_turn", "usage": map[string]any{"input_tokens": 10, "output_tokens": 5, "cache_read_input_tokens": 100}}})
}

func (f *fakeTUI) answer(line string, keys chan string) {
	f.turn++
	n := f.turn
	f.row(map[string]any{"type": "user", "message": map[string]any{"role": "user", "content": line}})
	word := strings.Fields(line + " _")[0]
	end := func() {
		f.hook("Stop", map[string]any{"stop_hook_active": false})
		f.row(map[string]any{"type": "system", "subtype": "turn_duration", "durationMs": 5})
	}
	switch word {
	case "run":
		in := map[string]any{"command": "pwd"}
		id := fmt.Sprintf("toolu_%d", n)
		f.hook("PreToolUse", map[string]any{"tool_name": "Bash", "tool_input": in, "tool_use_id": id})
		out := f.hook("PermissionRequest", map[string]any{"tool_name": "Bash", "tool_input": in,
			"permission_suggestions": []any{map[string]any{"type": "setMode", "mode": "acceptEdits", "destination": "session"}}})
		dec, _ := out["hookSpecificOutput"].(map[string]any)
		d, _ := dec["decision"].(map[string]any)
		f.row(map[string]any{"type": "assistant", "message": map[string]any{"id": fmt.Sprintf("m%d_a", n), "model": "fake", "role": "assistant",
			"content": []any{map[string]any{"type": "tool_use", "id": id, "name": "Bash", "input": in}}}})
		if d["behavior"] == "allow" {
			f.row(map[string]any{"type": "user", "message": map[string]any{"role": "user",
				"content": []any{map[string]any{"type": "tool_result", "tool_use_id": id, "content": f.cwd}}}})
		} else {
			f.row(map[string]any{"type": "user", "message": map[string]any{"role": "user",
				"content": []any{map[string]any{"type": "tool_result", "tool_use_id": id, "content": fmt.Sprint(d["message"]), "is_error": true}}}})
		}
		f.say(fmt.Sprintf("m%d_b", n), fmt.Sprintf("decision=%v", d["behavior"]))
	case "mode":
		f.mu.Lock()
		mode := f.mode
		f.mu.Unlock()
		f.say(fmt.Sprintf("m%d", n), "mode="+mode)
	case "slow":
		time.Sleep(1500 * time.Millisecond)
		f.mu.Lock()
		got := strings.Join(f.queued, "|")
		f.queued = nil
		f.mu.Unlock()
		f.say(fmt.Sprintf("m%d", n), "queued="+got)
	case "wait":
		for {
			f.mu.Lock()
			stop := f.interrupted
			f.interrupted = false
			f.mu.Unlock()
			if stop {
				break
			}
			time.Sleep(20 * time.Millisecond)
		}
		f.row(map[string]any{"type": "user", "message": map[string]any{"role": "user",
			"content": []any{map[string]any{"type": "text", "text": "[Request interrupted by user]"}}}, "isMeta": true})
		f.idle()
		return
	case "sub":
		id := fmt.Sprintf("toolu_sub%d", n)
		in := map[string]any{"description": "Look", "subagent_type": "Explore", "prompt": "look"}
		f.hook("PreToolUse", map[string]any{"tool_name": "Agent", "tool_input": in, "tool_use_id": id})
		sub := filepath.Join(f.dir, f.sid, "subagents")
		_ = os.MkdirAll(sub, 0o700)
		_ = os.WriteFile(filepath.Join(sub, "agent-a1.meta.json"), []byte(`{"toolUseId":"`+id+`"}`), 0o600)
		sr, _ := json.Marshal(map[string]any{"type": "assistant", "isSidechain": true, "message": map[string]any{"id": "s1", "role": "assistant",
			"content": []any{map[string]any{"type": "text", "text": "sub-agent found it"}}}})
		_ = os.WriteFile(filepath.Join(sub, "agent-a1.jsonl"), append(sr, '\n'), 0o600)
		time.Sleep(300 * time.Millisecond)
		f.row(map[string]any{"type": "assistant", "message": map[string]any{"id": fmt.Sprintf("m%d_a", n), "model": "fake", "role": "assistant",
			"content": []any{map[string]any{"type": "tool_use", "id": id, "name": "Agent", "input": in}}}})
		f.row(map[string]any{"type": "user", "message": map[string]any{"role": "user",
			"content": []any{map[string]any{"type": "tool_result", "tool_use_id": id, "content": "found"}}}})
		f.say(fmt.Sprintf("m%d_b", n), "done")
	case "limit":
		f.row(map[string]any{"type": "assistant", "isApiErrorMessage": true, "error": "rate_limit",
			"apiErrorParams": map[string]any{"rate_limit_info": map[string]any{"status": "rejected", "resetsAt": 4102444800, "rateLimitType": "five_hour"}},
			"message": map[string]any{"id": "x", "model": "<synthetic>", "role": "assistant",
				"content": []any{map[string]any{"type": "text", "text": "You've hit your session limit"}}}})
		f.idle()
		f.hook("Stop", map[string]any{})
		return
	default:
		f.say(fmt.Sprintf("m%d", n), fmt.Sprintf("hello turn=%d said=%q mode=tui", n, line))
	}
	end()
	f.mu.Lock()
	if len(f.queued) > 0 {
		// a message queued after the reply was written: a turn of its own
		next := f.queued[0]
		f.queued = f.queued[1:]
		f.mu.Unlock()
		f.answer(next, keys)
		return
	}
	f.mu.Unlock()
	f.idle()
}

func (f *fakeTUI) idle() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.busy = false
	f.draw("")
}
