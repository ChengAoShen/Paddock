package convimport

import (
	"bufio"
	"bytes"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"paddock/internal/store"
)

// Claude Code keeps each session in ~/.claude/projects/<dir>/<id>.jsonl,
// <dir> being the working directory with every character that is not a
// letter or digit replaced by "-". Each line is a record; the
// conversation's records ("user", "assistant", "system", "attachment")
// have a uuid and a parentUuid, so the file holds a tree (a rewind or an
// edited prompt starts a branch). An assistant answer is written one
// record per content block, all with the same message.id; tool results
// come back as "user" records holding only tool_result blocks.
//
// Paddock's tree has one message per prompt and one per assistant turn
// (tool calls and their results inside it), so records are folded: an
// assistant record or a tool-result record whose parent belongs to an
// assistant message joins that message. Records that are not
// conversation (system, attachments, meta prompts) are passed through:
// their children hang on their parent.

// ClaudeProjectDir is the directory Claude Code keeps a working
// directory's sessions in, under its config dir.
func ClaudeProjectDir(configDir, dir string) string {
	var b strings.Builder
	for _, r := range dir {
		if r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' {
			b.WriteRune(r)
		} else {
			b.WriteByte('-')
		}
	}
	return filepath.Join(configDir, "projects", b.String())
}

// claudeRecord is the part of a Claude Code record Paddock reads.
type claudeRecord struct {
	Type        string          `json:"type"`
	UUID        string          `json:"uuid"`
	ParentUUID  *string         `json:"parentUuid"`
	SessionID   string          `json:"sessionId"`
	Timestamp   string          `json:"timestamp"`
	Cwd         string          `json:"cwd"`
	GitBranch   string          `json:"gitBranch"`
	IsSidechain bool            `json:"isSidechain"`
	IsMeta      bool            `json:"isMeta"`
	AITitle     string          `json:"aiTitle"`
	Summary     string          `json:"summary"`
	Message     json.RawMessage `json:"message"`
}

type claudeMessage struct {
	ID         string          `json:"id"`
	Role       string          `json:"role"`
	Model      string          `json:"model"`
	Content    json.RawMessage `json:"content"`
	StopReason string          `json:"stop_reason"`
	Usage      struct {
		InputTokens  int64 `json:"input_tokens"`
		OutputTokens int64 `json:"output_tokens"`
		CacheRead    int64 `json:"cache_read_input_tokens"`
		CacheCreate  int64 `json:"cache_creation_input_tokens"`
	} `json:"usage"`
}

type claudeBlock struct {
	Type      string          `json:"type"`
	Text      string          `json:"text"`
	Thinking  string          `json:"thinking"`
	Signature string          `json:"signature"`
	Data      string          `json:"data"`
	ID        string          `json:"id"`
	Name      string          `json:"name"`
	Input     json.RawMessage `json:"input"`
	ToolUseID string          `json:"tool_use_id"`
	Content   json.RawMessage `json:"content"`
	IsError   bool            `json:"is_error"`
	Source    *store.Source   `json:"source"`
	Title     string          `json:"title"`
}

// ClaudeReader folds Claude Code records into Paddock messages. It keeps
// what it needs to continue, so a file can be read in pieces as it grows
// (terminal mode tails a session's file).
type ClaudeReader struct {
	conv     string // the conversation's id (Claude's session id)
	source   string
	of       map[string]string // record uuid -> Paddock message id ("" root)
	msgs     []store.Message
	index    map[string]int // Paddock message id -> index in msgs
	apiMsg   map[string]string
	Title    string
	Dir      string
	Branch   string
	Created  time.Time
	lastLeaf string
}

// NewClaudeReader reads the session conv.
func NewClaudeReader(conv string) *ClaudeReader {
	return &ClaudeReader{conv: conv, source: Claude, of: map[string]string{}, index: map[string]int{}, apiMsg: map[string]string{}}
}

// Seed tells the reader that record uuid is already in the tree as
// message id (so records continuing from it attach there).
func (r *ClaudeReader) Seed(uuid, id string) { r.of[uuid] = id }

