// Package store is Paddock's unified session store: one SQLite database
// (modernc.org/sqlite, no cgo) under config.Home() holding the concept
// model of CONCEPTS-愿景-2026-11 (git history) §1 — workspaces, projects, tasks, teams and
// agent sessions (sub-agents link to their parent) — and every
// conversation as a tree of messages: each message names its parent, a
// session points at its current leaf (head), so forks and rewinds never
// lose history. It also keeps the team bus (messages and inboxes), team
// events, deliverables with versions, usage and attachments by hash.
// A large message is kept compressed, with a stub for SQL to search
// (pack.go); the free pages of deletes go back to the disk (Reclaim).
//
// agentd's per-session events.jsonl stays the raw log; the store is built
// from it (see internal/team's importer) and can be rebuilt any time.
// An agentd session's status is agentd's alone and is not kept here
// (OwnStatus; docs/DESIGN-代码结构.md 六).
package store

import (
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"time"

	_ "modernc.org/sqlite" // database/sql driver "sqlite"

	"paddock/internal/approvalrule"
	"paddock/internal/changed"
)

// ErrNotFound is returned when a row does not exist (agentd's, so a
// rule store's answer means the same there).
var ErrNotFound = approvalrule.ErrNotFound

// Store is the database.
type Store struct {
	db *sql.DB
	mu sync.Mutex // serializes read-modify-write sequences (heads, versions)

	// changes and deadlines are notified on writes (changes.go).
	changes   atomic.Pointer[changed.Signal]
	deadlines changed.Signal
}

// Open opens (creating and migrating) the database at path.
func Open(path string) (*Store, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, err
	}
	dsn := "file:" + path + "?" + Pragmas + "&_pragma=foreign_keys(1)"
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1) // one writer; WAL keeps readers cheap and avoids SQLITE_BUSY
	s := &Store{db: db}
	if err := s.migrate(); err != nil {
		db.Close()
		return nil, fmt.Errorf("store migrate: %w", err)
	}
	_ = IncrementalVacuum(db)
	return s, nil
}

// IncrementalVacuum turns on auto_vacuum = INCREMENTAL in db, so the pages
// freed by deletes can be given back to the disk (Reclaim). An existing
// database needs one full VACUUM for it to take effect: done here once,
// outside any transaction, then the log it grew is folded and cut. When
// that fails (no room for the copy, another program has it open) the
// database stays as it was and the next open tries again.
func IncrementalVacuum(db *sql.DB) error {
	var mode int
	if err := db.QueryRow(`PRAGMA auto_vacuum`).Scan(&mode); err != nil {
		return err
	}
	if mode == 2 {
		return nil
	}
	if _, err := db.Exec(`PRAGMA auto_vacuum = INCREMENTAL`); err != nil {
		return err
	}
	if _, err := db.Exec(`VACUUM`); err != nil {
		return err
	}
	_, err := db.Exec(`PRAGMA wal_checkpoint(TRUNCATE)`)
	return err
}

// FreePages gives db's free pages back to the disk (an incremental
// vacuum) and says how many bytes went.
func FreePages(db *sql.DB) (int64, error) {
	var free, size int64
	if err := db.QueryRow(`PRAGMA freelist_count`).Scan(&free); err != nil {
		return 0, err
	}
	if err := db.QueryRow(`PRAGMA page_size`).Scan(&size); err != nil {
		return 0, err
	}
	if free == 0 {
		return 0, nil
	}
	if _, err := db.Exec(`PRAGMA incremental_vacuum`); err != nil {
		return 0, err
	}
	var left int64
	if err := db.QueryRow(`PRAGMA freelist_count`).Scan(&left); err != nil {
		return 0, err
	}
	_, _ = db.Exec(`PRAGMA wal_checkpoint(TRUNCATE)`)
	return (free - left) * size, nil
}

