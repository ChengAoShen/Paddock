package convimport

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"paddock/internal/store"
)

// Codex writes each session to ~/.codex/sessions/YYYY/MM/DD/
// rollout-<time>-<id>.jsonl: {timestamp, type, payload} lines. The
// conversation is in the "response_item" lines (the Responses API items:
// messages, reasoning, function and custom tool calls with their
// outputs); "session_meta" has the id and working directory,
// "turn_context" the model. "event_msg" lines repeat the items for the
// interface and are skipped. Older files have the items as top-level
// lines with no envelope. A Codex session is linear.

type codexLine struct {
	Timestamp string          `json:"timestamp"`
	Type      string          `json:"type"`
	Payload   json.RawMessage `json:"payload"`
}

type codexItem struct {
	Type    string `json:"type"`
	Role    string `json:"role"`
	Content []struct {
		Type     string `json:"type"`
		Text     string `json:"text"`
		ImageURL string `json:"image_url"`
	} `json:"content"`
	Summary []struct {
		Text string `json:"text"`
	} `json:"summary"`
	EncryptedContent string          `json:"encrypted_content"`
	Name             string          `json:"name"`
	Arguments        string          `json:"arguments"`
	Input            string          `json:"input"`
	CallID           string          `json:"call_id"`
	ID               string          `json:"id"`
	Output           json.RawMessage `json:"output"`
	Status           string          `json:"status"`
	Action           json.RawMessage `json:"action"`
	// session_meta / turn_context
	Cwd   string `json:"cwd"`
	Model string `json:"model"`
	Git   struct {
		Branch string `json:"branch"`
	} `json:"git"`
}

// codexMeta is what Paddock reads of session_meta and turn_context.
type codexMeta struct {
	ID    string `json:"id"`
	Cwd   string `json:"cwd"`
	Model string `json:"model"`
	Git   struct {
		Branch string `json:"branch"`
	} `json:"git"`
}

// codexContext reports whether a user message is context Codex adds
// itself (environment, AGENTS.md, instructions), not something typed.
func codexContext(text string) bool {
	t := strings.TrimSpace(text)
	for _, p := range []string{"<environment_context>", "<user_instructions>", "# AGENTS.md instructions", "<user_shell_command>", "<turn_aborted>"} {
		if strings.HasPrefix(t, p) {
			return true
		}
	}
	return false
}

// ReadCodex reads a Codex session from r; conv is its id when known.
func ReadCodex(rd io.Reader, conv string) (Conversation, error) {
	c := Conversation{Source: Codex, ExternalID: conv, Agent: Codex}
	sc := bufio.NewScanner(rd)
	sc.Buffer(make([]byte, 1<<20), 256<<20)
	var cur *store.Message // the assistant turn being read
	parent := ""
	n := 0
	model := ""
	metaSeen := false
	var msgs []store.Message
	flush := func() {
		if cur != nil && len(cur.Content) > 0 {
			msgs = append(msgs, *cur)
			parent = cur.ID
		}
		cur = nil
	}
	for sc.Scan() {
		var l codexLine
		if json.Unmarshal(sc.Bytes(), &l) != nil {
			continue
		}
		payload, typ := l.Payload, l.Type
		if len(payload) == 0 {
			// Old format: the item is the line.
			payload, typ = sc.Bytes(), "response_item"
			if l.Type == "" {
				var head struct {
					ID  string `json:"id"`
					Cwd string `json:"cwd"`
				}
				if json.Unmarshal(sc.Bytes(), &head) == nil && head.ID != "" && c.ExternalID == "" {
					c.ExternalID = head.ID
				}
				continue
			}
		}
		at := parseTime(l.Timestamp)
		var it codexItem
		if typ == "session_meta" || typ == "turn_context" {
			// Their other fields (summary, ...) do not fit codexItem.
			var meta codexMeta
			if json.Unmarshal(payload, &meta) != nil {
				continue
			}
			it.ID, it.Cwd, it.Model, it.Git = meta.ID, meta.Cwd, meta.Model, meta.Git
		} else if json.Unmarshal(payload, &it) != nil {
			continue
		}
		switch typ {
		case "session_meta":
			// The first is the file's own (a fork carries its parent's after).
			if it.ID != "" && !metaSeen {
				c.ExternalID = it.ID
			}
			metaSeen = true
			c.Dir = firstNonEmpty(c.Dir, it.Cwd)
			c.Branch = firstNonEmpty(c.Branch, it.Git.Branch)
			if c.Created.IsZero() {
				c.Created = at
			}
			continue
		case "turn_context":
			if it.Model != "" {
				model = it.Model
			}
			c.Dir = firstNonEmpty(c.Dir, it.Cwd)
			continue
		case "response_item":
		default:
			continue
		}
		n++
		key := firstNonEmpty(it.ID, it.CallID, fmt.Sprint("line-", n))
		turn := func() *store.Message {
			if cur == nil {
				cur = &store.Message{ID: MessageID(Codex, c.ExternalID, key), Parent: parent, Role: "assistant", Agent: Codex, Model: model, Created: at}
			}
			return cur
		}
		switch it.Type {
		case "message":
			var text []string
			var blocks []store.Block
			for _, p := range it.Content {
				switch p.Type {
				case "input_text", "output_text", "text":
					text = append(text, p.Text)
					blocks = append(blocks, store.Block{Type: "text", Text: p.Text})
				case "input_image":
					blocks = append(blocks, store.Block{Type: "image", Source: imageSource(p.ImageURL)})
				}
			}
			switch it.Role {
			case "user":
				if codexContext(strings.Join(text, "\n")) || len(blocks) == 0 {
					continue
				}
				flush()
				m := store.Message{ID: MessageID(Codex, c.ExternalID, key), Parent: parent, Role: "user", Content: blocks, Created: at}
				msgs = append(msgs, m)
				parent = m.ID
			case "assistant":
				t := turn()
				t.Content = append(t.Content, blocks...)
			}
		case "reasoning":
			var sum []string
			for _, s := range it.Summary {
				sum = append(sum, s.Text)
			}
			if len(sum) > 0 || it.EncryptedContent != "" {
				t := turn()
				t.Content = append(t.Content, store.Block{Type: "reasoning", Text: strings.Join(sum, "\n\n"), EncryptedContent: it.EncryptedContent})
			}
		case "function_call":
			t := turn()
			t.Content = append(t.Content, store.Block{Type: "tool_use", ID: it.CallID, Name: it.Name, Input: jsonInput(it.Arguments), Status: it.Status})
		case "custom_tool_call":
			t := turn()
			t.Content = append(t.Content, store.Block{Type: "tool_use", ID: it.CallID, Name: it.Name, Input: jsonInput(it.Input), Status: it.Status})
		case "local_shell_call", "web_search_call":
			t := turn()
			t.Content = append(t.Content, store.Block{Type: "tool_use", ID: firstNonEmpty(it.CallID, it.ID), Name: it.Type, Input: it.Action, Status: it.Status})
		case "function_call_output", "custom_tool_call_output", "local_shell_call_output":
			t := turn()
			t.Content = append(t.Content, store.Block{Type: "tool_result", ToolUseID: it.CallID, Content: codexOutput(it.Output)})
		}
	}
	if err := sc.Err(); err != nil {
		return c, err
	}
	flush()
	c.Messages = msgs
	c.Model = model
	c.finish()
	return c, nil
}

