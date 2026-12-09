// Package convimport reads conversations that happened outside Paddock —
// in the agents' own terminal interfaces, kept in their local history
// files — and Paddock's own JSON export, into the conversation tree of
// internal/store (docs/archive/CONCEPTS-愿景-2026-11.md §5.4 "导入外部对话").
//
// Sources:
//
//	claude    Claude Code: ~/.claude/projects/<dir>/<session>.jsonl ($CLAUDE_CONFIG_DIR)
//	codex     Codex: ~/.codex/sessions/YYYY/MM/DD/rollout-*.jsonl ($CODEX_HOME)
//	gemini    Gemini CLI: ~/.gemini/tmp/<project>/chats/session-*.json
//	opencode  OpenCode: ~/.local/share/opencode/storage/{session,message,part}
//	paddock   Paddock's JSON export (Bundle)
//
// Antigravity keeps its conversations as protobuf in SQLite with no
// published schema; it is not read.
//
// Everything here is read-only and deterministic: the same history gives
// the same message ids and the same Hash, so an import can be repeated
// without duplicating anything.
package convimport

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"paddock/internal/store"
)

// Sources, by the agent program they belong to (agentd's registry ids).
const (
	Claude   = "claude"
	Codex    = "codex"
	Gemini   = "gemini"
	OpenCode = "opencode"
	Paddock  = "paddock"
)

// Conversation is one conversation read from a history.
type Conversation struct {
	Source string `json:"source"`
	// ExternalID is its id in the source (the agent's session id).
	ExternalID string    `json:"external_id"`
	Path       string    `json:"path,omitempty"`
	Agent      string    `json:"agent,omitempty"` // the agent program that had it
	Dir        string    `json:"dir,omitempty"`   // where it ran
	Branch     string    `json:"branch,omitempty"`
	Title      string    `json:"title,omitempty"`
	Model      string    `json:"model,omitempty"`
	Created    time.Time `json:"created"`
	Updated    time.Time `json:"updated"`
	// Messages form a tree (Parent links), oldest first; Head is the
	// current leaf. Ids are deterministic (see MessageID).
	Messages []store.Message `json:"-"`
	Head     string          `json:"-"`
	// Session carries the original session fields of a Paddock export
	// (name, role, team links, ...); empty for other sources.
	Session *store.Session `json:"-"`
	// Parent is the exported parent session id (Paddock exports of a
	// tree), to be linked when it is imported too.
	Parent string `json:"-"`
	// Hash is the content hash: the same conversation reads the same.
	Hash string `json:"hash"`
}

// MessageID is the id an imported message gets: the same every time the
// same message of the same conversation is imported.
func MessageID(source, conv, key string) string {
	h := sha256.Sum256([]byte(source + "\x00" + conv + "\x00" + key))
	return "m_" + hex.EncodeToString(h[:9])
}

// SessionID is the id the session of an imported conversation gets.
func SessionID(source, conv string) string {
	h := sha256.Sum256([]byte(source + "\x00" + conv))
	return "imp_" + hex.EncodeToString(h[:8])
}

// finish computes the hash, head, times and title of c.
func (c *Conversation) finish() {
	if len(c.Messages) > 0 {
		if c.Head == "" {
			c.Head = c.Messages[len(c.Messages)-1].ID
		}
		if c.Created.IsZero() {
			c.Created = c.Messages[0].Created
		}
		for _, m := range c.Messages {
			if m.Created.After(c.Updated) {
				c.Updated = m.Created
			}
			if c.Model == "" && m.Role == "assistant" && m.Model != "" {
				c.Model = m.Model
			}
		}
	}
	if c.Updated.IsZero() {
		c.Updated = c.Created
	}
	if c.Title == "" {
		for _, m := range c.Messages {
			if m.Role == "user" {
				if t := firstLine(m.Text(), 80); t != "" {
					c.Title = t
					break
				}
			}
		}
	}
	h := sha256.New()
	enc := json.NewEncoder(h)
	for _, m := range c.Messages {
		_ = enc.Encode([]any{m.ID, m.Parent, m.Role, m.Content, m.Model})
	}
	c.Hash = hex.EncodeToString(h.Sum(nil))[:32]
}