// Reclaim gives the database's free pages back to the disk (the daily
// housekeeping runs it, after the cleanup deleted what it purges) and
// says how many bytes went.
func (s *Store) Reclaim() (int64, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return FreePages(s.db)
}

// Close closes the database.
func (s *Store) Close() error { return CloseDB(s.db) }

// Pragmas open a database in WAL mode with a log that does not stay large:
// SQLite folds the log into the database every 1000 pages (4 MB, its
// default: folding more often copies the same busy pages more often) and
// now cuts the file back to 1 MB after a fold (by default it never cuts, so
// the log stayed as large as its largest burst). NORMAL syncs at the folds
// only. Each connection's page cache is 1 MB, not SQLite's 2 MB: the
// operating system caches the file too, and on a real home (150 MB of
// database) the searches and lists took the same time (a 256 KB cache made
// a list 3 times slower). docs/CODE.md, "Memory".
const Pragmas = "_pragma=busy_timeout(10000)&_pragma=journal_mode(WAL)&_pragma=synchronous(NORMAL)&_pragma=wal_autocheckpoint(1000)&_pragma=journal_size_limit(1048576)&_pragma=cache_size(-1024)"

// CloseDB folds the log into the database, empties it and closes db.
func CloseDB(db *sql.DB) error {
	_, _ = db.Exec(`PRAGMA wal_checkpoint(TRUNCATE)`)
	return db.Close()
}

