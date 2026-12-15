package store

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
)

// Block is one content block of a message. The format is the Anthropic
// Messages one (Paddock's canonical format, as in the gateway) plus a few
// fields agentd knows from ACP (tool kind, status, paths).
//
//	text         Text
//	thinking     Thinking (+ Signature, vendor-bound)
//	redacted_thinking  Data (vendor-bound)
//	reasoning    EncryptedContent (Responses; vendor-bound) + Text summary
//	image        Source{type: "attachment", hash, media_type} or base64/url
//	tool_use     ID, Name, Input, Kind, Status, Paths
//	tool_result  ToolUseID, Content, IsError
//	resource     Name (uri), Text
type Block struct {
	Type             string          `json:"type"`
	Text             string          `json:"text,omitempty"`
	Thinking         string          `json:"thinking,omitempty"`
	Signature        string          `json:"signature,omitempty"`
	Data             string          `json:"data,omitempty"`
	EncryptedContent string          `json:"encrypted_content,omitempty"`
	Source           *Source         `json:"source,omitempty"`
	ID               string          `json:"id,omitempty"`
	Name             string          `json:"name,omitempty"`
	Input            json.RawMessage `json:"input,omitempty"`
	ToolUseID        string          `json:"tool_use_id,omitempty"`
	Content          string          `json:"content,omitempty"`
	IsError          bool            `json:"is_error,omitempty"`
	Kind             string          `json:"kind,omitempty"`
	Status           string          `json:"status,omitempty"`
	Paths            []string        `json:"paths,omitempty"`
}

// Source is an image's data: Type "attachment" (Hash in the attachment
// store), "base64" (Data) or "url" (URL).
type Source struct {
	Type      string `json:"type"`
	MediaType string `json:"media_type,omitempty"`
	Hash      string `json:"hash,omitempty"`
	Data      string `json:"data,omitempty"`
	URL       string `json:"url,omitempty"`
}

// StripVendor removes what only the vendor (often only the account) that
// produced it can read back: Claude's thinking signatures and redacted
// thinking, Responses' encrypted reasoning. Readable thinking and
// reasoning summaries stay. Use it whenever history crosses vendors.
func StripVendor(blocks []Block) []Block {
	out := make([]Block, 0, len(blocks))
	for _, b := range blocks {
		switch b.Type {
		case "redacted_thinking":
			continue
		case "reasoning":
			if b.Text == "" {
				continue
			}
			b = Block{Type: "thinking", Thinking: b.Text}
		}
		b.Signature, b.EncryptedContent = "", ""
		if b.Type == "redacted_thinking" || (b.Type == "thinking" && b.Thinking == "") {
			continue
		}
		out = append(out, b)
	}
	return out
}

// Message is a node of a conversation tree.
type Message struct {
	ID      string `json:"id"`
	Session string `json:"session"`
	// Parent is the message before this one ("" for the first).
	Parent     string  `json:"parent,omitempty"`
	Role       string  `json:"role"` // user | assistant | system
	Content    []Block `json:"content"`
	Agent      string  `json:"agent,omitempty"`
	Model      string  `json:"model,omitempty"`
	StopReason string  `json:"stop_reason,omitempty"`
	// Checkpoint is the agentd checkpoint holding the files as they were
	// before this message's turn (user messages); 0 if unknown.
	Checkpoint int `json:"checkpoint,omitempty"`
	Turn       int `json:"turn,omitempty"`
	// SeqFrom..SeqTo is the range of agentd events this message came from.
	SeqFrom      int64     `json:"seq_from,omitempty"`
	SeqTo        int64     `json:"seq_to,omitempty"`
	Origin       string    `json:"origin,omitempty"` // copied from (fork / handoff)
	InputTokens  int64     `json:"input_tokens,omitempty"`
	OutputTokens int64     `json:"output_tokens,omitempty"`
	Attachments  []string  `json:"attachments,omitempty"`
	Created      time.Time `json:"created"`
}

// Text joins the message's text blocks.
func (m Message) Text() string {
	var b strings.Builder
	for _, c := range m.Content {
		if c.Type == "text" {
			b.WriteString(c.Text)
		}
	}
	return b.String()
}

// msgCols are the columns a message is read and written with; body is
// its content compressed when content holds only a stub (pack.go).
const msgCols = `id, session_id, parent_id, role, content, agent, model, stop_reason, checkpoint, turn, seq_from, seq_to, origin, input_tokens, output_tokens, created, body`

func scanMessage(r scanner) (Message, error) {
	var m Message
	var content, c string
	var body []byte
	err := r.Scan(&m.ID, &m.Session, &m.Parent, &m.Role, &content, &m.Agent, &m.Model, &m.StopReason, &m.Checkpoint,
		&m.Turn, &m.SeqFrom, &m.SeqTo, &m.Origin, &m.InputTokens, &m.OutputTokens, &c, &body)
	if err == nil {
		if content, err = unpackContent(content, body); err != nil {
			return m, fmt.Errorf("message %s: %w", m.ID, err)
		}
		_ = json.Unmarshal([]byte(content), &m.Content)
		m.Created = parseTime(c)
	}
	return m, err
}