func firstLine(s string, max int) string {
	s = strings.TrimSpace(s)
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		s = s[:i]
	}
	s = strings.TrimSpace(s)
	if r := []rune(s); len(r) > max {
		s = string(r[:max]) + "…"
	}
	return s
}

// Candidate is a conversation in an agent's local history that can be
// imported, as listed (cheaply: from the file's head).
type Candidate struct {
	// ID is "<source>:<external id>".
	ID         string    `json:"id"`
	Source     string    `json:"source"`
	ExternalID string    `json:"external_id"`
	Path       string    `json:"path"`
	Dir        string    `json:"dir,omitempty"`
	Title      string    `json:"title,omitempty"`
	Size       int64     `json:"size"`
	Updated    time.Time `json:"updated"`
	// Imported is the session it was imported into, if it was (filled in
	// by the caller).
	Imported string `json:"imported,omitempty"`
	// Changed says the history grew since it was imported.
	Changed bool `json:"changed,omitempty"`
}

// Locations are where the agents keep their histories.
type Locations struct {
	Claude   string // Claude Code's config dir (…/.claude)
	Codex    string // Codex's home (…/.codex)
	Gemini   string // …/.gemini
	OpenCode string // OpenCode's data dir (…/.local/share/opencode)
}

// DefaultLocations are the standard places under home, with the agents'
// own environment overrides.
func DefaultLocations(home string) Locations {
	l := Locations{
		Claude:   filepath.Join(home, ".claude"),
		Codex:    filepath.Join(home, ".codex"),
		Gemini:   filepath.Join(home, ".gemini"),
		OpenCode: filepath.Join(home, ".local", "share", "opencode"),
	}
	if v := os.Getenv("CLAUDE_CONFIG_DIR"); v != "" {
		l.Claude = v
	}
	if v := os.Getenv("CODEX_HOME"); v != "" {
		l.Codex = v
	}
	if v := os.Getenv("XDG_DATA_HOME"); v != "" {
		l.OpenCode = filepath.Join(v, "opencode")
	}
	return l
}

// Scan lists the conversations found in the histories of sources (all
// when empty), newest first. head reads a file's first bytes (nil:
// read them from disk); callers cache it.
func Scan(l Locations, sources []string) ([]Candidate, error) {
	want := func(s string) bool {
		if len(sources) == 0 {
			return true
		}
		for _, x := range sources {
			if x == s || x == "all" {
				return true
			}
		}
		return false
	}
	var out []Candidate
	if want(Claude) && l.Claude != "" {
		files, _ := filepath.Glob(filepath.Join(l.Claude, "projects", "*", "*.jsonl"))
		for _, f := range files {
			if c, ok := scanClaude(f); ok {
				out = append(out, c)
			}
		}
	}
	if want(Codex) && l.Codex != "" {
		root := filepath.Join(l.Codex, "sessions")
		_ = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
			if err != nil {
				return nil
			}
			if !d.IsDir() && strings.HasSuffix(p, ".jsonl") {
				if c, ok := scanCodex(p); ok {
					out = append(out, c)
				}
			}
			return nil
		})
	}
	if want(Gemini) && l.Gemini != "" {
		files, _ := filepath.Glob(filepath.Join(l.Gemini, "tmp", "*", "chats", "*.json"))
		for _, f := range files {
			if c, ok := scanGemini(f); ok {
				out = append(out, c)
			}
		}
	}
	if want(OpenCode) && l.OpenCode != "" {
		files, _ := filepath.Glob(filepath.Join(l.OpenCode, "storage", "session", "*", "*.json"))
		for _, f := range files {
			if c, ok := scanOpenCode(f); ok {
				out = append(out, c)
			}
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Updated.After(out[j].Updated) })
	// One conversation once: the newest file of an id (a history copied
	// or moved, as Claude Code does between project folders).
	seen := map[string]bool{}
	uniq := out[:0]
	for _, c := range out {
		if !seen[c.ID] {
			seen[c.ID] = true
			uniq = append(uniq, c)
		}
	}
	return uniq, nil
}