// migrations are applied in order; PRAGMA user_version records how many
// have run. Never edit one that has shipped: append a new one.
var migrations = []string{
	// 1: the concept model, conversation tree, bus, deliverables.
	`
CREATE TABLE kv (key TEXT PRIMARY KEY, value TEXT NOT NULL);
CREATE TABLE workspaces (id TEXT PRIMARY KEY, name TEXT NOT NULL, created TEXT NOT NULL);
CREATE TABLE projects (
	id TEXT PRIMARY KEY, workspace_id TEXT NOT NULL REFERENCES workspaces(id),
	name TEXT NOT NULL, repo TEXT NOT NULL UNIQUE, created TEXT NOT NULL);
CREATE TABLE tasks (
	id TEXT PRIMARY KEY, project_id TEXT REFERENCES projects(id),
	title TEXT NOT NULL, description TEXT NOT NULL DEFAULT '', status TEXT NOT NULL DEFAULT 'open',
	branch TEXT NOT NULL DEFAULT '', created TEXT NOT NULL, updated TEXT NOT NULL);
CREATE TABLE teams (
	id TEXT PRIMARY KEY, task_id TEXT REFERENCES tasks(id), name TEXT NOT NULL DEFAULT '',
	template TEXT NOT NULL DEFAULT 'single', lead_session TEXT NOT NULL DEFAULT '',
	status TEXT NOT NULL DEFAULT 'active', settings TEXT NOT NULL DEFAULT '{}',
	created TEXT NOT NULL, updated TEXT NOT NULL);
CREATE TABLE sessions (
	id TEXT PRIMARY KEY, team_id TEXT NOT NULL DEFAULT '', parent_id TEXT NOT NULL DEFAULT '',
	kind TEXT NOT NULL DEFAULT 'agent', role TEXT NOT NULL DEFAULT '', name TEXT NOT NULL DEFAULT '',
	agent TEXT NOT NULL DEFAULT '', model TEXT NOT NULL DEFAULT '', device TEXT NOT NULL DEFAULT 'local',
	dir TEXT NOT NULL DEFAULT '', repo TEXT NOT NULL DEFAULT '', worktree TEXT NOT NULL DEFAULT '',
	branch TEXT NOT NULL DEFAULT '', title TEXT NOT NULL DEFAULT '', status TEXT NOT NULL DEFAULT '',
	head_message TEXT NOT NULL DEFAULT '', forked_from TEXT NOT NULL DEFAULT '', origin TEXT NOT NULL DEFAULT '',
	tool_call TEXT NOT NULL DEFAULT '', report_status TEXT NOT NULL DEFAULT '', report_summary TEXT NOT NULL DEFAULT '',
	imported_seq INTEGER NOT NULL DEFAULT 0, created TEXT NOT NULL, updated TEXT NOT NULL);
CREATE INDEX sessions_team ON sessions(team_id);
CREATE INDEX sessions_parent ON sessions(parent_id);
CREATE TABLE messages (
	id TEXT PRIMARY KEY, session_id TEXT NOT NULL, parent_id TEXT NOT NULL DEFAULT '',
	role TEXT NOT NULL, content TEXT NOT NULL DEFAULT '[]', agent TEXT NOT NULL DEFAULT '',
	model TEXT NOT NULL DEFAULT '', stop_reason TEXT NOT NULL DEFAULT '', checkpoint INTEGER NOT NULL DEFAULT 0,
	turn INTEGER NOT NULL DEFAULT 0, seq_from INTEGER NOT NULL DEFAULT 0, seq_to INTEGER NOT NULL DEFAULT 0,
	origin TEXT NOT NULL DEFAULT '', input_tokens INTEGER NOT NULL DEFAULT 0, output_tokens INTEGER NOT NULL DEFAULT 0,
	created TEXT NOT NULL);
CREATE INDEX messages_session ON messages(session_id, created);
CREATE INDEX messages_parent ON messages(parent_id);
CREATE TABLE attachments (hash TEXT PRIMARY KEY, mime TEXT NOT NULL, size INTEGER NOT NULL, path TEXT NOT NULL DEFAULT '', created TEXT NOT NULL);
CREATE TABLE message_attachments (message_id TEXT NOT NULL, hash TEXT NOT NULL, PRIMARY KEY (message_id, hash));
CREATE TABLE usage (
	session_id TEXT PRIMARY KEY, used INTEGER NOT NULL DEFAULT 0, size INTEGER NOT NULL DEFAULT 0,
	cost TEXT NOT NULL DEFAULT '', input_tokens INTEGER NOT NULL DEFAULT 0, output_tokens INTEGER NOT NULL DEFAULT 0,
	updated TEXT NOT NULL);
CREATE TABLE bus_messages (
	id INTEGER PRIMARY KEY AUTOINCREMENT, team_id TEXT NOT NULL DEFAULT '', from_id TEXT NOT NULL,
	from_name TEXT NOT NULL DEFAULT '', to_id TEXT NOT NULL, kind TEXT NOT NULL DEFAULT 'message',
	text TEXT NOT NULL, attachments TEXT NOT NULL DEFAULT '[]', created TEXT NOT NULL);
CREATE INDEX bus_team ON bus_messages(team_id, id);
CREATE TABLE inbox (
	message_id INTEGER NOT NULL REFERENCES bus_messages(id), recipient TEXT NOT NULL,
	read_at TEXT NOT NULL DEFAULT '', PRIMARY KEY (message_id, recipient));
CREATE INDEX inbox_recipient ON inbox(recipient, read_at);
CREATE TABLE team_events (
	seq INTEGER PRIMARY KEY AUTOINCREMENT, team_id TEXT NOT NULL, time TEXT NOT NULL,
	kind TEXT NOT NULL, data TEXT NOT NULL DEFAULT '{}');
CREATE INDEX team_events_team ON team_events(team_id, seq);
CREATE TABLE deliverables (
	id TEXT PRIMARY KEY, team_id TEXT NOT NULL DEFAULT '', session_id TEXT NOT NULL DEFAULT '',
	key TEXT NOT NULL, path TEXT NOT NULL DEFAULT '', url TEXT NOT NULL DEFAULT '', title TEXT NOT NULL DEFAULT '',
	kind TEXT NOT NULL DEFAULT 'file', published TEXT NOT NULL DEFAULT '', created TEXT NOT NULL, updated TEXT NOT NULL,
	UNIQUE (team_id, session_id, key));
CREATE TABLE deliverable_versions (
	deliverable_id TEXT NOT NULL REFERENCES deliverables(id), n INTEGER NOT NULL, hash TEXT NOT NULL DEFAULT '',
	mime TEXT NOT NULL DEFAULT '', size INTEGER NOT NULL DEFAULT 0, source TEXT NOT NULL DEFAULT '',
	created TEXT NOT NULL, PRIMARY KEY (deliverable_id, n));
`,
	// 2: where each project is checked out on each device.
	`
CREATE TABLE checkouts (
	project_id TEXT NOT NULL REFERENCES projects(id), device TEXT NOT NULL, path TEXT NOT NULL,
	remote TEXT NOT NULL DEFAULT '', remote_key TEXT NOT NULL DEFAULT '', source TEXT NOT NULL DEFAULT '',
	updated TEXT NOT NULL, PRIMARY KEY (project_id, device));
CREATE INDEX checkouts_remote ON checkouts(remote_key);
CREATE INDEX checkouts_path ON checkouts(device, path);
`,
	// 3: approval rules ("always allow" answers and rules made by hand).
	`
CREATE TABLE approval_rules (
	id TEXT PRIMARY KEY, decision TEXT NOT NULL DEFAULT 'allow',
	agent TEXT NOT NULL DEFAULT '', project TEXT NOT NULL DEFAULT '', device TEXT NOT NULL DEFAULT '',
	session TEXT NOT NULL DEFAULT '', team TEXT NOT NULL DEFAULT '', task TEXT NOT NULL DEFAULT '',
	tool TEXT NOT NULL DEFAULT '', kind TEXT NOT NULL DEFAULT '', command TEXT NOT NULL DEFAULT '',
	dir TEXT NOT NULL DEFAULT '', url TEXT NOT NULL DEFAULT '', note TEXT NOT NULL DEFAULT '',
	source TEXT NOT NULL DEFAULT '', approval TEXT NOT NULL DEFAULT '', hits INTEGER NOT NULL DEFAULT 0,
	last_used TEXT NOT NULL DEFAULT '', created TEXT NOT NULL, updated TEXT NOT NULL);
`,
	// 4: agent names: where the name came from, who delegated, the task.
	`
ALTER TABLE sessions ADD COLUMN name_source TEXT NOT NULL DEFAULT '';
ALTER TABLE sessions ADD COLUMN delegated_by TEXT NOT NULL DEFAULT '';
ALTER TABLE sessions ADD COLUMN task TEXT NOT NULL DEFAULT '';
`,
	// 5: conversation records (CONCEPTS-愿景-2026-11 (git history) §5.4): an explicit project
	// (moved, detached, imported), archive and soft delete, where a
	// detached tree came from, imports, and full-text search over message
	// text (trigram: substrings, CJK included; contentless, so the text is
	// not stored twice). The index is filled from the messages after the
	// migration (see backfillFTS) and kept up to date by Append.
	`
ALTER TABLE sessions ADD COLUMN project_id TEXT NOT NULL DEFAULT '';
ALTER TABLE sessions ADD COLUMN archived TEXT NOT NULL DEFAULT '';
ALTER TABLE sessions ADD COLUMN deleted TEXT NOT NULL DEFAULT '';
ALTER TABLE sessions ADD COLUMN detached_from TEXT NOT NULL DEFAULT '';
ALTER TABLE sessions ADD COLUMN imported TEXT NOT NULL DEFAULT '';
ALTER TABLE sessions ADD COLUMN source_id TEXT NOT NULL DEFAULT '';
ALTER TABLE sessions ADD COLUMN source_hash TEXT NOT NULL DEFAULT '';
CREATE INDEX sessions_updated ON sessions(updated);
CREATE INDEX sessions_source ON sessions(imported, source_id);
CREATE INDEX sessions_deleted ON sessions(deleted) WHERE deleted != '';
CREATE VIRTUAL TABLE message_fts USING fts5(text, content='', contentless_delete=1, tokenize='trigram');
`,
	// 6: a session's cached input tokens, counted apart.
	`
ALTER TABLE usage ADD COLUMN cached_tokens INTEGER NOT NULL DEFAULT 0;
`,
	// 7: who presented a deliverable version and when (a file written by
	// a tool is recorded first; presenting it later marks it presented).
	`
ALTER TABLE deliverable_versions ADD COLUMN presented_by TEXT NOT NULL DEFAULT '';
ALTER TABLE deliverable_versions ADD COLUMN presented TEXT NOT NULL DEFAULT '';
`,
	// 8: a deliverable's name given in Paddock (the file is not renamed)
	// and when it was removed from the list (the file is not deleted).
	`
ALTER TABLE deliverables ADD COLUMN label TEXT NOT NULL DEFAULT '';
ALTER TABLE deliverables ADD COLUMN hidden TEXT NOT NULL DEFAULT '';
`,
	// 9: scheduled events (deliver-by-deadline) and event_id propagation onto
	// tasks, teams and deliverables.
	`
CREATE TABLE events (
	id TEXT PRIMARY KEY,
	project_id TEXT NOT NULL DEFAULT '',
	title TEXT NOT NULL,
	description TEXT NOT NULL DEFAULT '',
	deliverable_spec TEXT NOT NULL DEFAULT '',
	materials TEXT NOT NULL DEFAULT '[]',
	start_policy TEXT NOT NULL DEFAULT 'before_deadline',
	deadline_at TEXT NOT NULL DEFAULT '',
	planned_start TEXT NOT NULL DEFAULT '',
	buffer_minutes INTEGER NOT NULL DEFAULT 60,
	status TEXT NOT NULL DEFAULT 'pending',
	risk_reason TEXT NOT NULL DEFAULT '',
	team_id TEXT NOT NULL DEFAULT '',
	task_id TEXT NOT NULL DEFAULT '',
	rule_id TEXT NOT NULL DEFAULT '',
	auto_approve INTEGER NOT NULL DEFAULT 0,
	estimated_minutes INTEGER NOT NULL DEFAULT 60,
	estimated_quota_pct REAL NOT NULL DEFAULT 0,
	failures INTEGER NOT NULL DEFAULT 0,
	target_device TEXT NOT NULL DEFAULT '',
	created TEXT NOT NULL,
	updated TEXT NOT NULL
);
CREATE INDEX events_deadline ON events(deadline_at);
CREATE INDEX events_project ON events(project_id);
ALTER TABLE tasks ADD COLUMN event_id TEXT NOT NULL DEFAULT '';
ALTER TABLE teams ADD COLUMN event_id TEXT NOT NULL DEFAULT '';
ALTER TABLE deliverables ADD COLUMN event_id TEXT NOT NULL DEFAULT '';
CREATE INDEX deliverables_event ON deliverables(event_id);
`,
	// 10: a session's input tokens written to the prompt cache, counted
	// apart (priced 1.25-2x input; shown beside the cache hit).
	`
ALTER TABLE usage ADD COLUMN cache_write_tokens INTEGER NOT NULL DEFAULT 0;
`,
	// 11: an event may go to an agent that is there (session_id; '' a new
	// agent), and the due-event runner records what firing it did.
	`
ALTER TABLE events ADD COLUMN session_id TEXT NOT NULL DEFAULT '';
ALTER TABLE events ADD COLUMN run_id TEXT NOT NULL DEFAULT '';
ALTER TABLE events ADD COLUMN fired_at TEXT NOT NULL DEFAULT '';
ALTER TABLE events ADD COLUMN error TEXT NOT NULL DEFAULT '';
`,
	// 12: every task given to an agent (delegate) has an id its report
	// carries back; the report (status, summary, changed files,
	// deliverables) is kept on it for the report page (delegations.go).
	`
CREATE TABLE delegations (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	session_id TEXT NOT NULL,
	by_id TEXT NOT NULL DEFAULT '',
	team_id TEXT NOT NULL DEFAULT '',
	task TEXT NOT NULL DEFAULT '',
	status TEXT NOT NULL DEFAULT '',
	summary TEXT NOT NULL DEFAULT '',
	files TEXT NOT NULL DEFAULT '[]',
	deliverables TEXT NOT NULL DEFAULT '[]',
	branch TEXT NOT NULL DEFAULT '',
	message_id INTEGER NOT NULL DEFAULT 0,
	created TEXT NOT NULL,
	updated TEXT NOT NULL,
	reported TEXT NOT NULL DEFAULT ''
);
CREATE INDEX delegations_session ON delegations(session_id, id);
CREATE INDEX delegations_team ON delegations(team_id, id);
`,
	// 13: an agentd session's status is agentd's alone (docs/DESIGN-代码结构.md
	// 六): the copy stored here went stale whenever agentd ended without
	// a last event imported (a crash, a kill), and the list said running
	// for a program long gone. Rows keep only the statuses the team layer
	// owns (OwnStatus); the rest is read from agentd when shown.
	`
UPDATE sessions SET status = '' WHERE kind != 'subagent' AND status NOT IN ('handed_off', 'imported');
`,
	// 14: kept for the event fold's move to the Hub (0.0.22, another
	// workstream); a no-op until it lands. Replace it, never drop it: a
	// database that ran it counts it.
	`SELECT 1;`,
	// 15: seats (位置, seats.go): a place an agent works in, kept across
	// hand-offs. Every agent and advisor session sits in one; the hand-off
	// chains, the Graph's rules (kv node/), a once-only delegate's sleep
	// and the review rules on one agent move onto them (backfillSeats).
	`
CREATE TABLE seats (
	id TEXT PRIMARY KEY,
	team_id TEXT NOT NULL DEFAULT '',
	parent TEXT NOT NULL DEFAULT '',
	current TEXT NOT NULL DEFAULT '',
	sleep TEXT NOT NULL DEFAULT '',
	no_delegate INTEGER NOT NULL DEFAULT 0,
	review TEXT NOT NULL DEFAULT '',
	created TEXT NOT NULL,
	updated TEXT NOT NULL
);
CREATE INDEX seats_team ON seats(team_id);
CREATE INDEX seats_current ON seats(current);
ALTER TABLE sessions ADD COLUMN seat_id TEXT NOT NULL DEFAULT '';
CREATE INDEX sessions_seat ON sessions(seat_id);
`,
	// 16: a task and its team are one record (任务): the task's project,
	// title, description and branch move onto the team, and the person's
	// acceptance (kv accepted/<team>) too. The tasks table stays only so
	// the ids of tasks made before (teams.task_id) keep finding their team;
	// its status is no longer kept (the state is computed: agents.TaskState).
	`
ALTER TABLE teams ADD COLUMN project_id TEXT NOT NULL DEFAULT '';
ALTER TABLE teams ADD COLUMN title TEXT NOT NULL DEFAULT '';
ALTER TABLE teams ADD COLUMN description TEXT NOT NULL DEFAULT '';
ALTER TABLE teams ADD COLUMN branch TEXT NOT NULL DEFAULT '';
ALTER TABLE teams ADD COLUMN accepted TEXT NOT NULL DEFAULT '';
UPDATE teams SET
	project_id = COALESCE((SELECT tk.project_id FROM tasks tk WHERE tk.id = teams.task_id), ''),
	title = COALESCE((SELECT tk.title FROM tasks tk WHERE tk.id = teams.task_id), ''),
	description = COALESCE((SELECT tk.description FROM tasks tk WHERE tk.id = teams.task_id), ''),
	branch = COALESCE((SELECT tk.branch FROM tasks tk WHERE tk.id = teams.task_id), ''),
	event_id = CASE WHEN event_id != '' THEN event_id
		ELSE COALESCE((SELECT tk.event_id FROM tasks tk WHERE tk.id = teams.task_id), '') END,
	accepted = COALESCE((SELECT value FROM kv WHERE key = 'accepted/' || teams.id), '');
DELETE FROM kv WHERE key LIKE 'accepted/%';
CREATE INDEX teams_task ON teams(task_id);
`,
	// 17: a large message's content is kept compressed in body, with a
	// stub of it left in content for SQL (pack.go); the rows there are
	// packed and the search index is built again with tool input cut to
	// indexInputCap (packMessages).
	`
ALTER TABLE messages ADD COLUMN body BLOB;
`,
	// 18: a bus message between teams keeps the sender's team as well
	// (from_team), so it stays in both teams' feeds. An older message from
	// an agent to an agent of another team gets its sender's team.
	`
ALTER TABLE bus_messages ADD COLUMN from_team TEXT NOT NULL DEFAULT '';
UPDATE bus_messages SET from_team = (SELECT f.team_id FROM sessions f WHERE f.id = bus_messages.from_id)
	WHERE EXISTS (SELECT 1 FROM sessions f, sessions t
		WHERE f.id = bus_messages.from_id AND f.kind = 'agent' AND f.team_id != ''
		AND t.id = bus_messages.to_id AND t.kind = 'agent' AND t.team_id != f.team_id
		AND f.team_id != bus_messages.team_id);
CREATE INDEX bus_from_team ON bus_messages(from_team, id);
`,
}

