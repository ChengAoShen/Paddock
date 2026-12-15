package store

import (
	"context"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode/utf8"
)

// Conversation records (docs/archive/CONCEPTS-愿景-2026-11.md §5.4). Every session is a record
// of its own: its message tree, agent, model, device and usage. The tree
// on the board is only the links between sessions (parent, team); a
// record can leave its tree (detach), move to another project, be
// archived (off the board, still found by search) or deleted (soft for
// PurgeAfter, then purged).

// PurgeAfter is how long a deleted conversation is kept before it is
// purged for good.
const PurgeAfter = 30 * 24 * time.Hour

// indexInputCap is how much of a tool's name and of its input the search
// index holds: the start of a command or a path. The rest (file
// contents, long scripts; ACP names a tool call by its whole command)
// made up most of the index: migration 17 cut the input from 1024 and the
// name from no limit.
const indexInputCap = 256

// IndexText is the text of a message the search index holds: its text
// blocks, and the tools it called with the start of their names and
// input (indexInputCap), so huge inputs do not bloat the index. Thinking and
// tool results stay out.
func IndexText(blocks []Block) string {
	var b strings.Builder
	for _, c := range blocks {
		switch c.Type {
		case "text":
			b.WriteString(c.Text)
			b.WriteByte('\n')
		case "tool_use":
			b.WriteString(truncUTF8(c.Name, indexInputCap))
			if len(c.Input) > 0 && string(c.Input) != "null" && string(c.Input) != "{}" {
				in := truncUTF8(string(c.Input), indexInputCap)
				b.WriteByte(' ')
				b.WriteString(in)
			}
			b.WriteByte('\n')
		}
	}
	return strings.TrimSpace(b.String())
}

func truncUTF8(s string, n int) string {
	if len(s) <= n {
		return s
	}
	for n > 0 && !utf8.RuneStart(s[n]) {
		n--
	}
	return s[:n]
}