// Line folds one record. It reports whether the conversation changed.
func (r *ClaudeReader) Line(line []byte) bool {
	line = bytes.TrimSpace(line)
	if len(line) == 0 || line[0] != '{' {
		return false
	}
	var rec claudeRecord
	if json.Unmarshal(line, &rec) != nil {
		return false
	}
	if r.conv == "" && rec.SessionID != "" {
		r.conv = rec.SessionID
	}
	switch rec.Type {
	case "ai-title":
		if rec.AITitle != "" {
			r.Title = rec.AITitle
		}
		return false
	case "summary":
		if r.Title == "" && rec.Summary != "" {
			r.Title = rec.Summary
		}
		return false
	}
	if rec.UUID == "" {
		return false
	}
	if r.Dir == "" && rec.Cwd != "" {
		r.Dir = rec.Cwd
	}
	if rec.GitBranch != "" && rec.GitBranch != "HEAD" {
		r.Branch = rec.GitBranch
	}
	at := parseTime(rec.Timestamp)
	if r.Created.IsZero() && !at.IsZero() {
		r.Created = at
	}
	parent := ""
	if rec.ParentUUID != nil {
		parent = r.of[*rec.ParentUUID]
	}
	pass := func() bool { r.of[rec.UUID] = parent; return false }
	if rec.IsSidechain || rec.IsMeta || (rec.Type != "user" && rec.Type != "assistant") || len(rec.Message) == 0 {
		return pass()
	}
	var cm claudeMessage
	if json.Unmarshal(rec.Message, &cm) != nil {
		return pass()
	}
	blocks, onlyResults := claudeBlocks(cm.Content)
	if len(blocks) == 0 {
		return pass()
	}
	// An assistant record, or tool results, continuing an assistant
	// message: the same turn.
	if (rec.Type == "assistant" || onlyResults) && parent != "" {
		if i, ok := r.index[parent]; ok && r.msgs[i].Role == "assistant" {
			m := &r.msgs[i]
			m.Content = append(m.Content, blocks...)
			if rec.Type == "assistant" {
				r.assistantMeta(m, cm)
			}
			r.of[rec.UUID] = m.ID
			return true
		}
	}
	role := "user"
	if rec.Type == "assistant" {
		role = "assistant"
	}
	if onlyResults {
		role = "assistant" // results without their call (a cut file): keep them out of the prompts
	}
	m := store.Message{ID: MessageID(r.source, r.conv, rec.UUID), Parent: parent, Role: role, Content: blocks, Created: at}
	if role == "assistant" {
		m.Agent = Claude
		r.assistantMeta(&m, cm)
	}
	if _, dup := r.index[m.ID]; dup {
		return pass()
	}
	r.index[m.ID] = len(r.msgs)
	r.msgs = append(r.msgs, m)
	r.of[rec.UUID] = m.ID
	r.lastLeaf = m.ID
	return true
}

func (r *ClaudeReader) assistantMeta(m *store.Message, cm claudeMessage) {
	if cm.Model != "" && cm.Model != "<synthetic>" {
		m.Model = cm.Model
	}
	if cm.StopReason != "" {
		m.StopReason = cm.StopReason
	}
	// Each record of one API message repeats its usage: count it once.
	if cm.ID != "" {
		if r.apiMsg[cm.ID] == m.ID {
			return
		}
		r.apiMsg[cm.ID] = m.ID
	}
	m.InputTokens += cm.Usage.InputTokens + cm.Usage.CacheRead + cm.Usage.CacheCreate
	m.OutputTokens += cm.Usage.OutputTokens
}

// claudeBlocks converts a message's content; onlyResults says it is
// nothing but tool results.
func claudeBlocks(raw json.RawMessage) ([]store.Block, bool) {
	var s string
	if json.Unmarshal(raw, &s) == nil {
		if strings.TrimSpace(s) == "" {
			return nil, false
		}
		return []store.Block{{Type: "text", Text: s}}, false
	}
	var in []claudeBlock
	if json.Unmarshal(raw, &in) != nil {
		return nil, false
	}
	var out []store.Block
	results := 0
	for _, b := range in {
		switch b.Type {
		case "text":
			if strings.TrimSpace(b.Text) != "" {
				out = append(out, store.Block{Type: "text", Text: b.Text})
			}
		case "thinking":
			if b.Thinking != "" || b.Signature != "" {
				out = append(out, store.Block{Type: "thinking", Thinking: b.Thinking, Signature: b.Signature})
			}
		case "redacted_thinking":
			out = append(out, store.Block{Type: "redacted_thinking", Data: b.Data})
		case "tool_use", "server_tool_use":
			out = append(out, store.Block{Type: "tool_use", ID: b.ID, Name: b.Name, Input: b.Input})
		case "tool_result", "web_search_tool_result":
			results++
			out = append(out, store.Block{Type: "tool_result", ToolUseID: b.ToolUseID, Content: resultText(b.Content), IsError: b.IsError})
		case "image":
			if b.Source != nil {
				out = append(out, store.Block{Type: "image", Source: b.Source})
			}
		case "document":
			out = append(out, store.Block{Type: "resource", Name: firstNonEmpty(b.Title, "document")})
		}
	}
	return out, results > 0 && results == len(out)
}