// afterMigration runs Go code in the transaction of a migration (by its
// 1-based number), for what SQL alone cannot do.
var afterMigration = map[int]func(*sql.Tx) error{5: backfillFTS, 15: backfillSeats, 17: packMessages}

func (s *Store) migrate() error {
	var v int
	if err := s.db.QueryRow(`PRAGMA user_version`).Scan(&v); err != nil {
		return err
	}
	for i := v; i < len(migrations); i++ {
		tx, err := s.db.Begin()
		if err != nil {
			return err
		}
		if _, err := tx.Exec(migrations[i]); err != nil {
			tx.Rollback()
			return fmt.Errorf("migration %d: %w", i+1, err)
		}
		if fn := afterMigration[i+1]; fn != nil {
			if err := fn(tx); err != nil {
				tx.Rollback()
				return fmt.Errorf("migration %d: %w", i+1, err)
			}
		}
		if _, err := tx.Exec(fmt.Sprintf(`PRAGMA user_version = %d`, i+1)); err != nil {
			tx.Rollback()
			return err
		}
		if err := tx.Commit(); err != nil {
			return err
		}
	}
	return nil
}

// Version is the schema version (number of migrations applied).
func (s *Store) Version() int {
	var v int
	_ = s.db.QueryRow(`PRAGMA user_version`).Scan(&v)
	return v
}

// Secret returns a random secret kept in the database, created on first
// use (the team bus derives per-session tokens from it).
func (s *Store) Secret() ([]byte, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var v string
	err := s.db.QueryRow(`SELECT value FROM kv WHERE key='secret'`).Scan(&v)
	if errors.Is(err, sql.ErrNoRows) {
		var b [32]byte
		_, _ = rand.Read(b[:])
		v = hex.EncodeToString(b[:])
		if _, err := s.db.Exec(`INSERT INTO kv(key, value) VALUES('secret', ?)`, v); err != nil {
			return nil, err
		}
	} else if err != nil {
		return nil, err
	}
	return hex.DecodeString(v)
}

// NewID makes a short random id with an optional prefix.
func NewID(prefix string) string {
	var b [6]byte
	_, _ = rand.Read(b[:])
	return prefix + hex.EncodeToString(b[:])
}

func now() string { return time.Now().UTC().Format(time.RFC3339Nano) }

func parseTime(s string) time.Time {
	t, _ := time.Parse(time.RFC3339Nano, s)
	return t
}

func ts(t time.Time) string {
	if t.IsZero() {
		return now()
	}
	return t.UTC().Format(time.RFC3339Nano)
}

func mustJSON(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}