// backfillFTS indexes the messages that existed before the search index
// (migration 5), in one pass inside the migration's transaction.
func backfillFTS(tx *sql.Tx) error {
	rows, err := tx.Query(`SELECT rowid, content FROM messages`)
	if err != nil {
		return err
	}
	type item struct {
		rowid int64
		text  string
	}
	var items []item
	for rows.Next() {
		var id int64
		var content string
		if err := rows.Scan(&id, &content); err != nil {
			rows.Close()
			return err
		}
		var blocks []Block
		_ = json.Unmarshal([]byte(content), &blocks)
		if t := IndexText(blocks); t != "" {
			items = append(items, item{id, t})
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	st, err := tx.Prepare(`INSERT INTO message_fts(rowid, text) VALUES(?,?)`)
	if err != nil {
		return err
	}
	defer st.Close()
	for _, it := range items {
		if _, err := st.Exec(it.rowid, it.text); err != nil {
			return err
		}
	}
	return nil
}

// ConvFilter narrows the conversation list. List fields hold several
// values; empty fields match anything.
type ConvFilter struct {
	Query    string   // full-text search over message text, titles and names
	Projects []string // project ids
	Agents   []string // agent programs (claude, codex, ...)
	Devices  []string // devices ("local" is the Hub)
	Models   []string // models
	Status   string   // active (default), archived, deleted, all
	State    []string // session status: idle, running, exited, handed_off, ...
	// Live is agentd's status of every session it knows, by id, and
	// Absent the status of one it does not know. A row that keeps no
	// status of its own (an agentd session's, OwnStatus) shows and is
	// filtered by these: the store never holds a copy of it. Without Live
	// such rows show no status and State never matches them.
	Live     map[string]string
	Absent   string
	Kind     string    // agent (default), subagent, all
	Team     string    // one team's
	Imported string    // "" any; "1" imported only; or the source (claude, codex, ...)
	Since    time.Time // updated at or after
	Until    time.Time // updated before
	Cursor   string    // from the previous page's Next
	Limit    int       // default 50, at most 500
}

// ConvRow is one conversation in the list.
type ConvRow struct {
	ID          string    `json:"id"`
	Name        string    `json:"name,omitempty"`
	Title       string    `json:"title,omitempty"`
	Team        string    `json:"team,omitempty"`
	TaskID      string    `json:"task_id,omitempty"`
	TaskTitle   string    `json:"task_title,omitempty"`
	Project     string    `json:"project,omitempty"`
	ProjectName string    `json:"project_name,omitempty"`
	Kind        string    `json:"kind"`
	Role        string    `json:"role,omitempty"`
	Agent       string    `json:"agent,omitempty"`
	Model       string    `json:"model,omitempty"`
	Device      string    `json:"device"`
	Dir         string    `json:"dir,omitempty"`
	Status      string    `json:"status,omitempty"`
	Parent      string    `json:"parent,omitempty"`
	Origin      string    `json:"origin,omitempty"`
	Head        string    `json:"head,omitempty"`
	Messages    int       `json:"messages"`
	Children    int       `json:"children"`
	Archived    bool      `json:"archived,omitempty"`
	ArchivedAt  time.Time `json:"archived_at,omitzero"`
	DeletedAt   time.Time `json:"deleted_at,omitzero"`
	PurgeAt     time.Time `json:"purge_at,omitzero"`
	DetachedTo  []string  `json:"detached_to,omitempty"`
	Detached    string    `json:"detached_from,omitempty"`
	Imported    string    `json:"imported,omitempty"`
	SourceID    string    `json:"source_id,omitempty"`
	Snippet     string    `json:"snippet,omitempty"`
	Created     time.Time `json:"created"`
	Updated     time.Time `json:"updated"`
}

// ConvPage is a page of the list; Next is the cursor of the next page
// ("" at the end).
type ConvPage struct {
	Conversations []ConvRow `json:"conversations"`
	Next          string    `json:"next,omitempty"`
}

// projectExpr is a session's project: set on the session (moved,
// detached, imported), else its team's (task's), else the project of its
// repository.
const projectExpr = `COALESCE(NULLIF(s.project_id, ''), NULLIF(tm.project_id, ''), pr.id, '')`

const convFrom = ` FROM sessions s
	LEFT JOIN teams tm ON tm.id = s.team_id
	LEFT JOIN projects pr ON pr.repo = s.repo AND s.repo != ''`

// taskIDExpr is a team's id as a task: the id of the task record it was
// made with before 0.0.22, else its own (TaskOf).
const taskIDExpr = `COALESCE(NULLIF(tm.task_id, ''), tm.id, '')`

const convCols = `s.id, s.name, s.title, s.team_id, ` + taskIDExpr + `, COALESCE(tm.title, ''), ` + projectExpr + `,
	s.kind, s.role, s.agent, s.model, s.device, s.dir, s.status, s.parent_id, s.origin, s.head_message,
	s.archived, s.deleted, s.detached_from, s.imported, s.source_id, s.created, s.updated,
	(SELECT count(*) FROM messages WHERE session_id = s.id),
	(SELECT count(*) FROM sessions c WHERE c.parent_id = s.id)`

func scanConv(r scanner) (ConvRow, error) {
	var x ConvRow
	var arch, del, c, u string
	err := r.Scan(&x.ID, &x.Name, &x.Title, &x.Team, &x.TaskID, &x.TaskTitle, &x.Project, &x.Kind, &x.Role, &x.Agent,
		&x.Model, &x.Device, &x.Dir, &x.Status, &x.Parent, &x.Origin, &x.Head, &arch, &del, &x.Detached, &x.Imported,
		&x.SourceID, &c, &u, &x.Messages, &x.Children)
	if err != nil {
		return x, err
	}
	x.Created, x.Updated = parseTime(c), parseTime(u)
	if arch != "" {
		x.Archived, x.ArchivedAt = true, parseTime(arch)
	}
	if del != "" {
		x.DeletedAt = parseTime(del)
		x.PurgeAt = x.DeletedAt.Add(PurgeAfter)
	}
	return x, nil
}

func encodeCursor(updated, id string) string {
	return base64.RawURLEncoding.EncodeToString([]byte(updated + "\x00" + id))
}

func decodeCursor(c string) (string, string, error) {
	b, err := base64.RawURLEncoding.DecodeString(c)
	if err != nil {
		return "", "", errors.New("bad cursor")
	}
	u, id, ok := strings.Cut(string(b), "\x00")
	if !ok {
		return "", "", errors.New("bad cursor")
	}
	return u, id, nil
}

// searchTerms splits a query into terms (whitespace; "quoted phrases"
// kept whole).
func searchTerms(q string) []string {
	var out []string
	for q = strings.TrimSpace(q); q != ""; q = strings.TrimSpace(q) {
		if q[0] == '"' {
			if end := strings.IndexByte(q[1:], '"'); end >= 0 {
				if t := strings.TrimSpace(q[1 : end+1]); t != "" {
					out = append(out, t)
				}
				q = q[end+2:]
				continue
			}
			q = q[1:]
			continue
		}
		i := strings.IndexAny(q, " \t\n\r　")
		if i < 0 {
			i = len(q)
		}
		out = append(out, q[:i])
		q = q[i:]
	}
	return out
}

func likeArg(t string) string {
	r := strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)
	return "%" + r.Replace(t) + "%"
}

// matchClause is the condition on messages m that every term is in one
// message: terms of three or more characters through the trigram index,
// shorter ones (which a trigram index cannot look up) by LIKE on the
// stored content.
func matchClause(terms []string) (string, []any) {
	var fts []string
	var conds []string
	var args []any
	for _, t := range terms {
		if utf8.RuneCountInString(t) >= 3 {
			fts = append(fts, `"`+strings.ReplaceAll(t, `"`, `""`)+`"`)
		} else {
			conds = append(conds, `m.content LIKE ? ESCAPE '\'`)
			args = append(args, likeArg(t))
		}
	}
	if len(fts) > 0 {
		conds = append([]string{`m.rowid IN (SELECT rowid FROM message_fts WHERE message_fts MATCH ?)`}, conds...)
		args = append([]any{strings.Join(fts, " AND ")}, args...)
	}
	return strings.Join(conds, " AND "), args
}

// ListConversations lists conversations matching f, most recently
// updated first, a page at a time.
func (s *Store) ListConversations(f ConvFilter) (ConvPage, error) {
	return s.ListConversationsCtx(context.Background(), f)
}

// ListConversationsCtx is ListConversations that stops when ctx ends (a
// search a newer one replaced).
func (s *Store) ListConversationsCtx(ctx context.Context, f ConvFilter) (ConvPage, error) {
	var where []string
	var args []any
	in := func(col string, vals []string) {
		var keep []string
		for _, v := range vals {
			if v = strings.TrimSpace(v); v != "" {
				keep = append(keep, v)
			}
		}
		if len(keep) == 0 {
			return
		}
		where = append(where, col+` IN (`+strings.TrimSuffix(strings.Repeat("?,", len(keep)), ",")+`)`)
		for _, v := range keep {
			args = append(args, v)
		}
	}
	switch f.Status {
	case "", "active":
		where = append(where, `s.archived = ''`, `s.deleted = ''`)
	case "archived":
		where = append(where, `s.archived != ''`, `s.deleted = ''`)
	case "deleted":
		where = append(where, `s.deleted != ''`)
	case "all":
		where = append(where, `s.deleted = ''`)
	default:
		return ConvPage{}, fmt.Errorf("status must be active, archived, deleted or all, not %q", f.Status)
	}
	switch f.Kind {
	case "", KindAgent:
		where = append(where, `s.kind = 'agent'`)
	case KindSubagent:
		where = append(where, `s.kind = 'subagent'`)
	case "all":
		where = append(where, `s.kind NOT IN ('side', 'secretary')`) // side threads are their parent's, the secretary the Hub's: never listed
	default:
		return ConvPage{}, fmt.Errorf("kind must be agent, subagent or all, not %q", f.Kind)
	}
	in(projectExpr, f.Projects)
	in(`s.agent`, f.Agents)
	in(`s.device`, f.Devices)
	in(`s.model`, f.Models)
	if where1, args1 := stateClause(f); where1 != "" {
		where, args = append(where, where1), append(args, args1...)
	}
	if f.Team != "" {
		where, args = append(where, `s.team_id = ?`), append(args, f.Team)
	}
	switch f.Imported {
	case "":
	case "1", "true", "yes":
		where = append(where, `s.imported != ''`)
	default:
		where, args = append(where, `s.imported = ?`), append(args, f.Imported)
	}
	if !f.Since.IsZero() {
		where, args = append(where, `s.updated >= ?`), append(args, ts(f.Since))
	}
	if !f.Until.IsZero() {
		where, args = append(where, `s.updated < ?`), append(args, ts(f.Until))
	}
	if f.Cursor != "" {
		u, id, err := decodeCursor(f.Cursor)
		if err != nil {
			return ConvPage{}, err
		}
		where = append(where, `(s.updated < ? OR (s.updated = ? AND s.id < ?))`)
		args = append(args, u, u, id)
	}
	limit := f.Limit
	if limit <= 0 {
		limit = 50
	}
	limit = min(limit, 500)
	terms := searchTerms(f.Query)
	var mc string
	var margs []any
	var scanned map[string]string
	var list []ConvRow
	var updated []string
	if len(terms) == 0 {
		var err error
		if list, updated, err = s.convRows(ctx, where, args, limit+1); err != nil {
			return ConvPage{}, err
		}
	} else {
		mc, margs = matchClause(terms)
		var err error
		if list, updated, scanned, err = s.searchRows(ctx, where, args, terms, mc, margs, limit); err != nil {
			return ConvPage{}, err
		}
	}
	page := ConvPage{Conversations: list}
	if len(page.Conversations) > limit {
		page.Conversations = page.Conversations[:limit]
		last := page.Conversations[limit-1]
		page.Next = encodeCursor(s.rawUpdated(last.ID, updated[limit-1]), last.ID)
	}
	if err := s.fillRows(page.Conversations, terms, mc, margs, scanned); err != nil {
		return ConvPage{}, err
	}
	if f.Live != nil {
		for i := range page.Conversations {
			x := &page.Conversations[i]
			x.Status = LiveStatus(x.Kind, x.Status, f.Live, f.Absent, x.ID)
		}
	}
	return page, nil
}

// LiveStatus is the status a row shows: its own when it keeps one
// (OwnStatus), else agentd's (live[id]), else absent.
func LiveStatus(kind, own string, live map[string]string, absent, id string) string {
	if OwnStatus(kind, own) {
		return own
	}
	if st, ok := live[id]; ok {
		return st
	}
	return absent
}

// stateClause is the State filter: a row's own status, or for a row that
// keeps none, agentd's (Live, else Absent).
func stateClause(f ConvFilter) (string, []any) {
	var want []string
	for _, v := range f.State {
		if v = strings.TrimSpace(v); v != "" {
			want = append(want, v)
		}
	}
	if len(want) == 0 {
		return "", nil
	}
	marks := func(n int) string { return strings.TrimSuffix(strings.Repeat("?,", n), ",") }
	var args []any
	for _, v := range want {
		args = append(args, v)
	}
	if f.Live == nil {
		return `s.status IN (` + marks(len(want)) + `)`, args
	}
	// a row's own status only where it keeps one (OwnStatus): a value
	// left in an agentd session's row by an older Paddock is never read
	own := `(` + ownSQL + `) AND s.status IN (` + marks(len(want)) + `)`
	var live, known []any
	for id, st := range f.Live {
		known = append(known, id)
		if slices.Contains(want, st) {
			live = append(live, id)
		}
	}
	var theirs []string
	if len(live) > 0 {
		theirs = append(theirs, `s.id IN (`+marks(len(live))+`)`)
		args = append(args, live...)
	}
	if f.Absent != "" && slices.Contains(want, f.Absent) {
		if len(known) > 0 {
			theirs = append(theirs, `s.id NOT IN (`+marks(len(known))+`)`)
			args = append(args, known...)
		} else {
			theirs = append(theirs, `1`)
		}
	}
	if len(theirs) == 0 {
		return own, args
	}
	return `((` + own + `) OR (NOT (` + ownSQL + `) AND (` + strings.Join(theirs, " OR ") + `)))`, args
}

// ownSQL is OwnStatus in SQL.
const ownSQL = `s.kind = 'subagent' OR s.status IN ('` + StatusHandedOff + `', '` + StatusImported + `')`

// rawUpdated is the stored text of a session's updated time (the cursor
// compares stored text).
func (s *Store) rawUpdated(id, fallback string) string {
	var u string
	if s.db.QueryRow(`SELECT updated FROM sessions WHERE id=?`, id).Scan(&u) == nil {
		return u
	}
	return fallback
}

// convRows reads the conversations matching where, most recently updated
// first, at most n, with their stored updated times.
func (s *Store) convRows(ctx context.Context, where []string, args []any, n int) ([]ConvRow, []string, error) {
	q := `SELECT ` + convCols + convFrom
	if len(where) > 0 {
		q += ` WHERE ` + strings.Join(where, " AND ")
	}
	q += ` ORDER BY s.updated DESC, s.id DESC LIMIT ?`
	rows, err := s.db.QueryContext(ctx, q, append(slices.Clip(args), n)...)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	list := []ConvRow{}
	var updated []string
	for rows.Next() {
		x, err := scanConv(rows)
		if err != nil {
			return nil, nil, err
		}
		list = append(list, x)
		updated = append(updated, ts(x.Updated))
	}
	return list, updated, rows.Err()
}

// searchRows is the first limit+1 conversations matching where that
// hold every term (searchscan.go): found by the index, the stubs, a
// title, a small row's whole JSON, or else a packed row's, which is read
// only for conversations that may still come into the page. scanned is
// the snippet of the conversations found past the index.
func (s *Store) searchRows(ctx context.Context, where []string, args []any, terms []string, mc string, margs []any, limit int) (list []ConvRow, updated []string, scanned map[string]string, err error) {
	m := newMatcher(terms)
	if scanned, err = s.smallHits(ctx, m, where, args); err != nil {
		return
	}
	ids := make([]string, 0, len(scanned))
	for id := range scanned {
		ids = append(ids, id)
	}
	var meta []string
	var metaArgs []any
	for _, t := range terms {
		meta = append(meta, `(s.title || char(10) || s.name || char(10) || s.task || char(10) || COALESCE(tm.title, '')) LIKE ? ESCAPE '\'`)
		metaArgs = append(metaArgs, likeArg(t))
	}
	found := `(s.id IN (SELECT m.session_id FROM messages m WHERE m.body IS NOT NULL AND ` + mc + `) OR s.id IN (SELECT value FROM json_each(?)) OR (` + strings.Join(meta, " AND ") + `))`
	fargs := append(append(append(slices.Clip(args), margs...), mustJSON(ids)), metaArgs...)
	if list, updated, err = s.convRows(ctx, append(slices.Clip(where), found), fargs, limit+1); err != nil {
		return
	}
	// The conversations with packed rows that may still come into the
	// page, newest first: not found yet, and newer than the page's last
	// row when the page is full.
	have := make([]string, len(list))
	for i, x := range list {
		have[i] = x.ID
	}
	type key struct{ updated, id string }
	newer := func(a, b key) bool { return a.updated > b.updated || (a.updated == b.updated && a.id > b.id) }
	var page []key // the page's rows as SQL orders them
	if len(list) > 0 {
		raw := map[string]string{}
		rows, qerr := s.db.QueryContext(ctx, `SELECT id, updated FROM sessions WHERE id IN (SELECT value FROM json_each(?))`, mustJSON(have))
		if qerr != nil {
			return nil, nil, nil, qerr
		}
		for rows.Next() {
			var id, u string
			if rows.Scan(&id, &u) == nil {
				raw[id] = u
			}
		}
		rows.Close()
		for _, x := range list {
			page = append(page, key{raw[x.ID], x.ID})
		}
	}
	pw := append(slices.Clip(where), `s.id IN (SELECT session_id FROM messages WHERE body IS NOT NULL)`, `s.id NOT IN (SELECT value FROM json_each(?))`)
	pargs := append(slices.Clip(args), mustJSON(have))
	if len(page) > limit {
		b := page[limit-1]
		pw = append(pw, `(s.updated > ? OR (s.updated = ? AND s.id > ?))`)
		pargs = append(pargs, b.updated, b.updated, b.id)
	}
	rows, err := s.db.QueryContext(ctx, `SELECT s.id, s.updated`+convFrom+` WHERE `+strings.Join(pw, " AND ")+` ORDER BY s.updated DESC, s.id DESC`, pargs...)
	if err != nil {
		return
	}
	var cands []key
	for rows.Next() {
		var k key
		if err = rows.Scan(&k.id, &k.updated); err != nil {
			rows.Close()
			return
		}
		cands = append(cands, k)
	}
	rows.Close()
	if err = rows.Err(); err != nil {
		return
	}
	sess := make([]string, len(cands))
	for i, k := range cands {
		sess[i] = k.id
	}
	// Enough once the hits and the page's rows newer than the next
	// conversation fill the page and one more (the next page's cursor).
	j := 0
	enough := func(i, n int) bool {
		for j < len(page) && newer(page[j], cands[i]) {
			j++
		}
		return j+n >= limit+1
	}
	packed, err := s.packedHits(ctx, m, sess, enough)
	if err != nil || len(packed) == 0 {
		return
	}
	for id, sn := range packed {
		scanned[id] = sn
		have = append(have, id)
	}
	list, updated, err = s.convRows(ctx, append(slices.Clip(where), `s.id IN (SELECT value FROM json_each(?))`), append(slices.Clip(args), mustJSON(have)), limit+1)
	return
}

// fillRows adds project names, detached trees and search snippets.
func (s *Store) fillRows(list []ConvRow, terms []string, mc string, margs []any, scanned map[string]string) error {
	if len(list) == 0 {
		return nil
	}
	names := map[string]string{}
	if ps, err := s.Projects(); err == nil {
		for _, p := range ps {
			names[p.ID] = p.Name
		}
	}
	for i := range list {
		x := &list[i]
		x.ProjectName = names[x.Project]
		if rows, err := s.db.Query(`SELECT id FROM sessions WHERE detached_from=? AND deleted='' ORDER BY created`, x.ID); err == nil {
			for rows.Next() {
				var id string
				if rows.Scan(&id) == nil {
					x.DetachedTo = append(x.DetachedTo, id)
				}
			}
			rows.Close()
		}
		if len(terms) == 0 {
			continue
		}
		if sn, ok := scanned[x.ID]; ok { // of the first message showing every term
			x.Snippet = sn
			continue
		}
		// found by the index or a stub: the snippet is made of the stub
		// (what the index holds is in it), not the whole row
		var content string
		err := s.db.QueryRow(`SELECT m.content FROM messages m WHERE m.session_id = ? AND `+mc+` ORDER BY m.created LIMIT 1`,
			append([]any{x.ID}, margs...)...).Scan(&content)
		if err != nil {
			continue
		}
		var blocks []Block
		_ = json.Unmarshal([]byte(content), &blocks)
		x.Snippet = Snippet(VisibleText(blocks), terms, 160)
	}
	return nil
}

// Snippet is the part of text around the first term found, about width
// characters, with "…" where it was cut.
func Snippet(text string, terms []string, width int) string {
	text = strings.Join(strings.Fields(text), " ")
	low := strings.ToLower(text)
	at := -1
	for _, t := range terms {
		if i := strings.Index(low, strings.ToLower(t)); i >= 0 && (at < 0 || i < at) {
			at = i
		}
	}
	r := []rune(text)
	if at < 0 {
		if len(r) > width {
			return string(r[:width]) + "…"
		}
		return text
	}
	pos := utf8.RuneCountInString(text[:at])
	start := max(0, pos-width/3)
	end := min(len(r), start+width)
	out := string(r[start:end])
	if start > 0 {
		out = "…" + out
	}
	if end < len(r) {
		out += "…"
	}
	return out
}

// Conversation is one record by id (deleted ones included).
func (s *Store) Conversation(id string) (ConvRow, error) {
	x, err := scanConv(s.db.QueryRow(`SELECT `+convCols+convFrom+` WHERE s.id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return x, fmt.Errorf("conversation %s: %w", id, ErrNotFound)
	}
	if err != nil {
		return x, err
	}
	list := []ConvRow{x}
	_ = s.fillRows(list, nil, "", nil, nil)
	return list[0], nil
}

// Subtree is id and every session under it (by parent), parents first.
func (s *Store) Subtree(id string) ([]string, error) {
	out := []string{id}
	seen := map[string]bool{id: true}
	for i := 0; i < len(out) && len(out) < 100000; i++ {
		rows, err := s.db.Query(`SELECT id FROM sessions WHERE parent_id = ?`, out[i])
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			var c string
			if rows.Scan(&c) == nil && !seen[c] {
				seen[c] = true
				out = append(out, c)
			}
		}
		rows.Close()
	}
	return out, nil
}

// inTx runs fn in one transaction under the store lock.
func (s *Store) inTx(fn func(tx *sql.Tx) error) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	if err := fn(tx); err != nil {
		tx.Rollback()
		return err
	}
	return tx.Commit()
}

func execEach(tx *sql.Tx, q string, ids []string, args ...any) error {
	st, err := tx.Prepare(q)
	if err != nil {
		return err
	}
	defer st.Close()
	for _, id := range ids {
		if _, err := st.Exec(append(append([]any(nil), args...), id)...); err != nil {
			return err
		}
	}
	return nil
}

// SetArchived archives (or brings back) sessions.
func (s *Store) SetArchived(ids []string, archived bool) error {
	v := ""
	if archived {
		v = now()
	}
	return s.inTx(func(tx *sql.Tx) error {
		if archived {
			return execEach(tx, `UPDATE sessions SET archived=? WHERE id=? AND archived=''`, ids, v)
		}
		return execEach(tx, `UPDATE sessions SET archived='' WHERE id=?`, ids)
	})
}

// Hidden lists the sessions off the lists: archived or deleted (not yet
// purged).
func (s *Store) Hidden() ([]string, error) {
	rows, err := s.db.Query(`SELECT id FROM sessions WHERE archived != '' OR deleted != ''`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []string{}
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out = append(out, id)
	}
	return out, rows.Err()
}

// DeletedIDs is the set of sessions soft-deleted and not yet purged.
func (s *Store) DeletedIDs() (map[string]bool, error) {
	rows, err := s.db.Query(`SELECT id FROM sessions WHERE deleted != ''`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]bool{}
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out[id] = true
	}
	return out, rows.Err()
}

// SoftDelete marks sessions deleted; they are purged PurgeAfter later.
func (s *Store) SoftDelete(ids []string) error {
	return s.inTx(func(tx *sql.Tx) error {
		return execEach(tx, `UPDATE sessions SET deleted=? WHERE id=? AND deleted=''`, ids, now())
	})
}

// Undelete brings back soft-deleted sessions.
func (s *Store) Undelete(ids []string) error {
	return s.inTx(func(tx *sql.Tx) error { return execEach(tx, `UPDATE sessions SET deleted='' WHERE id=?`, ids) })
}

// Expired lists the sessions deleted before t.
func (s *Store) Expired(t time.Time) ([]string, error) {
	rows, err := s.db.Query(`SELECT id FROM sessions WHERE deleted != '' AND deleted < ?`, ts(t))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out = append(out, id)
	}
	return out, rows.Err()
}

// Purge removes sessions for good: their messages and search entries,
// attachment links, usage, deliverables and bus inbox entries, in one
// transaction. Attachment files are content-addressed and shared; the
// hashes no message refers to any more are returned for the caller to
// drop.
func (s *Store) Purge(ids []string) (orphans []string, err error) {
	if len(ids) == 0 {
		return nil, nil
	}
	err = s.inTx(func(tx *sql.Tx) error {
		var hashes []string
		for _, id := range ids {
			rows, err := tx.Query(`SELECT m.rowid, m.id FROM messages m WHERE m.session_id=?`, id)
			if err != nil {
				return err
			}
			var rowids []int64
			var mids []string
			for rows.Next() {
				var r int64
				var mid string
				if err := rows.Scan(&r, &mid); err != nil {
					rows.Close()
					return err
				}
				rowids, mids = append(rowids, r), append(mids, mid)
			}
			rows.Close()
			for _, r := range rowids {
				if _, err := tx.Exec(`DELETE FROM message_fts WHERE rowid=?`, r); err != nil {
					return err
				}
			}
			for _, mid := range mids {
				hr, err := tx.Query(`SELECT hash FROM message_attachments WHERE message_id=?`, mid)
				if err != nil {
					return err
				}
				for hr.Next() {
					var h string
					if hr.Scan(&h) == nil {
						hashes = append(hashes, h)
					}
				}
				hr.Close()
				if _, err := tx.Exec(`DELETE FROM message_attachments WHERE message_id=?`, mid); err != nil {
					return err
				}
			}
			for _, q := range []string{
				`DELETE FROM messages WHERE session_id=?`,
				`DELETE FROM usage WHERE session_id=?`,
				`DELETE FROM deliverable_versions WHERE deliverable_id IN (SELECT id FROM deliverables WHERE session_id=?)`,
				`DELETE FROM deliverables WHERE session_id=?`,
				`DELETE FROM inbox WHERE recipient=?`,
				`UPDATE sessions SET detached_from='' WHERE detached_from=?`,
				`UPDATE sessions SET parent_id='' WHERE parent_id=?`,
				`DELETE FROM sessions WHERE id=?`,
			} {
				if _, err := tx.Exec(q, id); err != nil {
					return err
				}
			}
		}
		// seats: one whose current went sits its latest conversation left;
		// one with none left goes
		for _, q := range []string{
			`UPDATE seats SET current = COALESCE((SELECT x.id FROM sessions x WHERE x.seat_id = seats.id ORDER BY x.created DESC LIMIT 1), current)
				WHERE current NOT IN (SELECT id FROM sessions)`,
			`DELETE FROM seats WHERE NOT EXISTS (SELECT 1 FROM sessions x WHERE x.seat_id = seats.id)`,
		} {
			if _, err := tx.Exec(q); err != nil {
				return err
			}
		}
		for _, h := range hashes {
			var n int
			if err := tx.QueryRow(`SELECT count(*) FROM message_attachments WHERE hash=?`, h).Scan(&n); err != nil {
				return err
			}
			if n == 0 {
				orphans = append(orphans, h)
				if _, err := tx.Exec(`DELETE FROM attachments WHERE hash=?`, h); err != nil {
					return err
				}
			}
		}
		return nil
	})
	return orphans, err
}

// SessionProjects is the project of every listed session (not archived or
// deleted) by id, as the conversation list reads it (projectExpr): set on
// the session, else its team's task's, else its repository's. One query;
// sessions in no project are left out.
func (s *Store) SessionProjects() (map[string]string, error) {
	rows, err := s.db.Query(`SELECT s.id, ` + projectExpr + convFrom + ` WHERE s.archived = '' AND s.deleted = ''`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]string{}
	for rows.Next() {
		var id, p string
		if err := rows.Scan(&id, &p); err != nil {
			return nil, err
		}
		if p != "" {
			out[id] = p
		}
	}
	return out, rows.Err()
}

// SetProject sets the project of sessions explicitly.
func (s *Store) SetProject(ids []string, project string) error {
	return s.inTx(func(tx *sql.Tx) error {
		return execEach(tx, `UPDATE sessions SET project_id=?, updated=? WHERE id=?`, ids, project, now())
	})
}

// Detach makes id (with everything under it) a tree of its own: it
// leaves its parent and its team, keeps its project (now set on it),
// and remembers where it came from. project, when set, moves it there.
func (s *Store) Detach(id, project string) error {
	x, err := s.Conversation(id)
	if err != nil {
		return err
	}
	if project == "" {
		project = x.Project
	}
	sub, err := s.Subtree(id)
	if err != nil {
		return err
	}
	return s.inTx(func(tx *sql.Tx) error {
		t := now()
		if _, err := tx.Exec(`UPDATE sessions SET detached_from=CASE WHEN parent_id != '' THEN parent_id ELSE detached_from END,
			parent_id='', updated=? WHERE id=?`, t, id); err != nil {
			return err
		}
		if _, err := tx.Exec(`UPDATE seats SET parent='', updated=? WHERE id=(SELECT seat_id FROM sessions WHERE id=?)`, t, id); err != nil {
			return err
		}
		if err := execEach(tx, `UPDATE seats SET team_id='', updated=? WHERE id=(SELECT seat_id FROM sessions WHERE id=?)`, sub, t); err != nil {
			return err
		}
		return execEach(tx, `UPDATE sessions SET team_id='', project_id=?, updated=? WHERE id=?`, sub, project, t)
	})
}

// AttachTo hangs id (and everything under it) below parent: into the
// parent's team and project.
func (s *Store) AttachTo(id, parent string) error {
	if id == parent {
		return errors.New("a conversation cannot be attached to itself")
	}
	p, err := s.Conversation(parent)
	if err != nil {
		return err
	}
	sub, err := s.Subtree(id)
	if err != nil {
		return err
	}
	for _, x := range sub {
		if x == parent {
			return errors.New("cannot attach a conversation below its own subtree")
		}
	}
	return s.inTx(func(tx *sql.Tx) error {
		t := now()
		if _, err := tx.Exec(`UPDATE sessions SET parent_id=?, updated=? WHERE id=?`, parent, t, id); err != nil {
			return err
		}
		project := p.Project
		if p.Team != "" {
			project = "" // the team's task says it
		}
		if _, err := tx.Exec(`UPDATE seats SET parent=COALESCE((SELECT seat_id FROM sessions WHERE id=?), ''), updated=? WHERE id=(SELECT seat_id FROM sessions WHERE id=?)`, parent, t, id); err != nil {
			return err
		}
		if err := execEach(tx, `UPDATE seats SET team_id=?, updated=? WHERE id=(SELECT seat_id FROM sessions WHERE id=?)`, sub, p.Team, t); err != nil {
			return err
		}
		return execEach(tx, `UPDATE sessions SET team_id=?, project_id=?, updated=? WHERE id=?`, sub, p.Team, project, t)
	})
}

// ProjectByID finds a project (Project, its id named in the not-found
// error).
func (s *Store) ProjectByID(id string) (Project, error) {
	p, err := s.Project(id)
	if errors.Is(err, ErrNotFound) {
		return p, fmt.Errorf("project %s: %w", id, ErrNotFound)
	}
	return p, err
}

// ImportSource says where an imported conversation came from.
type ImportSource struct {
	Source string // claude, codex, gemini, opencode, paddock
	ID     string // the conversation's id there
	Hash   string // content hash of what was imported
}

// FindImport finds the session a conversation was imported into.
func (s *Store) FindImport(source, id string) (session, hash string, err error) {
	err = s.db.QueryRow(`SELECT id, source_hash FROM sessions WHERE imported=? AND source_id=? ORDER BY created LIMIT 1`, source, id).Scan(&session, &hash)
	if errors.Is(err, sql.ErrNoRows) {
		return "", "", ErrNotFound
	}
	return session, hash, err
}

// FindImportHash finds a session imported with this content hash.
func (s *Store) FindImportHash(hash string) (string, error) {
	var id string
	err := s.db.QueryRow(`SELECT id FROM sessions WHERE source_hash=? AND source_hash != '' LIMIT 1`, hash).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return "", ErrNotFound
	}
	return id, err
}

// PutConversation writes a whole conversation in one transaction: the
// session row (times as given), its messages (ids, parents and times as
// given; the head is x.Head, or the last message) and their search
// entries. With replace an existing session of that id loses its old
// messages first; without it an existing id is an error.
func (s *Store) PutConversation(x Session, msgs []Message, src ImportSource, project string, replace bool) error {
	if x.ID == "" {
		return errors.New("conversation needs an id")
	}
	if x.Kind == "" {
		x.Kind = KindAgent
	}
	if x.Device == "" {
		x.Device = "local"
	}
	if x.Created.IsZero() {
		x.Created = time.Now().UTC()
	}
	if x.Updated.IsZero() {
		x.Updated = x.Created
	}
	if x.Head == "" && len(msgs) > 0 {
		x.Head = msgs[len(msgs)-1].ID
	}
	return s.inTx(func(tx *sql.Tx) error {
		var n int
		if err := tx.QueryRow(`SELECT count(*) FROM sessions WHERE id=?`, x.ID).Scan(&n); err != nil {
			return err
		}
		if n > 0 && !replace {
			return fmt.Errorf("session %s exists", x.ID)
		}
		if n > 0 {
			if _, err := tx.Exec(`DELETE FROM message_fts WHERE rowid IN (SELECT rowid FROM messages WHERE session_id=?)`, x.ID); err != nil {
				return err
			}
			if _, err := tx.Exec(`DELETE FROM message_attachments WHERE message_id IN (SELECT id FROM messages WHERE session_id=?)`, x.ID); err != nil {
				return err
			}
			if _, err := tx.Exec(`DELETE FROM messages WHERE session_id=?`, x.ID); err != nil {
				return err
			}
			if _, err := tx.Exec(`DELETE FROM sessions WHERE id=?`, x.ID); err != nil {
				return err
			}
		}
		if _, err := tx.Exec(`INSERT INTO sessions(`+sessionCols+`, project_id, imported, source_id, source_hash)
			VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
			x.ID, x.Team, x.Parent, x.Kind, x.Role, x.Name, x.Agent, x.Model, x.Device, x.Dir, x.Repo, x.Worktree, x.Branch,
			x.Title, x.Status, x.Head, x.ForkedFrom, x.Origin, x.ToolCall, x.ReportStatus, x.ReportSummary, x.ImportedSeq,
			ts(x.Created), ts(x.Updated), x.NameSource, x.DelegatedBy, x.TaskText, x.Seat, project, src.Source, src.ID, src.Hash); err != nil {
			return err
		}
		for _, m := range msgs {
			m.Session = x.ID
			if m.Content == nil {
				m.Content = []Block{}
			}
			if m.Created.IsZero() {
				m.Created = x.Created
			}
			if err := insertMessage(tx, m); err != nil {
				return err
			}
		}
		return nil
	})
}