// resultText flattens a tool result's content (a string, or blocks).
func resultText(raw json.RawMessage) string {
	if len(raw) == 0 {
		return ""
	}
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return s
	}
	var blocks []claudeBlock
	if json.Unmarshal(raw, &blocks) == nil {
		var parts []string
		for _, b := range blocks {
			switch b.Type {
			case "text":
				parts = append(parts, b.Text)
			case "image":
				parts = append(parts, "[image]")
			}
		}
		return strings.Join(parts, "\n")
	}
	return string(raw)
}

func firstNonEmpty(xs ...string) string {
	for _, x := range xs {
		if x != "" {
			return x
		}
	}
	return ""
}

// Messages are the messages folded so far.
func (r *ClaudeReader) Messages() []store.Message { return r.msgs }

// Take returns the messages folded since the last Take (whole: a turn
// still being written is held back until the next prompt starts or
// final is set) and forgets them, keeping only what is needed to attach
// later records.
func (r *ClaudeReader) Take(final bool) []store.Message {
	n := len(r.msgs)
	if !final {
		// Hold back the last message when it is an assistant turn: more of
		// its blocks may still come.
		if n > 0 && r.msgs[n-1].Role == "assistant" {
			n--
		}
	}
	out := append([]store.Message(nil), r.msgs[:n]...)
	rest := append([]store.Message(nil), r.msgs[n:]...)
	r.msgs = rest
	r.index = map[string]int{}
	for i, m := range r.msgs {
		r.index[m.ID] = i
	}
	return out
}

// Conversation is what was read, as a Conversation.
func (r *ClaudeReader) Conversation(path string) Conversation {
	c := Conversation{Source: Claude, ExternalID: r.conv, Path: path, Agent: Claude, Dir: r.Dir, Branch: r.Branch,
		Title: r.Title, Created: r.Created, Messages: r.msgs, Head: r.lastLeaf}
	c.finish()
	return c
}

// ReadClaude reads a Claude Code session from r.
func ReadClaude(rd io.Reader, conv string) (Conversation, error) {
	r := NewClaudeReader(conv)
	sc := bufio.NewScanner(rd)
	sc.Buffer(make([]byte, 1<<20), 256<<20)
	for sc.Scan() {
		r.Line(sc.Bytes())
	}
	if err := sc.Err(); err != nil {
		return Conversation{}, err
	}
	return r.Conversation(""), nil
}

func readClaudeFile(path string) (Conversation, error) {
	f, err := os.Open(path)
	if err != nil {
		return Conversation{}, err
	}
	defer f.Close()
	c, err := ReadClaude(f, strings.TrimSuffix(filepath.Base(path), ".jsonl"))
	c.Path = path
	return c, err
}

func scanClaude(path string) (Candidate, bool) {
	lines, fi, ok := headLines(path, 48<<10)
	if !ok {
		return Candidate{}, false
	}
	c := Candidate{Source: Claude, ExternalID: strings.TrimSuffix(filepath.Base(path), ".jsonl"), Path: path, Size: fi.Size(), Updated: fi.ModTime().UTC()}
	prompt := ""
	for _, l := range lines {
		var rec claudeRecord
		if json.Unmarshal(l, &rec) != nil {
			continue
		}
		if rec.Type == "ai-title" && rec.AITitle != "" {
			c.Title = rec.AITitle
		}
		if rec.Type == "summary" && c.Title == "" {
			c.Title = rec.Summary
		}
		if c.Dir == "" && rec.Cwd != "" {
			c.Dir = rec.Cwd
		}
		if prompt == "" && rec.Type == "user" && !rec.IsMeta && !rec.IsSidechain {
			var cm claudeMessage
			if json.Unmarshal(rec.Message, &cm) == nil {
				if blocks, results := claudeBlocks(cm.Content); !results {
					for _, b := range blocks {
						if b.Type == "text" && !strings.HasPrefix(strings.TrimSpace(b.Text), "<") {
							prompt = firstLine(b.Text, 80)
							break
						}
					}
				}
			}
		}
	}
	if prompt == "" && c.Title == "" {
		return Candidate{}, false // no conversation (yet), or only a sub-agent's
	}
	if c.Title == "" {
		c.Title = prompt
	}
	c.ID = Claude + ":" + c.ExternalID
	return c, true
}
