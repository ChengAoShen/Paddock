package convimport

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"paddock/internal/store"
)

// Gemini CLI and OpenCode, from the formats their sources write (not
// checked against histories on this machine: neither was installed when
// this was written). Both are linear conversations.

// ---- Gemini CLI ----

// Gemini CLI records each chat in ~/.gemini/tmp/<project hash>/chats/
// session-<time>-<id>.json: {sessionId, projectHash, startTime,
// lastUpdated, messages: [{id, timestamp, type: user | gemini | info |
// error, content, thoughts, toolCalls, model, tokens}]}.
type geminiChat struct {
	SessionID   string `json:"sessionId"`
	ProjectHash string `json:"projectHash"`
	StartTime   string `json:"startTime"`
	LastUpdated string `json:"lastUpdated"`
	Messages    []struct {
		ID        string          `json:"id"`
		Timestamp string          `json:"timestamp"`
		Type      string          `json:"type"`
		Content   json.RawMessage `json:"content"`
		Model     string          `json:"model"`
		Thoughts  []struct {
			Subject     string `json:"subject"`
			Description string `json:"description"`
		} `json:"thoughts"`
		ToolCalls []struct {
			ID     string          `json:"id"`
			Name   string          `json:"name"`
			Args   json.RawMessage `json:"args"`
			Result json.RawMessage `json:"result"`
			Status string          `json:"status"`
		} `json:"toolCalls"`
		Tokens struct {
			Input  int64 `json:"input"`
			Output int64 `json:"output"`
		} `json:"tokens"`
	} `json:"messages"`
}

// geminiText reads a message's content: a string or parts [{text}].
func geminiText(raw json.RawMessage) string {
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return s
	}
	var parts []struct {
		Text string `json:"text"`
	}
	if json.Unmarshal(raw, &parts) == nil {
		var out []string
		for _, p := range parts {
			if p.Text != "" {
				out = append(out, p.Text)
			}
		}
		return strings.Join(out, "\n")
	}
	return ""
}

func readGeminiFile(path string) (Conversation, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return Conversation{}, err
	}
	var g geminiChat
	if err := json.Unmarshal(b, &g); err != nil {
		return Conversation{}, err
	}
	conv := firstNonEmpty(g.SessionID, strings.TrimSuffix(filepath.Base(path), ".json"))
	c := Conversation{Source: Gemini, ExternalID: conv, Path: path, Agent: Gemini, Created: parseTime(g.StartTime), Updated: parseTime(g.LastUpdated)}
	parent := ""
	for i, m := range g.Messages {
		at := parseTime(m.Timestamp)
		key := firstNonEmpty(m.ID, string(rune('a'+i%26))+m.Timestamp)
		switch m.Type {
		case "user":
			t := geminiText(m.Content)
			if strings.TrimSpace(t) == "" {
				continue
			}
			msg := store.Message{ID: MessageID(Gemini, conv, key), Parent: parent, Role: "user", Content: []store.Block{{Type: "text", Text: t}}, Created: at}
			c.Messages = append(c.Messages, msg)
			parent = msg.ID
		case "gemini", "model":
			var blocks []store.Block
			for _, th := range m.Thoughts {
				blocks = append(blocks, store.Block{Type: "thinking", Thinking: strings.TrimSpace(th.Subject + "\n" + th.Description)})
			}
			for _, tc := range m.ToolCalls {
				blocks = append(blocks, store.Block{Type: "tool_use", ID: tc.ID, Name: tc.Name, Input: tc.Args, Status: tc.Status})
				if len(tc.Result) > 0 && string(tc.Result) != "null" {
					blocks = append(blocks, store.Block{Type: "tool_result", ToolUseID: tc.ID, Content: rawText(tc.Result)})
				}
			}
			if t := geminiText(m.Content); strings.TrimSpace(t) != "" {
				blocks = append(blocks, store.Block{Type: "text", Text: t})
			}
			if len(blocks) == 0 {
				continue
			}
			msg := store.Message{ID: MessageID(Gemini, conv, key), Parent: parent, Role: "assistant", Agent: Gemini, Model: m.Model,
				Content: blocks, Created: at, InputTokens: m.Tokens.Input, OutputTokens: m.Tokens.Output}
			c.Messages = append(c.Messages, msg)
			parent = msg.ID
		}
	}
	c.finish()
	return c, nil
}

func scanGemini(path string) (Candidate, bool) {
	fi, err := os.Stat(path)
	if err != nil || fi.Size() == 0 || fi.Size() > 64<<20 {
		return Candidate{}, false
	}
	c, err := readGeminiFile(path)
	if err != nil || len(c.Messages) == 0 {
		return Candidate{}, false
	}
	return Candidate{ID: Gemini + ":" + c.ExternalID, Source: Gemini, ExternalID: c.ExternalID, Path: path, Title: c.Title,
		Size: fi.Size(), Updated: fi.ModTime().UTC()}, true
}