// AppendMessages adds messages to a session in one transaction (each
// naming its parent; "" chains onto the previous one, the first onto the
// head) and moves the head to the last. Used for turns typed in an
// agent's own interface, batched.
func (s *Store) AppendMessages(session string, msgs []Message) ([]Message, error) {
	if len(msgs) == 0 {
		return nil, nil
	}
	x, err := s.Session(session)
	if err != nil {
		return nil, err
	}
	out := make([]Message, 0, len(msgs))
	err = s.inTx(func(tx *sql.Tx) error {
		parent := x.Head
		for _, m := range msgs {
			m.Session = session
			if m.ID == "" {
				m.ID = NewID("m_")
			}
			if m.Parent == "" {
				m.Parent = parent
			}
			if m.Content == nil {
				m.Content = []Block{}
			}
			if m.Created.IsZero() {
				m.Created = time.Now().UTC()
			}
			if err := insertMessage(tx, m); err != nil {
				return err
			}
			parent = m.ID
			out = append(out, m)
		}
		_, err := tx.Exec(`UPDATE sessions SET head_message=?, updated=? WHERE id=?`, parent, now(), session)
		return err
	})
	return out, err
}

// SetTitle sets a session's title.
func (s *Store) SetTitle(id, title string) error {
	_, err := s.db.Exec(`UPDATE sessions SET title=? WHERE id=?`, title, id)
	return err
}