// Append adds a message to its session's tree. An empty Parent means the
// session's current head; the new message becomes the head. Session rows
// are created when missing.
func (s *Store) Append(m Message) (Message, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.appendLocked(m, false)
}

// appendLocked adds m and makes it the head. With root set an empty
// Parent stays empty instead of meaning the current head.
func (s *Store) appendLocked(m Message, root bool) (Message, error) {
	if m.Session == "" || m.Role == "" {
		return m, errors.New("message needs a session and a role")
	}
	x, err := s.Session(m.Session)
	if errors.Is(err, ErrNotFound) {
		x = Session{ID: m.Session}
	} else if err != nil {
		return m, err
	}
	if m.ID == "" {
		m.ID = NewID("m_")
	}
	if m.Parent == "" && !root {
		m.Parent = x.Head
	}
	if m.Created.IsZero() {
		m.Created = time.Now().UTC()
	}
	if m.Content == nil {
		m.Content = []Block{}
	}
	tx, err := s.db.Begin()
	if err != nil {
		return m, err
	}
	defer tx.Rollback()
	if err := insertMessage(tx, m); err != nil {
		return m, err
	}
	if err := tx.Commit(); err != nil {
		return m, err
	}
	x.Head = m.ID
	return m, s.putSession(x)
}

// insertMessage writes m (packed when large, pack.go), its attachments
// and its search index entry.
func insertMessage(tx *sql.Tx, m Message) error {
	content, packed := packContent(m.Content, mustJSON(m.Content))
	var body any // NULL when content is whole
	if packed != nil {
		body = packed
	}
	res, err := tx.Exec(`INSERT INTO messages(`+msgCols+`) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		m.ID, m.Session, m.Parent, m.Role, content, m.Agent, m.Model, m.StopReason, m.Checkpoint, m.Turn,
		m.SeqFrom, m.SeqTo, m.Origin, m.InputTokens, m.OutputTokens, ts(m.Created), body)
	if err != nil {
		return err
	}
	for _, h := range m.Attachments {
		if _, err := tx.Exec(`INSERT OR IGNORE INTO message_attachments(message_id, hash) VALUES(?,?)`, m.ID, h); err != nil {
			return err
		}
	}
	if text := IndexText(m.Content); text != "" {
		rowid, err := res.LastInsertId()
		if err != nil {
			return err
		}
		if _, err := tx.Exec(`INSERT INTO message_fts(rowid, text) VALUES(?,?)`, rowid, text); err != nil {
			return err
		}
	}
	return nil
}

// Message finds a message.
func (s *Store) Message(id string) (Message, error) {
	m, err := scanMessage(s.db.QueryRow(`SELECT `+msgCols+` FROM messages WHERE id=?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return m, fmt.Errorf("message %s: %w", id, ErrNotFound)
	}
	if err == nil {
		m.Attachments = s.messageAttachments(id)
	}
	return m, err
}

func (s *Store) messageAttachments(id string) []string {
	rows, err := s.db.Query(`SELECT hash FROM message_attachments WHERE message_id=?`, id)
	if err != nil {
		return nil
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var h string
		if rows.Scan(&h) == nil {
			out = append(out, h)
		}
	}
	return out
}