// codexOutput is a tool output's text: a string, {content: ...}, or
// content items.
func codexOutput(raw json.RawMessage) string {
	if len(raw) == 0 {
		return ""
	}
	var s string
	if json.Unmarshal(raw, &s) == nil {
		// Shell outputs are themselves JSON: {"output": ..., "metadata": ...}.
		if t := strings.TrimSpace(s); strings.HasPrefix(t, "{") && strings.Contains(t, `"output"`) {
			var o struct {
				Output *string `json:"output"`
			}
			if json.Unmarshal([]byte(t), &o) == nil && o.Output != nil {
				return *o.Output
			}
		}
		return s
	}
	var obj struct {
		Content json.RawMessage `json:"content"`
		Output  string          `json:"output"`
	}
	if json.Unmarshal(raw, &obj) == nil && (len(obj.Content) > 0 || obj.Output != "") {
		if obj.Output != "" {
			return obj.Output
		}
		return codexOutput(obj.Content)
	}
	var items []struct {
		Type string `json:"type"`
		Text string `json:"text"`
	}
	if json.Unmarshal(raw, &items) == nil {
		var parts []string
		for _, i := range items {
			if i.Text != "" {
				parts = append(parts, i.Text)
			} else if strings.Contains(i.Type, "image") {
				parts = append(parts, "[image]")
			}
		}
		return strings.Join(parts, "\n")
	}
	return string(raw)
}

// imageSource reads a data: URL (or keeps a link).
func imageSource(u string) *store.Source {
	if rest, ok := strings.CutPrefix(u, "data:"); ok {
		mt, data, _ := strings.Cut(rest, ",")
		mt = strings.TrimSuffix(mt, ";base64")
		return &store.Source{Type: "base64", MediaType: mt, Data: data}
	}
	return &store.Source{Type: "url", URL: u}
}

func codexIDFromName(path string) string {
	base := strings.TrimSuffix(filepath.Base(path), ".jsonl")
	// rollout-2026-12-06T20-20-41-<uuid>: the uuid is the last 5 groups.
	parts := strings.Split(base, "-")
	if len(parts) >= 5 {
		return strings.Join(parts[len(parts)-5:], "-")
	}
	return base
}

func readCodexFile(path string) (Conversation, error) {
	f, err := os.Open(path)
	if err != nil {
		return Conversation{}, err
	}
	defer f.Close()
	c, err := ReadCodex(f, codexIDFromName(path))
	c.Path = path
	return c, err
}

func scanCodex(path string) (Candidate, bool) {
	lines, fi, ok := headLines(path, 64<<10)
	if !ok {
		return Candidate{}, false
	}
	c := Candidate{Source: Codex, ExternalID: codexIDFromName(path), Path: path, Size: fi.Size(), Updated: fi.ModTime().UTC()}
	metaSeen := false
	for _, raw := range lines {
		var l codexLine
		if json.Unmarshal(raw, &l) != nil {
			continue
		}
		var it codexItem
		if l.Type == "session_meta" {
			var meta codexMeta
			if json.Unmarshal(l.Payload, &meta) != nil {
				continue
			}
			it.ID, it.Cwd = meta.ID, meta.Cwd
		} else if json.Unmarshal(l.Payload, &it) != nil {
			continue
		}
		switch {
		case l.Type == "session_meta":
			// The first is the file's own; a forked session carries its
			// parent's after it, which would list the parent twice.
			if it.ID != "" && !metaSeen {
				c.ExternalID = it.ID
			}
			metaSeen = true
			c.Dir = firstNonEmpty(c.Dir, it.Cwd)
		case l.Type == "response_item" && it.Type == "message" && it.Role == "user" && c.Title == "":
			for _, p := range it.Content {
				if p.Text != "" && !codexContext(p.Text) {
					c.Title = firstLine(p.Text, 80)
					break
				}
			}
		}
	}
	if c.Title == "" {
		return Candidate{}, false
	}
	c.ID = Codex + ":" + c.ExternalID
	return c, true
}
