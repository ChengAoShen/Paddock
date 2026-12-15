package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"strings"
	"unicode/utf8"
)

// Search looks in all a person sees of a message: its text and thinking,
// the tools it called with their whole input, and the tools' whole
// output. The index (message_fts) holds only text and the first
// indexInputCap bytes of a tool's name and input, and a packed row's stub
// (pack.go) the first stubCut bytes of a tool's output, which keeps them
// small. What they do not hold is found in two more steps, each cheap in
// memory and work:
//
//   - a small (unpacked) row holds its whole JSON in content: SQLite's
//     LIKE picks the rows holding every term (smallHits), and only those
//     are decoded and checked on their visible text (so the index is
//     asked only about packed rows);
//   - a packed row's whole JSON is only in its compressed body: those are
//     read one at a time, a conversation after another, newest first,
//     only for conversations not found yet, and no further than the page
//     needs (packedHits). Each is decompressed into one buffer that is
//     used again, and checked raw first; only a row that may match is
//     decoded.
//
// A conversation one of whose messages holds every term is a hit, as one
// the index finds. Terms match without regard to ASCII case.

// matcher checks a message's JSON for terms, ignoring ASCII case.
type matcher struct {
	terms  []string
	lower  []string    // terms lowered in ASCII
	needle [][2]string // and as they are in JSON (lowered, escaped)
}

func newMatcher(terms []string) *matcher {
	m := &matcher{terms: terms}
	for _, t := range terms {
		lt := string(asciiLower(nil, []byte(t)))
		e, _ := json.Marshal(lt)
		m.lower = append(m.lower, lt)
		m.needle = append(m.needle, [2]string{lt, string(e[1 : len(e)-1])})
	}
	return m
}

// mayHold says whether raw JSON may hold every term (as itself or
// JSON-escaped). It reads raw in place.
func (m *matcher) mayHold(raw []byte) bool {
	for _, n := range m.needle {
		if foldIndex(raw, n[0]) < 0 && (n[1] == n[0] || foldIndex(raw, n[1]) < 0) {
			return false
		}
	}
	return true
}

// snippet is the snippet of a message whose JSON is raw if what a person
// sees of it holds every term. It looks block by block, without joining
// them or lowering them (a tool's output can be megabytes).
func (m *matcher) snippet(raw []byte) (string, bool) {
	var blocks []Block
	if json.Unmarshal(raw, &blocks) != nil {
		return "", false
	}
	left := len(m.lower)
	seen := make([]bool, left)
	var first string // the first block holding a term, and where
	at := -1
	eachVisible(blocks, func(piece string) bool {
		for i, t := range m.lower {
			j := foldIndex(piece, t)
			if j < 0 {
				continue
			}
			if at < 0 {
				first, at = piece, j
			}
			if !seen[i] {
				seen[i] = true
				left--
			}
		}
		return left > 0
	})
	if left > 0 {
		return "", false
	}
	// the snippet is made of the text around the first term
	const around = 1024
	from, to := max(0, at-around), min(len(first), at+around)
	for from > 0 && !utf8.RuneStart(first[from]) {
		from--
	}
	for to < len(first) && !utf8.RuneStart(first[to]) {
		to++
	}
	sn := Snippet(first[from:to], m.terms, 160)
	if from > 0 && !strings.HasPrefix(sn, "…") {
		sn = "…" + sn
	}
	if to < len(first) && !strings.HasSuffix(sn, "…") {
		sn += "…"
	}
	return sn, true
}

// foldIndex is the index of needle (lowered in ASCII) in h, ignoring
// ASCII case, or -1.
func foldIndex[S ~string | ~[]byte](h S, needle string) int {
	n := len(needle)
	if n == 0 {
		return 0
	}
	c0 := needle[0]
	letters := false
	for i := range n {
		if c := needle[i]; c >= 'a' && c <= 'z' {
			letters = true
			break
		}
	}
	for i := 0; i+n <= len(h); i++ {
		if lowerByte(h[i]) != c0 {
			continue
		}
		j := 1
		if letters {
			for j < n && lowerByte(h[i+j]) == needle[j] {
				j++
			}
		} else {
			for j < n && h[i+j] == needle[j] {
				j++
			}
		}
		if j == n {
			return i
		}
	}
	return -1
}

func lowerByte(c byte) byte {
	if c >= 'A' && c <= 'Z' {
		return c + 'a' - 'A'
	}
	return c
}

// likeClause is the condition on messages m that its content holds every
// term, as itself or JSON-escaped (SQLite's LIKE ignores ASCII case).
func (m *matcher) likeClause() (string, []any) {
	var conds []string
	var args []any
	for i, t := range m.terms {
		e := string(m.needle[i][1])
		if e == string(m.needle[i][0]) {
			conds = append(conds, `m.content LIKE ? ESCAPE '\'`)
			args = append(args, likeArg(t))
		} else {
			conds = append(conds, `(m.content LIKE ? ESCAPE '\' OR m.content LIKE ? ESCAPE '\')`)
			args = append(args, likeArg(t), likeArg(e))
		}
	}
	return strings.Join(conds, " AND "), args
}

