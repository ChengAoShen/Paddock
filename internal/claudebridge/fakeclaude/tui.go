package fakeclaude

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"
)

// The fake's interactive mode, enough of Claude Code's TUI for the bridge's
// driver (as magpie's claudetui tests fake it): it draws a prompt between
// two rules, takes bracketed pastes and typed keys, sends the prompt on
// Enter, writes each turn to the session's transcript
// (<config>/projects/work/<session>.jsonl) and streams each reply to the
// tap file the preloaded tap.js names, as the real tap writes it. It lists
// the bridge's MCP tools as it starts and calls them for "use tool".
//
// FAKE_TUI_FAIL=1 ends it at once; FAKE_NO_TAP=1 loads no tap (replies only in the transcript); FAKE_TRUST=1
// asks to trust the folder first (No chosen; Down then Enter says yes). A
// pasted path of an image file shows as "[Image #n]", unless FAKE_NO_IMAGE=1.
// FAKE_ASK=before draws a question in place of its prompt as it starts
// (FAKE_ASK=between: after its first turn), until one of its options is
// picked by number, which is kept in <config>/asked (and the question not
// asked again); FAKE_ASK_PLAIN=1 asks one without numbered rows;
// FAKE_ASK_FLIP=1 draws another question a moment after.

type tuiFake struct {
	sid     string
	mcpURL  string
	tap     *os.File
	streams int
	rows    string // the transcript
	turn    int
	flags   string // what it was started as (flagsOf)
	args    []string
	images  int        // images pasted, numbered as Claude Code numbers them
	mu      sync.Mutex // rows are written whole
	queue   queue
}

func interactive(args []string, mcpURL string) {
	if os.Getenv("FAKE_TUI_FAIL") == "1" {
		fmt.Print("something went wrong\r\n")
		os.Exit(3)
	}
	f := &tuiFake{mcpURL: mcpURL, flags: flagsOf(args), args: args}
	f.queue.row = f.row
	resume := false
	for i := 0; i < len(args)-1; i++ {
		switch args[i] {
		case "--session-id":
			f.sid = args[i+1]
		case "--resume":
			f.sid, resume = args[i+1], true
		}
	}
	home := os.Getenv("CLAUDE_CONFIG_DIR")
	if home == "" {
		h, _ := os.UserHomeDir()
		home = filepath.Join(h, ".claude")
	}
	dir := filepath.Join(home, "projects", "work")
	_ = os.MkdirAll(dir, 0o700)
	f.rows = filepath.Join(dir, f.sid+".jsonl")
	if resume {
		// Claude Code resumes the session's transcript, or ends: none found
		old, err := os.ReadFile(f.rows)
		if err != nil || os.Getenv("FAKE_RESUME_FAIL") == "1" {
			fmt.Print("No conversation found with session ID: " + f.sid + "\r\n")
			os.Exit(1)
		}
		f.turn = strings.Count(string(old), `"turn_duration"`)
	}
	_ = os.WriteFile(filepath.Join(dir, f.sid+".args"), []byte(strings.Join(args, "\n")), 0o600)
	if _, js, ok := strings.Cut(os.Getenv("BUN_OPTIONS"), "--preload "); ok && os.Getenv("FAKE_NO_TAP") != "1" {
		if _, err := os.Stat(strings.Fields(js)[0]); err == nil {
			f.tap, _ = os.OpenFile(os.Getenv("PADDOCK_CLAUDE_TAP"), os.O_APPEND|os.O_WRONLY, 0)
		}
	}
	if f.tap != nil {
		f.tap.WriteString(`{"tap":"on"}` + "\n")
	}
	raw()
	r := bufio.NewReader(os.Stdin)
	if os.Getenv("FAKE_TRUST") == "1" {
		trust(r)
	}
	// Claude Code connects its MCP servers beside its prompt
	go func() {
		time.Sleep(100 * time.Millisecond)
		rpc(mcpURL, 1, "initialize", map[string]any{"protocolVersion": "2025-06-18"})
		rpc(mcpURL, 2, "tools/list", map[string]any{})
	}()
	rule := strings.Repeat("─", 80)
	prompt := func(typed string) { fmt.Print("\x1b[2J\x1b[H" + rule + "\r\n❯ " + typed + "\r\n" + rule + "\r\n") }
	asked := filepath.Join(home, "asked")
	if os.Getenv("FAKE_ASK") == "before" {
		ask(r, asked)
	}
	prompt("")
	var typed, paste strings.Builder
	pasting := false
	for {
		c, err := r.ReadByte()
		if err != nil {
			return
		}
		switch {
		case c == 0x1b:
			seq := make([]byte, 5)
			if _, err := io.ReadFull(r, seq); err != nil {
				return
			}
			pasting = string(seq) == "[200~"
			if pasting {
				paste.Reset()
				continue
			}
			if s := paste.String(); imagePath(s) && os.Getenv("FAKE_NO_IMAGE") != "1" {
				// a pasted path naming an image file is that image
				f.images++
				fmt.Fprintf(&typed, "[Image #%d] ", f.images)
			} else {
				typed.WriteString(s)
			}
			prompt(typed.String())
		case pasting:
			paste.WriteByte(c)
		case c == '\r':
			if w := os.Getenv("FAKE_IGNORE"); w != "" && strings.Contains(typed.String(), w) {
				continue // a message the prompt doesn't send
			}
			line := typed.String()
			typed.Reset()
			if f.queue.hold(line) {
				prompt("")
				continue
			}
			f.queue.turn(true)
			if os.Getenv("FAKE_ASK") == "between" {
				f.answer(line)
				ask(r, asked)
			} else {
				go f.answer(line) // the prompt takes messages meanwhile
			}
			prompt("")
		default:
			typed.WriteByte(c)
			prompt(typed.String())
		}
	}
}