// Messages lists every message of a session — all branches — oldest first.
func (s *Store) Messages(session string) ([]Message, error) {
	rows, err := s.db.Query(`SELECT `+msgCols+` FROM messages WHERE session_id=? ORDER BY created, rowid`, session)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Message{}
	for rows.Next() {
		m, err := scanMessage(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

// Chain returns the path from the root to id, oldest first.
func (s *Store) Chain(id string) ([]Message, error) {
	var out []Message
	seen := map[string]bool{}
	for id != "" && !seen[id] {
		seen[id] = true
		m, err := s.Message(id)
		if err != nil {
			return nil, err
		}
		out = append(out, m)
		id = m.Parent
	}
	for i, j := 0, len(out)-1; i < j; i, j = i+1, j-1 {
		out[i], out[j] = out[j], out[i]
	}
	return out, nil
}

// History is the session's current branch: root to head.
func (s *Store) History(session string) ([]Message, error) {
	x, err := s.Session(session)
	if err != nil {
		return nil, err
	}
	return s.Chain(x.Head)
}

// SetHead moves a session's tree pointer to id ("" for empty). Messages
// after it stay in the tree as an abandoned branch.
func (s *Store) SetHead(session, id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if id != "" {
		m, err := s.Message(id)
		if err != nil {
			return err
		}
		if m.Session != session {
			return fmt.Errorf("message %s is not in session %s", id, session)
		}
	}
	_, err := s.db.Exec(`UPDATE sessions SET head_message=?, updated=? WHERE id=?`, id, now(), session)
	return err
}

// CopyChain copies the path root..id into session (as its history),
// returning the copies. Each copy's Origin names the original; vendor-bound
// reasoning is stripped when strip is set.
func (s *Store) CopyChain(id, session string, strip bool) ([]Message, error) {
	chain, err := s.Chain(id)
	if err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	parent := ""
	out := make([]Message, 0, len(chain))
	for _, m := range chain {
		c := m
		c.ID, c.Session, c.Parent, c.Origin = "", session, parent, m.ID
		if strip {
			c.Content = StripVendor(c.Content)
		}
		c, err := s.appendLocked(c, true)
		if err != nil {
			return out, err
		}
		parent = c.ID
		out = append(out, c)
	}
	return out, nil
}

// Usage is a session's latest usage: the context now, and the tokens of
// all its turns. InputTokens counts all input, CachedTokens the part of
// it read from the cache, CacheWriteTokens the part written to it.
type Usage struct {
	Session      string          `json:"session"`
	Used         int64           `json:"used"` // context tokens in use
	Size         int64           `json:"size"` // context window
	Cost         json.RawMessage `json:"cost,omitempty"`
	InputTokens  int64           `json:"input_tokens,omitempty"`
	OutputTokens int64           `json:"output_tokens,omitempty"`
	CachedTokens int64           `json:"cached_tokens,omitempty"`
	// CacheWriteTokens is the part of InputTokens written to the cache.
	CacheWriteTokens int64     `json:"cache_write_tokens,omitempty"`
	Updated          time.Time `json:"updated"`
}

// SetUsage records a session's usage: the context and the cost as they
// are now (a cost not told keeps the last one), the tokens added to
// those counted so far.
func (s *Store) SetUsage(u Usage) error {
	_, err := s.db.Exec(`INSERT INTO usage(session_id, used, size, cost, input_tokens, output_tokens, cached_tokens, cache_write_tokens, updated) VALUES(?,?,?,?,?,?,?,?,?)
		ON CONFLICT(session_id) DO UPDATE SET used=excluded.used, size=excluded.size,
		cost=CASE WHEN excluded.cost='' THEN usage.cost ELSE excluded.cost END,
		input_tokens=usage.input_tokens+excluded.input_tokens, output_tokens=usage.output_tokens+excluded.output_tokens,
		cached_tokens=usage.cached_tokens+excluded.cached_tokens, cache_write_tokens=usage.cache_write_tokens+excluded.cache_write_tokens,
		updated=excluded.updated`,
		u.Session, u.Used, u.Size, string(u.Cost), u.InputTokens, u.OutputTokens, u.CachedTokens, u.CacheWriteTokens, now())
	return err
}

// AddTokens adds a turn's tokens to a session's usage, leaving its
// context and cost as they are: input is all of it, cached the part read
// from the cache, written the part written to it.
func (s *Store) AddTokens(session string, input, output, cached, written int64) error {
	_, err := s.db.Exec(`INSERT INTO usage(session_id, input_tokens, output_tokens, cached_tokens, cache_write_tokens, updated) VALUES(?,?,?,?,?,?)
		ON CONFLICT(session_id) DO UPDATE SET input_tokens=usage.input_tokens+excluded.input_tokens,
		output_tokens=usage.output_tokens+excluded.output_tokens, cached_tokens=usage.cached_tokens+excluded.cached_tokens,
		cache_write_tokens=usage.cache_write_tokens+excluded.cache_write_tokens, updated=excluded.updated`,
		session, input, output, cached, written, now())
	return err
}

// GetUsage reads a session's usage (zero if none).
func (s *Store) GetUsage(session string) Usage {
	u := Usage{Session: session}
	var cost, upd string
	if s.db.QueryRow(`SELECT used, size, cost, input_tokens, output_tokens, cached_tokens, cache_write_tokens, updated FROM usage WHERE session_id=?`, session).
		Scan(&u.Used, &u.Size, &cost, &u.InputTokens, &u.OutputTokens, &u.CachedTokens, &u.CacheWriteTokens, &upd) == nil {
		if cost != "" {
			u.Cost = json.RawMessage(cost)
		}
		u.Updated = parseTime(upd)
	}
	return u
}

// Attachment is a file kept by content hash (the bytes live in agentd's
// attachment directory; this is the index).
type Attachment struct {
	Hash string `json:"hash"`
	Mime string `json:"mime"`
	Size int64  `json:"size"`
	Path string `json:"-"`
}

// PutAttachment indexes an attachment.
func (s *Store) PutAttachment(a Attachment) error {
	_, err := s.db.Exec(`INSERT OR IGNORE INTO attachments(hash, mime, size, path, created) VALUES(?,?,?,?,?)`, a.Hash, a.Mime, a.Size, a.Path, now())
	return err
}
