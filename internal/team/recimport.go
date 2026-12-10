package team

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"paddock/internal/convimport"
	"paddock/internal/store"
	"paddock/internal/worktree"
)

// Importing conversations from the agents' own histories and from
// Paddock's JSON export. Like the Library's imports it plans first: the
// preview reads and reports everything and writes nothing; the import
// writes what the plan says, each conversation in one transaction.
// Imports are idempotent: a conversation's session id and message ids
// come from its source and id, and its content hash says whether it
// changed since it was imported (then it is updated in place).

// historyHome is the home directory whose agent histories are listed
// (replaced in tests).
var historyHome = os.UserHomeDir

func historyLocations() convimport.Locations {
	home, _ := historyHome()
	return convimport.DefaultLocations(home)
}

// scanTTL is how long the importable list is reused before the history
// directories are read again.
const scanTTL = 30 * time.Second

// Importable lists conversations in the agents' local histories,
// newest first, marking those imported already (and whether they grew
// since).
func (h *Hub) Importable(sources []string, refresh bool, limit int) ([]convimport.Candidate, error) {
	return h.importable(sources, refresh, limit, scanTTL)
}

// importScanTTL is how long a batched import reuses the list the person
// chose from: a hundred conversations are imported ten at a time, minutes
// apart in the end, and each batch should not read every history again.
const importScanTTL = 15 * time.Minute

