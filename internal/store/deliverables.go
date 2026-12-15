package store

import (
	"fmt"
	"path/filepath"
	"sort"
	"strings"
)

// DeliverableFilter picks the deliverables of the list. Empty fields
// match anything.
type DeliverableFilter struct {
	Team, Session, Project string
	// Agent is the program of the session that made it (claude, codex…).
	Agent string
	// Type is a group of TypeOf: doc | code | image | data | web | other.
	Type string
	// Show is "presented" (what an agent presented: the formal
	// deliverables), "other" (the rest: files a tool wrote, a tool's
	// images) or "" for both.
	Show string
	// Hidden lists the ones removed from the list too.
	Hidden bool
	// Query is found in the name (the given one, the title, the file's).
	Query string
	// Sort is "time" (the default, newest first), "type" or "name".
	Sort string
}

// presentedSource reports whether a version's source means an agent
// presented it, rather than a tool having written it.
func presentedSource(src string) bool {
	switch src {
	case "present", "image", "message", "publish":
		return true
	}
	return false
}

// typeExt groups file extensions for the list's type filter.
var typeExt = map[string]string{}

func init() {
	for t, exts := range map[string]string{
		"doc":   "md markdown pdf txt text rtf doc docx odt pages ppt pptx key odp rst tex adoc org epub",
		"data":  "csv tsv xls xlsx ods numbers json jsonl ndjson parquet sqlite db arrow avro",
		"image": "png jpg jpeg gif webp svg bmp tif tiff heic ico avif",
		"web":   "html htm xhtml",
		"code": "patch diff go js mjs cjs ts tsx jsx py rb rs java kt kts swift c h cc cpp hpp cs m mm php sh bash zsh fish ps1 " +
			"sql css scss sass less vue svelte yaml yml toml xml ini cfg conf proto graphql lua pl r scala dart ex exs erl hs clj " +
			"zig nim mod sum lock gradle make mk dockerfile tf hcl",
	} {
		for _, e := range strings.Fields(exts) {
			typeExt["."+e] = t
		}
	}
}

// TypeOf is a deliverable's group for the list's filter, from its kind
// and its file's extension: doc | code | image | data | web | other.
func TypeOf(d Deliverable) string {
	switch d.Kind {
	case "image":
		return "image"
	case "html", "url":
		return "web"
	case "diff":
		return "code"
	case "pdf", "markdown":
		return "doc"
	}
	name := d.Path
	if name == "" {
		name = d.URL
	}
	if strings.HasPrefix(name, "http://") || strings.HasPrefix(name, "https://") {
		return "web"
	}
	base := strings.ToLower(filepath.Base(name))
	if base == "dockerfile" || base == "makefile" {
		return "code"
	}
	if t := typeExt[strings.ToLower(filepath.Ext(name))]; t != "" {
		return t
	}
	return "other"
}

// Name is the name a deliverable shows: the one given in Paddock, else
// the agent's title, else its file's name.
func (d Deliverable) Name() string {
	switch {
	case d.Label != "":
		return d.Label
	case d.Title != "":
		return d.Title
	case d.Path != "":
		return filepath.Base(d.Path)
	}
	return d.URL
}

// ListDeliverables lists the deliverables f picks, newest first unless f
// sorts otherwise. Without a session, the deliverables of conversations
// in the bin or archived are left out.
func (s *Store) ListDeliverables(f DeliverableFilter) ([]Deliverable, error) {
	// Exclude historical turn diffs from every listing, including hidden items.
	where := []string{`NOT (d.kind = 'diff' AND d.url GLOB 'diff://*')`}
	var args []any
	if f.Team != "" {
		where, args = append(where, "d.team_id=?"), append(args, f.Team)
	}
	if f.Session != "" {
		where, args = append(where, "d.session_id=?"), append(args, f.Session)
	} else {
		where = append(where, `COALESCE(s.archived, '') = '' AND COALESCE(s.deleted, '') = ''`)
	}
	if f.Project != "" {
		where, args = append(where, projectExpr+"=?"), append(args, f.Project)
	}
	if f.Agent != "" {
		where, args = append(where, "s.agent=?"), append(args, f.Agent)
	}
	if !f.Hidden {
		where = append(where, "d.hidden=''")
	}
	presented := `EXISTS (SELECT 1 FROM deliverable_versions v WHERE v.deliverable_id=d.id AND v.source IN ('present','image','message','publish'))`
	switch f.Show {
	case "presented":
		where = append(where, presented)
	case "other":
		where = append(where, "NOT "+presented)
	case "", "all":
	default:
		return nil, fmt.Errorf("show %q: want presented, other or all", f.Show)
	}
	q := `SELECT d.id` + delivFrom + ` WHERE ` + strings.Join(where, " AND ")
	rows, err := s.db.Query(q+` ORDER BY d.updated DESC, d.rowid DESC`, args...) // the later of two in the same instant first
	if err != nil {
		return nil, err
	}
	var ids []string
	for rows.Next() {
		var id string
		if rows.Scan(&id) == nil {
			ids = append(ids, id)
		}
	}
	rows.Close()
	out := []Deliverable{}
	query := strings.ToLower(strings.TrimSpace(f.Query))
	for _, id := range ids {
		d, err := s.deliverable(id)
		if err != nil {
			return nil, err
		}
		if f.Type != "" && d.Type != f.Type {
			continue
		}
		if query != "" && !strings.Contains(strings.ToLower(d.Name()+"\n"+d.Title+"\n"+filepath.Base(d.Path)), query) {
			continue
		}
		out = append(out, d)
	}
	switch f.Sort {
	case "", "time":
	case "type":
		sort.SliceStable(out, func(i, j int) bool { return out[i].Type < out[j].Type })
	case "name":
		sort.SliceStable(out, func(i, j int) bool { return strings.ToLower(out[i].Name()) < strings.ToLower(out[j].Name()) })
	default:
		return nil, fmt.Errorf("sort %q: want time, type or name", f.Sort)
	}
	return out, nil
}

// DeliverableEdit changes what Paddock shows of a deliverable; nil
// fields stay. Neither touches the file.
type DeliverableEdit struct {
	// Label is the name shown ("" goes back to the agent's title).
	Label *string `json:"label,omitempty"`
	// Hidden removes it from the list, or puts it back.
	Hidden *bool `json:"hidden,omitempty"`
}

// EditDeliverable renames a deliverable in Paddock's record or removes it
// from the list (or puts it back); the file on disk is never touched.
func (s *Store) EditDeliverable(id string, e DeliverableEdit) (Deliverable, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, err := s.deliverable(id); err != nil {
		return Deliverable{}, err
	}
	if e.Label != nil {
		if _, err := s.db.Exec(`UPDATE deliverables SET label=? WHERE id=?`, strings.TrimSpace(*e.Label), id); err != nil {
			return Deliverable{}, err
		}
	}
	if e.Hidden != nil {
		at := ""
		if *e.Hidden {
			at = now()
		}
		if _, err := s.db.Exec(`UPDATE deliverables SET hidden=? WHERE id=?`, at, id); err != nil {
			return Deliverable{}, err
		}
	}
	return s.deliverable(id)
}