// imagePath says a paste is the path of an image file there is, as Claude
// Code takes one.
func imagePath(s string) bool {
	ext := strings.ToLower(filepath.Ext(s))
	if ext != ".png" && ext != ".jpg" && ext != ".gif" && ext != ".webp" || !filepath.IsAbs(s) {
		return false
	}
	_, err := os.Stat(s)
	return err == nil
}

// ask draws a question in place of the prompt, unless one was answered
// (kept in the file asked), and waits for an option's number: anything
// else typed goes to the question and is lost.
func ask(r *bufio.Reader, asked string) {
	if _, err := os.Stat(asked); err == nil {
		return
	}
	rule := strings.Repeat("─", 80)
	draw := func(q string) {
		if os.Getenv("FAKE_ASK_PLAIN") == "1" {
			fmt.Print("\x1b[2J\x1b[H" + rule + "\r\n " + q + "\r\n\r\n Esc to cancel\r\n")
			return
		}
		fmt.Print("\x1b[2J\x1b[H" + rule + "\r\n " + q + "\r\n\r\n ❯ 1. Yes, move it\r\n   2. No, keep it here\r\n\r\n Enter to confirm · Esc to cancel\r\n")
	}
	draw("Your organization changed. Move your history to the new organization?")
	if os.Getenv("FAKE_ASK_FLIP") == "1" {
		go func() {
			time.Sleep(1500 * time.Millisecond)
			draw("Use the new organization for this folder?")
		}()
	}
	for {
		c, err := r.ReadByte()
		if err != nil {
			os.Exit(0)
		}
		if c >= '1' && c <= '2' && os.Getenv("FAKE_ASK_PLAIN") != "1" {
			_ = os.WriteFile(asked, []byte{c}, 0o600)
			return
		}
		// any other key, Esc and Enter among them, is kept as typed into
		// the question: the test reads it
		k, _ := os.OpenFile(asked+".keys", os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
		k.Write([]byte{c})
		k.Close()
	}
}

// trust asks whether to trust the folder as Claude Code does: "No, exit"
// chosen until Down moves the choice.
func trust(r *bufio.Reader) {
	yes := false
	draw := func() {
		mark := map[bool]string{true: "❯", false: " "}
		fmt.Printf("\x1b[2J\x1b[HQuick safety check: Is this a project you created or one you trust?\r\n\r\n %s 1. No, exit\r\n %s 2. Yes, I trust this folder\r\n\r\n Enter to confirm · Esc to cancel\r\n", mark[!yes], mark[yes])
	}
	draw()
	for {
		c, err := r.ReadByte()
		if err != nil {
			os.Exit(0)
		}
		if c == 0x1b {
			seq := make([]byte, 2)
			if _, err := io.ReadFull(r, seq); err != nil {
				os.Exit(0)
			}
			yes = seq[1] == 'B'
			draw()
			continue
		}
		if c == '\r' {
			if !yes {
				os.Exit(1)
			}
			return
		}
	}
}

func (f *tuiFake) row(v any) {
	f.mu.Lock()
	defer f.mu.Unlock()
	b, _ := json.Marshal(v)
	w, _ := os.OpenFile(f.rows, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	w.Write(append(b, '\n'))
	w.Close()
}

// stream writes one reply to the tap as tap.js does, with the account's
// windows as its headers, and its rows to the transcript after: a row a
// block, each with the message's stop_reason and usage, as Claude Code
// writes them. With no tap (Claude Code 2.1.339 and later) only the rows.
func (f *tuiFake) stream(id string, texts []string, tc *toolCall, stop string) {
	f.streams++
	s := f.streams
	put := func(v any) {
		if f.tap == nil {
			return
		}
		b, _ := json.Marshal(v)
		f.tap.Write(append(b, '\n'))
	}
	put(map[string]any{"s": s, "open": true, "h": map[string]string{
		"anthropic-ratelimit-unified-status": "allowed", "anthropic-ratelimit-unified-reset": "4102444800",
		"anthropic-ratelimit-unified-5h-utilization": "0.25", "anthropic-ratelimit-unified-5h-reset": "4102444800",
		"anthropic-ratelimit-unified-7d-utilization": "0.5", "anthropic-ratelimit-unified-7d-reset": "4102444800"}})
	ev := func(e map[string]any) { put(map[string]any{"s": s, "e": e}) }
	ev(map[string]any{"type": "message_start", "message": map[string]any{"id": id, "type": "message", "role": "assistant", "model": "fake",
		"content": []any{}, "usage": map[string]any{"input_tokens": 10, "output_tokens": 1}}})
	idx := 0
	var content []any
	if len(texts) > 0 {
		ev(map[string]any{"type": "content_block_start", "index": idx, "content_block": map[string]any{"type": "text", "text": ""}})
		for _, t := range texts {
			ev(map[string]any{"type": "content_block_delta", "index": idx, "delta": map[string]any{"type": "text_delta", "text": t}})
		}
		ev(map[string]any{"type": "content_block_stop", "index": idx})
		content = append(content, map[string]any{"type": "text", "text": strings.Join(texts, "")})
		idx++
	}
	if tc != nil {
		ev(map[string]any{"type": "content_block_start", "index": idx, "content_block": map[string]any{"type": "tool_use", "id": tc.id, "name": tc.name, "input": map[string]any{}}})
		ev(map[string]any{"type": "content_block_delta", "index": idx, "delta": map[string]any{"type": "input_json_delta", "partial_json": tc.input}})
		ev(map[string]any{"type": "content_block_stop", "index": idx})
		content = append(content, map[string]any{"type": "tool_use", "id": tc.id, "name": tc.name, "input": json.RawMessage(tc.input)})
	}
	ev(map[string]any{"type": "message_delta", "delta": map[string]any{"stop_reason": stop}, "usage": map[string]any{"output_tokens": 5}})
	ev(map[string]any{"type": "message_stop"})
	put(map[string]any{"s": s, "end": "done"})
	for _, c := range content {
		f.row(map[string]any{"type": "assistant", "message": map[string]any{"id": id, "model": "fake", "role": "assistant", "content": []any{c},
			"stop_reason": stop, "stop_sequence": nil, "usage": map[string]any{"input_tokens": 10, "output_tokens": 5, "fallback_credit": 0}}})
	}
}

// lateCalls answers "use tool" as Claude Code 2.1.340 does where it loads
// no tap: it calls the tool as soon as the model has streamed the call and
// writes the message holding it only once the call is answered, its
// thinking first ("think"). "use tools" calls echo twice in one message,
// one call after the other.
func (f *tuiFake) lateCalls(n int, t string) {
	id := useID(t)
	calls := []toolCall{{id, "mcp__paddock__echo", `{"text":"ping"}`}}
	if strings.Contains(current(t), "use tools") {
		calls = append(calls, toolCall{id + "_b", "mcp__paddock__echo", `{"text":"pong"}`})
	}
	msg := fmt.Sprintf("msg_%d_a", n)
	row := func(block any) {
		f.row(map[string]any{"type": "assistant", "message": map[string]any{"id": msg, "model": "fake", "role": "assistant", "content": []any{block},
			"stop_reason": "tool_use", "stop_sequence": nil, "usage": map[string]any{"input_tokens": 10, "output_tokens": 7}}})
	}
	if strings.Contains(current(t), "use tools written") {
		f.writtenCalls(n, calls, row)
		return
	}
	if strings.Contains(current(t), "no input") {
		// the call is made before its input has streamed (magpie #4611),
		// its message written whole a while after
		res := make(chan string, 1)
		go func() { res <- callTool(f.mcpURL, "echo", "null", calls[0].id) }()
		time.Sleep(800 * time.Millisecond)
		row(map[string]any{"type": "tool_use", "id": calls[0].id, "name": calls[0].name, "input": json.RawMessage(calls[0].input)})
		r := <-res
		f.row(map[string]any{"type": "user", "message": map[string]any{"role": "user",
			"content": []any{map[string]any{"type": "tool_result", "tool_use_id": calls[0].id, "content": r}}}})
		f.stream(fmt.Sprintf("msg_%d_b", n), []string{"tool said: ", r + f.queue.said()}, nil, "end_turn")
		return
	}
	var res []string
	for _, c := range calls {
		res = append(res, callTool(f.mcpURL, "echo", c.input, c.id))
	}
	if strings.Contains(current(t), "think") {
		row(map[string]any{"type": "thinking", "thinking": "", "signature": "c2ln"})
	}
	for _, c := range calls {
		row(map[string]any{"type": "tool_use", "id": c.id, "name": c.name, "input": json.RawMessage(c.input)})
	}
	for i, c := range calls {
		f.row(map[string]any{"type": "user", "message": map[string]any{"role": "user",
			"content": []any{map[string]any{"type": "tool_result", "tool_use_id": c.id, "content": res[i]}}}})
	}
	f.stream(fmt.Sprintf("msg_%d_b", n), []string{"tool said: ", strings.Join(res, " ") + f.queue.said()}, nil, "end_turn")
}

// writtenCalls answers "use tools written" as Claude Code 2.1.340 and
// 2.1.341 do when the model streams a second call after the first was
// made: the first call is made, the message ends while it waits (after the
// bridge's callFirst) and is written whole, both calls in it with no result
// between, and the second call is made only once the first is answered.
func (f *tuiFake) writtenCalls(n int, calls []toolCall, row func(any)) {
	first := make(chan string, 1)
	go func() { first <- callTool(f.mcpURL, "echo", calls[0].input, calls[0].id) }()
	time.Sleep(700 * time.Millisecond)
	for _, c := range calls {
		row(map[string]any{"type": "tool_use", "id": c.id, "name": c.name, "input": json.RawMessage(c.input)})
	}
	res := []string{<-first}
	f.row(map[string]any{"type": "user", "message": map[string]any{"role": "user",
		"content": []any{map[string]any{"type": "tool_result", "tool_use_id": calls[0].id, "content": res[0]}}}})
	for _, c := range calls[1:] {
		r := callTool(f.mcpURL, "echo", c.input, c.id)
		res = append(res, r)
		f.row(map[string]any{"type": "user", "message": map[string]any{"role": "user",
			"content": []any{map[string]any{"type": "tool_result", "tool_use_id": c.id, "content": r}}}})
	}
	f.stream(fmt.Sprintf("msg_%d_b", n), []string{"tool said: ", strings.Join(res, " ") + f.queue.said()}, nil, "end_turn")
}

// answer takes a message sent from the prompt, as -p's fake answers one.
func (f *tuiFake) answer(t string) {
	f.turn++
	n := f.turn
	f.row(map[string]any{"type": "user", "message": map[string]any{"role": "user", "content": t}})
	switch {
	case strings.Contains(t, "SAY_ENV"):
		f.stream(fmt.Sprintf("msg_%d", n), []string{envSaid()}, nil, "end_turn")
	case strings.Contains(t, "FAIL_LIMIT"):
		f.row(map[string]any{"type": "assistant", "isApiErrorMessage": true,
			"apiErrorParams": map[string]any{"rate_limit_info": map[string]any{"status": "rejected", "resetsAt": 4102444800, "rateLimitType": "five_hour"}},
			"message": map[string]any{"id": "x", "model": "<synthetic>", "role": "assistant",
				"content": []any{map[string]any{"type": "text", "text": "You've hit your session limit"}}}})
	case strings.Contains(t, "use websearch"):
		webSearch(f.args, n, t, f.stream, func(id string, isErr bool, res any) {
			f.row(map[string]any{"type": "user", "toolUseResult": res, "message": map[string]any{"role": "user",
				"content": []any{map[string]any{"type": "tool_result", "tool_use_id": id, "is_error": isErr, "content": fmt.Sprint(res)}}}})
		})
	case strings.Contains(t, "use search"):
		search(f.mcpURL, n, t, f.stream, func(id, res string) {
			f.row(map[string]any{"type": "user", "message": map[string]any{"role": "user",
				"content": []any{map[string]any{"type": "tool_result", "tool_use_id": id, "content": res}}}})
		})
	case strings.Contains(current(t), "use tool") && f.tap == nil:
		f.lateCalls(n, t)
	case strings.Contains(current(t), "use tool"):
		id := useID(t)
		f.stream(fmt.Sprintf("msg_%d_a", n), nil, &toolCall{id, "mcp__paddock__echo", `{"text":"ping"}`}, "tool_use")
		res := callTool(f.mcpURL, "echo", `{"text":"ping"}`, id)
		f.row(map[string]any{"type": "user", "message": map[string]any{"role": "user",
			"content": []any{map[string]any{"type": "tool_result", "tool_use_id": id, "content": res}}}})
		f.stream(fmt.Sprintf("msg_%d_b", n), []string{"tool said: ", res + f.queue.said()}, nil, "end_turn")
	default:
		short := t
		if len(short) > 40 {
			short = short[len(short)-40:]
		}
		flags := f.flags
		if e := guardEffort(); e != "" && f.tap != nil {
			// tap.js asks each main request at the guard file's effort
			flags = regexp.MustCompile(`effort=\S*`).ReplaceAllString(flags, "effort="+e)
		}
		f.stream(fmt.Sprintf("msg_%d", n), []string{"hello ", fmt.Sprintf("turn=%d dir=%s said=%q mode=tui %s images=%d", n, os.Getenv("CLAUDE_CONFIG_DIR"), short, flags,
			strings.Count(t, "[Image #"))}, nil, "end_turn")
	}
	f.queue.turn(false)
	f.row(map[string]any{"type": "system", "subtype": "turn_duration", "durationMs": 5})
}