// ---- OpenCode ----

// OpenCode keeps its storage under ~/.local/share/opencode/storage:
// session/<project>/<session>.json {id, title, directory, time:{created,
// updated}} (milliseconds), message/<session>/<message>.json {id, role,
// time:{created}, modelID}, part/<message>/<part>.json {id, type: text |
// reasoning | tool | file | ..., text, tool, callID, state:{status,
// input, output}}.
type ocSession struct {
	ID        string `json:"id"`
	Title     string `json:"title"`
	Directory string `json:"directory"`
	Time      struct {
		Created int64 `json:"created"`
		Updated int64 `json:"updated"`
	} `json:"time"`
}

type ocMessage struct {
	ID   string `json:"id"`
	Role string `json:"role"`
	Time struct {
		Created int64 `json:"created"`
	} `json:"time"`
	ModelID string `json:"modelID"`
	Tokens  struct {
		Input  int64 `json:"input"`
		Output int64 `json:"output"`
	} `json:"tokens"`
}

type ocPart struct {
	ID     string `json:"id"`
	Type   string `json:"type"`
	Text   string `json:"text"`
	Tool   string `json:"tool"`
	CallID string `json:"callID"`
	State  struct {
		Status string          `json:"status"`
		Input  json.RawMessage `json:"input"`
		Output string          `json:"output"`
	} `json:"state"`
	Filename string `json:"filename"`
}

func readJSONDir[T any](dir string) []T {
	files, _ := filepath.Glob(filepath.Join(dir, "*.json"))
	sort.Strings(files) // ids sort by time
	var out []T
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			continue
		}
		var v T
		if json.Unmarshal(b, &v) == nil {
			out = append(out, v)
		}
	}
	return out
}

// readOpenCode reads a session from its session file's path.
func readOpenCode(path string) (Conversation, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return Conversation{}, err
	}
	var s ocSession
	if err := json.Unmarshal(b, &s); err != nil {
		return Conversation{}, err
	}
	storage := filepath.Dir(filepath.Dir(filepath.Dir(path))) // storage/session/<project>/<id>.json
	c := Conversation{Source: OpenCode, ExternalID: s.ID, Path: path, Agent: OpenCode, Dir: s.Directory, Title: s.Title,
		Created: msTime(s.Time.Created), Updated: msTime(s.Time.Updated)}
	msgs := readJSONDir[ocMessage](filepath.Join(storage, "message", s.ID))
	sort.SliceStable(msgs, func(i, j int) bool { return msgs[i].Time.Created < msgs[j].Time.Created })
	parent := ""
	for _, m := range msgs {
		var blocks []store.Block
		for _, p := range readJSONDir[ocPart](filepath.Join(storage, "part", m.ID)) {
			switch p.Type {
			case "text":
				if strings.TrimSpace(p.Text) != "" {
					blocks = append(blocks, store.Block{Type: "text", Text: p.Text})
				}
			case "reasoning":
				if p.Text != "" {
					blocks = append(blocks, store.Block{Type: "thinking", Thinking: p.Text})
				}
			case "tool":
				blocks = append(blocks, store.Block{Type: "tool_use", ID: p.CallID, Name: p.Tool, Input: p.State.Input, Status: p.State.Status})
				if p.State.Output != "" {
					blocks = append(blocks, store.Block{Type: "tool_result", ToolUseID: p.CallID, Content: p.State.Output})
				}
			case "file":
				blocks = append(blocks, store.Block{Type: "resource", Name: p.Filename})
			}
		}
		if len(blocks) == 0 || (m.Role != "user" && m.Role != "assistant") {
			continue
		}
		msg := store.Message{ID: MessageID(OpenCode, s.ID, m.ID), Parent: parent, Role: m.Role, Content: blocks, Created: msTime(m.Time.Created)}
		if m.Role == "assistant" {
			msg.Agent, msg.Model, msg.InputTokens, msg.OutputTokens = OpenCode, m.ModelID, m.Tokens.Input, m.Tokens.Output
		}
		c.Messages = append(c.Messages, msg)
		parent = msg.ID
	}
	c.finish()
	return c, nil
}

func scanOpenCode(path string) (Candidate, bool) {
	fi, err := os.Stat(path)
	if err != nil {
		return Candidate{}, false
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return Candidate{}, false
	}
	var s ocSession
	if json.Unmarshal(b, &s) != nil || s.ID == "" {
		return Candidate{}, false
	}
	upd := msTime(s.Time.Updated)
	if upd.IsZero() {
		upd = fi.ModTime().UTC()
	}
	return Candidate{ID: OpenCode + ":" + s.ID, Source: OpenCode, ExternalID: s.ID, Path: path, Dir: s.Directory, Title: s.Title,
		Size: fi.Size(), Updated: upd}, true
}