// ArchivedBefore is the conversations archived before t and not deleted:
// the ones the log cleanup (team/cachegc.go) may purge, oldest first.
func (s *Store) ArchivedBefore(t time.Time) ([]string, error) {
	rows, err := s.db.Query(`SELECT id FROM sessions WHERE archived != '' AND archived < ? AND deleted = '' ORDER BY archived`, ts(t))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out = append(out, id)
	}
	return out, rows.Err()
}

// ReferencedHashes is every attachment hash the database refers to: the
// links of messages, the deliverables' versions, and any 64-hex word in a
// message, a bus message, a team event or a stored value (an image block
// names its hash in its JSON). The attachment files nobody else names are
// the cleanup's to remove.
func (s *Store) ReferencedHashes() (map[string]bool, error) {
	out := map[string]bool{}
	for _, q := range []string{
		`SELECT hash FROM message_attachments`,
		`SELECT hash FROM deliverable_versions`,
		`SELECT attachments FROM bus_messages WHERE attachments != '[]'`,
		`SELECT content FROM messages WHERE content LIKE '%hash%'`,
		`SELECT data FROM team_events WHERE data LIKE '%hash%'`,
		`SELECT value FROM kv WHERE value LIKE '%hash%'`,
	} {
		rows, err := s.db.Query(q)
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			var v string
			if err := rows.Scan(&v); err != nil {
				rows.Close()
				return nil, err
			}
			HexWords([]byte(v), out)
		}
		if err := rows.Err(); err != nil {
			rows.Close()
			return nil, err
		}
		rows.Close()
	}
	return out, nil
}

// HexWords adds to into every run of exactly 64 lowercase hex digits in b
// (a SHA-256 as attachments are named).
func HexWords(b []byte, into map[string]bool) {
	run := 0
	for i, c := range b {
		if c >= '0' && c <= '9' || c >= 'a' && c <= 'f' {
			run++
			continue
		}
		if run == 64 {
			into[string(b[i-64:i])] = true
		}
		run = 0
	}
	if run == 64 {
		into[string(b[len(b)-64:])] = true
	}
}