// importable is Importable with the age up to which the last scan is reused.
func (h *Hub) importable(sources []string, refresh bool, limit int, ttl time.Duration) ([]convimport.Candidate, error) {
	r := h.recs()
	r.mu.Lock()
	list := r.scanList
	fresh := !refresh && time.Since(r.scanAt) < ttl && list != nil
	r.mu.Unlock()
	if !fresh {
		var err error
		if list, err = convimport.Scan(historyLocations(), nil); err != nil {
			return nil, err
		}
		r.mu.Lock()
		r.scanList, r.scanAt = list, time.Now()
		r.mu.Unlock()
	}
	out := []convimport.Candidate{}
	for _, c := range list {
		if len(sources) > 0 && !contains(sources, c.Source) && !contains(sources, "all") {
			continue
		}
		if id, _, err := h.db.FindImport(c.Source, c.ExternalID); err == nil {
			c.Imported = id
			if row, err := h.db.Conversation(id); err == nil && c.Updated.After(row.Updated.Add(time.Second)) {
				c.Changed = true
			}
		}
		out = append(out, c)
		if limit > 0 && len(out) >= limit {
			break
		}
	}
	return out, nil
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

// ImportRequest says what to import.
type ImportRequest struct {
	// IDs are candidates from GET /v1/conversations/importable
	// ("claude:<session id>").
	IDs []string `json:"ids,omitempty"`
	// Paths are history files (a Claude Code or Codex .jsonl, a Gemini CLI
	// chat, an OpenCode session file, a Paddock .json export).
	Paths []string `json:"paths,omitempty"`
	// Data is an uploaded history file's content (a Paddock export, or
	// a Claude Code / Codex .jsonl); Name its file name (for detection).
	Data string `json:"data,omitempty"`
	Name string `json:"name,omitempty"`
	// All imports every listed candidate of Sources (all when empty).
	All     bool     `json:"all,omitempty"`
	Sources []string `json:"sources,omitempty"`
	// Source forces the format of Paths / Data.
	Source string `json:"source,omitempty"`
	// Project puts the imported conversations in this project (id or
	// repository path); default the project of the directory each ran
	// in.
	Project string `json:"project,omitempty"`
	// NoUpdate leaves conversations imported before as they are even
	// when their history grew.
	NoUpdate bool `json:"no_update,omitempty"`
	DryRun   bool `json:"dry_run,omitempty"`
}

// Import actions.
const (
	ImportCreate = "create"
	ImportUpdate = "update"
	ImportSkip   = "skip"
)

// ImportItem is one conversation in an import plan.
type ImportItem struct {
	Source     string    `json:"source"`
	ExternalID string    `json:"external_id"`
	Path       string    `json:"path,omitempty"`
	Title      string    `json:"title,omitempty"`
	Dir        string    `json:"dir,omitempty"`
	Agent      string    `json:"agent,omitempty"`
	Model      string    `json:"model,omitempty"`
	Messages   int       `json:"messages"`
	Branches   int       `json:"branches,omitempty"`
	Started    time.Time `json:"started,omitzero"`
	Updated    time.Time `json:"updated,omitzero"`
	Hash       string    `json:"hash"`
	Action     string    `json:"action"`
	Session    string    `json:"session"` // the session it becomes (or is)
	Reason     string    `json:"reason,omitempty"`
}

// ImportPlan is what an import does (dry run) or did.
type ImportPlan struct {
	DryRun   bool         `json:"dry_run"`
	Items    []ImportItem `json:"items"`
	Created  int          `json:"created"`
	Updated  int          `json:"updated"`
	Skipped  int          `json:"skipped"`
	Problems []string     `json:"problems,omitempty"`
}

func (p *ImportPlan) problem(f string, a ...any) {
	p.Problems = append(p.Problems, fmt.Sprintf(f, a...))
}

// maxImportFile caps one history file.
const maxImportFile = 512 << 20

// Import reads the conversations req names, plans what to do with each
// and, unless it is a dry run, does it.
func (h *Hub) Import(ctx context.Context, req ImportRequest) (ImportPlan, error) {
	plan := ImportPlan{DryRun: req.DryRun, Items: []ImportItem{}}
	project := ""
	if req.Project != "" {
		p, err := h.resolveProject(req.Project)
		if err != nil {
			return plan, err
		}
		project = p.ID
	}
	var convs []convimport.Conversation
	read := func(path, source string) {
		fi, err := os.Stat(path)
		if err != nil {
			plan.problem("%s: %v", path, err)
			return
		}
		if fi.Size() > maxImportFile {
			plan.problem("%s: too large (%d MB)", path, fi.Size()>>20)
			return
		}
		cs, err := convimport.ReadFile(path, source)
		if err != nil {
			plan.problem("%s: %v", path, err)
			return
		}
		convs = append(convs, cs...)
	}
	paths := append([]string(nil), req.Paths...)
	if len(req.IDs) > 0 || req.All {
		list, err := h.importable(req.Sources, false, 0, importScanTTL)
		if err != nil {
			return plan, err
		}
		byID := map[string]convimport.Candidate{}
		for _, c := range list {
			byID[c.ID] = c
		}
		for _, id := range req.IDs {
			if _, ok := byID[id]; !ok {
				// not in the list kept: a history made since it was read
				if list, err = h.importable(req.Sources, true, 0, importScanTTL); err != nil {
					return plan, err
				}
				byID = map[string]convimport.Candidate{}
				for _, c := range list {
					byID[c.ID] = c
				}
				break
			}
		}
		if req.All {
			for _, c := range list {
				read(c.Path, c.Source)
			}
		}
		for _, id := range req.IDs {
			c, ok := byID[id]
			if !ok {
				plan.problem("%s: not in the agents' histories", id)
				continue
			}
			read(c.Path, c.Source)
		}
	}
	for _, p := range paths {
		if !filepath.IsAbs(p) {
			plan.problem("%s: give an absolute path", p)
			continue
		}
		read(p, req.Source)
	}
	if req.Data != "" {
		data := []byte(req.Data)
		if b, err := base64.StdEncoding.DecodeString(req.Data); err == nil && len(b) > 0 && !strings.HasPrefix(strings.TrimSpace(req.Data), "{") {
			data = b
		}
		tmp, err := os.CreateTemp("", "paddock-import-*-"+filepath.Base(firstNonEmpty(req.Name, "upload.json")))
		if err != nil {
			return plan, err
		}
		_, werr := tmp.Write(data)
		tmp.Close()
		if werr == nil {
			read(tmp.Name(), req.Source)
		}
		os.Remove(tmp.Name())
	}
	if len(convs) == 0 && len(plan.Problems) == 0 {
		return plan, badRequest(errors.New("nothing to import: give ids, paths, data or all"))
	}
	// Plan; a bundle's parents first so children can link to them.
	ids := map[string]string{} // Paddock bundle: exported session id -> local id
	for i := range convs {
		c := &convs[i]
		it := ImportItem{Source: c.Source, ExternalID: c.ExternalID, Path: c.Path, Title: c.Title, Dir: c.Dir, Agent: c.Agent,
			Model: c.Model, Messages: len(c.Messages), Branches: branches(c.Messages), Started: c.Created, Updated: c.Updated, Hash: c.Hash,
			Session: convimport.SessionID(c.Source, c.ExternalID)}
		if c.Source == convimport.Paddock {
			ids[c.ExternalID] = it.Session
		}
		switch id, hash, err := h.db.FindImport(c.Source, c.ExternalID); {
		case err == nil && hash == c.Hash:
			it.Action, it.Session, it.Reason = ImportSkip, id, "imported already, unchanged"
		case err == nil && req.NoUpdate:
			it.Action, it.Session, it.Reason = ImportSkip, id, "imported already (changed since; no_update)"
		case err == nil:
			it.Action, it.Session, it.Reason = ImportUpdate, id, "changed since it was imported"
		default:
			if other, err := h.db.FindImportHash(c.Hash); err == nil {
				it.Action, it.Session, it.Reason = ImportSkip, other, "the same conversation is imported as "+other
			} else if _, err := h.db.Session(it.Session); err == nil {
				it.Action, it.Reason = ImportSkip, "a session with this id exists"
			} else {
				it.Action = ImportCreate
			}
		}
		plan.Items = append(plan.Items, it)
	}
	for i, it := range plan.Items {
		switch it.Action {
		case ImportCreate:
			plan.Created++
		case ImportUpdate:
			plan.Updated++
		default:
			plan.Skipped++
		}
		if req.DryRun || it.Action == ImportSkip {
			continue
		}
		if err := h.writeImport(&convs[i], it, project, ids); err != nil {
			plan.problem("%s %s: %v", it.Source, it.ExternalID, err)
			plan.Items[i].Action, plan.Items[i].Reason = ImportSkip, err.Error()
			if it.Action == ImportCreate {
				plan.Created--
			} else {
				plan.Updated--
			}
			plan.Skipped++
		}
	}
	// The scan list is kept: which of its conversations are imported is
	// read from the store each time it is listed, and a batch of a
	// hundred-conversation import must not read every history again.
	return plan, nil
}

// branches counts the leaves of a message tree beyond the first.
func branches(msgs []store.Message) int {
	children := map[string]int{}
	for _, m := range msgs {
		children[m.Parent]++
	}
	leaves := 0
	for _, m := range msgs {
		if children[m.ID] == 0 {
			leaves++
		}
	}
	return max(0, leaves-1)
}

// writeImport writes one planned conversation.
func (h *Hub) writeImport(c *convimport.Conversation, it ImportItem, project string, ids map[string]string) error {
	x := store.Session{ID: it.Session, Kind: store.KindAgent, Agent: c.Agent, Model: c.Model, Dir: c.Dir, Branch: c.Branch,
		Title: c.Title, Status: "imported", Head: c.Head, Origin: "import", Created: c.Created, Updated: c.Updated}
	if s := c.Session; s != nil {
		// A Paddock export: keep who it was, not where it lived.
		x.Kind, x.Role, x.Name, x.NameSource, x.TaskText = firstNonEmpty(s.Kind, store.KindAgent), s.Role, s.Name, s.NameSource, s.TaskText
		x.Repo, x.Worktree, x.ForkedFrom, x.ReportStatus, x.ReportSummary = s.Repo, s.Worktree, s.ForkedFrom, s.ReportStatus, s.ReportSummary
		x.Device = s.Device
		if c.Parent != "" {
			x.Parent = ids[c.Parent]
		}
	}
	if x.Repo == "" && x.Dir != "" {
		if fi, err := os.Stat(x.Dir); err == nil && fi.IsDir() && worktree.IsRepo(x.Dir) {
			if root, err := worktree.MainRoot(x.Dir); err == nil && root != "" {
				x.Repo = root
			}
		}
	}
	if x.Repo != "" && project == "" {
		if p, err := h.db.ProjectFor(x.Repo); err == nil {
			project = p.ID
		}
	}
	msgs := make([]store.Message, len(c.Messages))
	copy(msgs, c.Messages)
	for i := range msgs {
		h.storeImages(&msgs[i])
	}
	return h.db.PutConversation(x, msgs, store.ImportSource{Source: c.Source, ID: c.ExternalID, Hash: c.Hash}, project, it.Action == ImportUpdate)
}

// storeImages moves inline images of a message into the attachment store
// (the tree refers to them by hash, like images pasted into prompts).
func (h *Hub) storeImages(m *store.Message) {
	for i, b := range m.Content {
		if b.Type != "image" || b.Source == nil || b.Source.Type != "base64" {
			continue
		}
		data, err := base64.StdEncoding.DecodeString(b.Source.Data)
		if err != nil {
			continue
		}
		a, err := h.m.SaveAttachment(data, b.Source.MediaType)
		if err != nil {
			continue
		}
		_ = h.db.PutAttachment(store.Attachment{Hash: a.Hash, Mime: a.Mime, Size: a.Size})
		m.Content[i].Source = &store.Source{Type: "attachment", Hash: a.Hash, MediaType: a.Mime}
		m.Attachments = append(m.Attachments, a.Hash)
	}
}