// smallHits returns, for the conversations matching where (on sessions
// s) with a small (unpacked) message holding every term in what a person
// sees of it, the snippet of the first such message.
func (s *Store) smallHits(ctx context.Context, m *matcher, where []string, wargs []any) (map[string]string, error) {
	lc, args := m.likeClause()
	in := ""
	if len(where) > 0 {
		in = ` AND m.session_id IN (SELECT s.id` + convFrom + ` WHERE ` + strings.Join(where, " AND ") + `)`
		args = append(args, wargs...)
	}
	rows, err := s.db.QueryContext(ctx, `SELECT m.session_id, m.content FROM messages m WHERE m.body IS NULL AND `+lc+in+` ORDER BY m.session_id, m.created, m.rowid`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	hits := map[string]string{}
	for rows.Next() {
		var sid string
		var content sql.RawBytes
		if err := rows.Scan(&sid, &content); err != nil {
			return nil, err
		}
		if _, ok := hits[sid]; ok {
			continue
		}
		if sn, ok := m.snippet(content); ok {
			hits[sid] = sn
		}
	}
	return hits, rows.Err()
}

// packedHits looks into the packed messages of sessions, in their order,
// and returns, for those with one holding every term in what a person
// sees of it, the snippet of the first such message. Before each session
// it asks enough(i, hits found) and stops when that says so. It stops
// with ctx's error when ctx ends.
func (s *Store) packedHits(ctx context.Context, m *matcher, sessions []string, enough func(i, n int) bool) (map[string]string, error) {
	hits := map[string]string{}
	if len(sessions) == 0 {
		return hits, nil
	}
	stmt, err := s.db.PrepareContext(ctx, `SELECT body FROM messages WHERE session_id = ? AND body IS NOT NULL ORDER BY created, rowid`)
	if err != nil {
		return nil, err
	}
	defer stmt.Close()
	_, dec := zstdCodec()
	var buf []byte // one buffer for every row
	for i, sid := range sessions {
		if enough(i, len(hits)) {
			break
		}
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		sn, ok, err := func() (string, bool, error) {
			rows, err := stmt.QueryContext(ctx, sid)
			if err != nil {
				return "", false, err
			}
			defer rows.Close()
			for rows.Next() {
				var body sql.RawBytes
				if err := rows.Scan(&body); err != nil {
					return "", false, err
				}
				b, err := dec.DecodeAll(body, buf[:0])
				if err != nil {
					continue
				}
				buf = b
				if !m.mayHold(buf) {
					continue
				}
				if sn, ok := m.snippet(buf); ok {
					return sn, true, nil
				}
			}
			return "", false, rows.Err()
		}()
		if err != nil {
			return nil, err
		}
		if ok {
			hits[sid] = sn
		}
	}
	return hits, nil
}

// VisibleText is all a person sees of a message: text, thinking, each
// tool called with the strings of its input, each tool's output, and
// resources.
func VisibleText(blocks []Block) string {
	var b strings.Builder
	eachVisible(blocks, func(piece string) bool {
		b.WriteString(piece)
		b.WriteByte('\n')
		return true
	})
	return b.String()
}

// eachVisible calls fn with what a person sees of each block, while fn
// says go on.
func eachVisible(blocks []Block, fn func(string) bool) {
	for _, c := range blocks {
		var piece string
		switch c.Type {
		case "text", "reasoning":
			piece = c.Text
		case "thinking":
			piece = c.Thinking
		case "tool_use":
			var b strings.Builder
			b.WriteString(c.Name)
			if len(c.Input) > 0 {
				var v any
				if json.Unmarshal(c.Input, &v) == nil {
					inputStrings(&b, v)
				} else {
					b.WriteByte(' ')
					b.Write(c.Input)
				}
			}
			piece = b.String()
		case "tool_result":
			piece = c.Content
		case "resource":
			piece = c.Name + " " + c.Text
		default:
			continue
		}
		if !fn(piece) {
			return
		}
	}
}

// inputStrings writes the strings (and numbers) of a tool's input.
func inputStrings(b *strings.Builder, v any) {
	switch x := v.(type) {
	case string:
		b.WriteByte(' ')
		b.WriteString(x)
	case map[string]any:
		for _, e := range x {
			inputStrings(b, e)
		}
	case []any:
		for _, e := range x {
			inputStrings(b, e)
		}
	case float64, bool:
		bs, _ := json.Marshal(x)
		b.WriteByte(' ')
		b.Write(bs)
	}
}

// asciiLower appends src lowered in ASCII to dst (other bytes, UTF-8
// included, as they are).
func asciiLower(dst, src []byte) []byte {
	for _, c := range src {
		if c >= 'A' && c <= 'Z' {
			c += 'a' - 'A'
		}
		dst = append(dst, c)
	}
	return dst
}