// Detect guesses a history file's source from its path and content.
func Detect(path string, head []byte) string {
	base := filepath.Base(path)
	switch {
	case strings.Contains(path, string(filepath.Separator)+"storage"+string(filepath.Separator)+"session"+string(filepath.Separator)):
		return OpenCode
	case strings.HasPrefix(base, "rollout-") && strings.HasSuffix(base, ".jsonl"):
		return Codex
	case strings.HasSuffix(base, ".jsonl") && strings.Contains(string(head), `"sessionId"`):
		return Claude
	case strings.HasSuffix(base, ".jsonl") && (strings.Contains(string(head), `"session_meta"`) || strings.Contains(string(head), `"response_item"`)):
		return Codex
	case strings.Contains(string(head), `"format": "`+BundleFormat+`"`) || strings.Contains(string(head), `"format":"`+BundleFormat+`"`):
		return Paddock
	case strings.HasSuffix(base, ".json") && strings.Contains(string(head), `"projectHash"`):
		return Gemini
	}
	return ""
}

// ReadFile reads the conversations of a history file (one, except for a
// Paddock bundle of a tree). source "" detects it.
func ReadFile(path, source string) ([]Conversation, error) {
	if source == "" {
		head, _ := readHead(path, 64<<10)
		source = Detect(path, head)
	}
	switch source {
	case Claude:
		c, err := readClaudeFile(path)
		return one(c, err)
	case Codex:
		c, err := readCodexFile(path)
		return one(c, err)
	case Gemini:
		c, err := readGeminiFile(path)
		return one(c, err)
	case OpenCode:
		c, err := readOpenCode(path)
		return one(c, err)
	case Paddock:
		b, err := os.ReadFile(path)
		if err != nil {
			return nil, err
		}
		return ReadBundle(b)
	case "":
		return nil, fmt.Errorf("%s: not a history file Paddock knows", path)
	}
	return nil, fmt.Errorf("unknown source %q", source)
}

func one(c Conversation, err error) ([]Conversation, error) {
	if err != nil {
		return nil, err
	}
	if len(c.Messages) == 0 {
		return nil, errors.New("no messages")
	}
	return []Conversation{c}, nil
}

func readHead(path string, n int) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	buf := make([]byte, n)
	k, _ := f.Read(buf)
	return buf[:k], nil
}

// headLines are the complete lines in a file's head.
func headLines(path string, n int) ([][]byte, os.FileInfo, bool) {
	fi, err := os.Stat(path)
	if err != nil || fi.IsDir() || fi.Size() == 0 {
		return nil, nil, false
	}
	b, err := readHead(path, n)
	if err != nil {
		return nil, nil, false
	}
	if int64(len(b)) < fi.Size() {
		if i := strings.LastIndexByte(string(b), '\n'); i >= 0 {
			b = b[:i]
		}
	}
	var out [][]byte
	for _, l := range strings.Split(string(b), "\n") {
		if l = strings.TrimSpace(l); l != "" {
			out = append(out, []byte(l))
		}
	}
	return out, fi, true
}

func parseTime(s string) time.Time {
	for _, f := range []string{time.RFC3339Nano, "2006-01-02T15:04:05.999999999Z07:00"} {
		if t, err := time.Parse(f, s); err == nil {
			return t.UTC()
		}
	}
	return time.Time{}
}

func msTime(ms int64) time.Time {
	if ms <= 0 {
		return time.Time{}
	}
	return time.UnixMilli(ms).UTC()
}

// rawText is a JSON value as text: a string's content, else the JSON.
func rawText(raw json.RawMessage) string {
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return s
	}
	return string(raw)
}

// jsonInput makes a tool input: JSON as it is, other text as a JSON
// string.
func jsonInput(s string) json.RawMessage {
	s = strings.TrimSpace(s)
	if s != "" && json.Valid([]byte(s)) && (s[0] == '{' || s[0] == '[') {
		return json.RawMessage(s)
	}
	b, _ := json.Marshal(s)
	return b
}
