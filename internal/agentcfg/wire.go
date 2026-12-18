package agentcfg

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"paddock/internal/agentcfg/edit"
	"paddock/internal/modelinfo"
)

// Wiring an agent edits its own config files. Before the first change to
// a file Paddock keeps a byte copy of it, and for every key it touches the
// value that was there. Restore puts the copy back when the file is still
// exactly as Paddock left it; when something else changed it since, only
// Paddock's keys are put back, so the other change survives.

// Target is what an agent is pointed at.
type Target struct {
	// Model is a gateway ref (provider/model, group/x) or, for Claude Code
	// on its own subscription, one of its own model names.
	Model string
	// Gateway routes Claude Code through the gateway (other agents always go
	// through it).
	Gateway bool
	// Base is the gateway's root URL; Key the token agents send it.
	Base string
	Key  string
	// Info is what Paddock knows of Model (SetPool), which each program is
	// told in its own words; a field left zero is not known, and a window
	// not known is told as modelinfo.Unknown.
	Info modelinfo.Info
	// Pool is what the gateway lists (SetPool): a program whose config
	// holds a list of models gets them all beside Model, so its own model
	// picker offers them and a conversation switches among them in place.
	Pool []modelinfo.Listed
}

// PoolAt is the gateway's model list at base (nil when it cannot be asked).
func PoolAt(base string) []modelinfo.Listed {
	list, _ := modelinfo.Fetch(context.Background(), base)
	return list
}

// others are the pool's models besides the wired one, each as a wiring of
// that model (Model and Info), in the gateway's order.
func (w *Wiring) others() []*Wiring {
	var out []*Wiring
	seen := map[string]bool{w.Model: true}
	for _, l := range w.Pool {
		if l.ID == "" || seen[l.ID] || !isRef(l.ID) {
			continue
		}
		seen[l.ID] = true
		o := *w
		o.Model, o.Info = l.ID, l.Info()
		out = append(out, &o)
	}
	return out
}

// SetPool fills in Info and Pool from list, the gateway's model list: the
// model's window told in the program's config, the others for its model
// picker.
func (t *Target) SetPool(list []modelinfo.Listed) {
	t.Info, _ = modelinfo.Find(list, t.Model)
	t.Pool = list
}

// State is where an agent points now, read from its config.
type State struct {
	Model   string `json:"model,omitempty"`
	Gateway bool   `json:"gateway"` // its requests go to Paddock's gateway
}

// Manifest records a wiring: what Paddock set and how to undo it.
type Manifest struct {
	Agent   string       `json:"agent"`
	Model   string       `json:"model"`
	Gateway bool         `json:"gateway,omitempty"`
	At      time.Time    `json:"at"`
	Files   []FileRecord `json:"files"`
}

// FileRecord is one file a wiring changed.
type FileRecord struct {
	Path    string      `json:"path"`
	Format  edit.Format `json:"format"`
	Existed bool        `json:"existed"`
	Backup  string      `json:"backup,omitempty"` // copy of the original, in the agent's backup folder
	Wrote   string      `json:"wrote"`            // sha256 of what Paddock last wrote
	// Drift: something else changed the file between two of Paddock's
	// writes, so the backup is no longer the whole story.
	Drift bool        `json:"drift,omitempty"`
	Keys  []KeyRecord `json:"keys"`
}

// KeyRecord is the value a key had before Paddock first changed it.
type KeyRecord struct {
	Path    []string `json:"path"`
	Existed bool     `json:"existed"`
	Raw     string   `json:"raw,omitempty"`
}

// Wiring is handed to an agent's wire function.
type Wiring struct {
	Target
	Env     Env
	Agent   *Agent
	Version string // the installed version, "" when unknown
	files   Files
	docs    map[string]*recDoc
	order   []string
	man     *Manifest
}

// Doc opens a config file for editing; every change is recorded.
func (w *Wiring) Doc(path string) (edit.Doc, error) {
	if d, ok := w.docs[path]; ok {
		return d, nil
	}
	orig, err := edit.Read(path)
	if err != nil {
		return nil, err
	}
	f := edit.FormatOf(path)
	d, err := edit.Open(f, orig)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	if w.man.file(path) == nil {
		w.man.Files = append(w.man.Files, FileRecord{Path: path, Format: f, Existed: orig != nil})
	}
	r := &recDoc{Doc: d, man: w.man, path: path, orig: orig}
	w.docs[path] = r
	w.order = append(w.order, path)
	return r, nil
}

func (m *Manifest) file(path string) *FileRecord {
	for i := range m.Files {
		if m.Files[i].Path == path {
			return &m.Files[i]
		}
	}
	return nil
}

// recDoc records each key's first value before changing it.
type recDoc struct {
	edit.Doc
	man  *Manifest
	path string
	orig []byte
}

func (r *recDoc) note(path []string) {
	rec := r.man.file(r.path)
	for _, k := range rec.Keys {
		if hasPrefix(path, k.Path) {
			return // already covered by a record of it or a parent
		}
	}
	for i := 1; i <= len(path); i++ {
		if !r.Doc.Has(path[:i]...) {
			rec.Keys = append(rec.Keys, KeyRecord{Path: slices.Clone(path[:i])})
			return
		}
	}
	raw, _ := r.Doc.Get(path...)
	rec.Keys = append(rec.Keys, KeyRecord{Path: slices.Clone(path), Existed: true, Raw: string(raw)})
}

func (r *recDoc) Set(v any, path ...string) error {
	r.note(path)
	return r.Doc.Set(v, path...)
}

func (r *recDoc) Delete(path ...string) error {
	if !r.Doc.Has(path...) {
		return nil
	}
	r.note(path)
	return r.Doc.Delete(path...)
}

func hasPrefix(p, prefix []string) bool {
	return len(p) >= len(prefix) && slices.Equal(p[:len(prefix)], prefix)
}

// dir is the agent's folder under Paddock's config.
// A folder made under an older name of the program ("agy" for
// Antigravity CLI) is still its folder: the wiring record and backups in
// it are found, and put back from, where they were written.
func (e Env) dir(id string) string {
	d := filepath.Join(e.Paddock, "agents", id)
	if _, err := os.Stat(d); err == nil {
		return d
	}
	for _, alias := range Cap(id).Aliases {
		if old := filepath.Join(e.Paddock, "agents", alias); old != d {
			if _, err := os.Stat(old); err == nil {
				return old
			}
		}
	}
	return d
}

// LoadManifest returns the agent's wiring record, nil when not wired.
func LoadManifest(e Env, id string) (*Manifest, error) {
	b, err := os.ReadFile(filepath.Join(e.dir(id), "manifest.json"))
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	m := &Manifest{}
	return m, json.Unmarshal(b, m)
}

func saveManifest(e Env, m *Manifest) error {
	b, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return err
	}
	return edit.WriteAtomic(filepath.Join(e.dir(m.Agent), "manifest.json"), append(b, '\n'))
}

func sum(b []byte) string { h := sha256.Sum256(b); return hex.EncodeToString(h[:]) }

// Change is one file a command wrote (or would write).
type Change struct {
	Path   string
	Before []byte
	After  []byte
	Note   string
}

// Use points agent a at t. With dry set nothing is written.
func Use(e Env, a *Agent, t Target, dry bool) ([]Change, error) {
	if a.wire == nil {
		return nil, fmt.Errorf("%s: Paddock can't wire it yet (%s)", a.Name, a.Note)
	}
	if t.Model == "" {
		return nil, fmt.Errorf("%s: no model given", a.Name)
	}
	man, err := LoadManifest(e, a.ID)
	if err != nil {
		return nil, err
	}
	if man == nil {
		man = &Manifest{Agent: a.ID}
	}
	w := &Wiring{Target: t, Env: e, Agent: a, files: a.Files(e), docs: map[string]*recDoc{}, man: man}
	w.Version = Detect(e, a).Version
	if err := a.wire(w); err != nil {
		return nil, fmt.Errorf("%s: %w", a.Name, err)
	}
	var out []Change
	for _, p := range w.order {
		d := w.docs[p]
		after := d.Bytes()
		if bytes.Equal(after, d.orig) {
			continue
		}
		out = append(out, Change{Path: p, Before: d.orig, After: after})
	}
	if dry {
		return out, nil
	}
	man.Model, man.Gateway, man.At = t.Model, t.Gateway, time.Now().UTC()
	// back up first, then record, then write: a crash never loses the original
	for i := range man.Files {
		f := &man.Files[i]
		d := w.docs[f.Path]
		if d == nil || f.Backup != "" || !f.Existed {
			continue
		}
		f.Backup = sum([]byte(f.Path))[:12] + "-" + filepath.Base(f.Path)
		if err := edit.WriteAtomic(filepath.Join(e.dir(a.ID), "backup", f.Backup), d.orig); err != nil {
			return nil, err
		}
	}
	for _, c := range out {
		f := man.file(c.Path)
		if f.Wrote != "" && f.Wrote != sum(c.Before) {
			f.Drift = true
		}
		f.Wrote = sum(c.After)
	}
	man.Files = slices.DeleteFunc(man.Files, func(f FileRecord) bool { return f.Wrote == "" })
	if err := saveManifest(e, man); err != nil {
		return nil, err
	}
	for _, c := range out {
		if err := edit.WriteAtomic(c.Path, c.After); err != nil {
			return out, err
		}
	}
	return out, nil
}

// Restore undoes Paddock's wiring of agent a. A file untouched since
// Paddock wrote it gets its original bytes back; one changed since gets
// only Paddock's keys put back, unless force.
func Restore(e Env, a *Agent, force, dry bool) ([]Change, error) {
	man, err := LoadManifest(e, a.ID)
	if err != nil {
		return nil, err
	}
	if man == nil {
		return nil, fmt.Errorf("%s is not wired by Paddock", a.Name)
	}
	var out []Change
	for _, f := range man.Files {
		cur, err := edit.Read(f.Path)
		if err != nil {
			return nil, err
		}
		c := Change{Path: f.Path, Before: cur}
		switch {
		case sum(cur) == f.Wrote && !f.Drift || force:
			if f.Existed {
				if c.After, err = os.ReadFile(filepath.Join(e.dir(a.ID), "backup", f.Backup)); err != nil {
					return nil, err
				}
			}
			c.Note = "original restored"
		default:
			if c.After, err = revertKeys(f, cur); err != nil {
				return nil, fmt.Errorf("%s: %w", f.Path, err)
			}
			c.Note = "changed since Paddock wrote it: only Paddock's keys put back"
		}
		out = append(out, c)
	}
	if dry {
		return out, nil
	}
	for _, c := range out {
		if c.After == nil {
			if err := os.Remove(c.Path); err != nil && !errors.Is(err, os.ErrNotExist) {
				return out, err
			}
			continue
		}
		if err := edit.WriteAtomic(c.Path, c.After); err != nil {
			return out, err
		}
	}
	return out, os.RemoveAll(e.dir(a.ID))
}

// What putting a wiring back would do (0.0.23, docs/PLAN-0.0.23.md A5):
// Paddock undoes a wiring by itself only when that is UndoSafe; in any
// other state it leaves the files alone, and the person decides (the
// Agent programs page's 恢复, agentd's setup "restore").
const (
	// UndoSafe: Paddock's record is complete (every file it changed, with
	// a copy of each one that was there before) and every file is still
	// exactly what Paddock last wrote: putting it back gives the originals.
	UndoSafe = "safe"
	// UndoChanged: a file changed since Paddock wrote it; putting it back
	// would put back only Paddock's keys.
	UndoChanged = "changed"
	// UndoIncomplete: the record is missing a file's copy or what Paddock
	// wrote, or a file can't be read: Paddock can't tell what is its own.
	UndoIncomplete = "incomplete"
)

// UndoStateOf says whether Paddock's wiring of a can be put back safely:
// "" when Paddock has no record of wiring it, else UndoSafe, UndoChanged
// or UndoIncomplete. Nothing is written.
func UndoStateOf(e Env, a *Agent) string {
	man, err := LoadManifest(e, a.ID)
	if err != nil {
		return UndoIncomplete
	}
	if man == nil {
		return ""
	}
	if man.Agent != a.ID && !slices.Contains(Cap(a.ID).Aliases, man.Agent) || len(man.Files) == 0 {
		return UndoIncomplete
	}
	changed := false
	for _, f := range man.Files {
		if f.Path == "" || f.Wrote == "" || f.Existed && f.Backup == "" {
			return UndoIncomplete
		}
		if f.Existed {
			if _, err := os.Stat(filepath.Join(e.dir(a.ID), "backup", f.Backup)); err != nil {
				return UndoIncomplete
			}
		}
		cur, err := edit.Read(f.Path)
		if err != nil {
			return UndoIncomplete
		}
		if f.Drift || sum(cur) != f.Wrote {
			changed = true
		}
	}
	if changed {
		return UndoChanged
	}
	return UndoSafe
}

// RestoreIfSafe puts Paddock's wiring of a back only when that is safe
// (UndoSafe): the files get their original bytes. In any other state
// nothing is written; the state says why.
func RestoreIfSafe(e Env, a *Agent, dry bool) ([]Change, string, error) {
	st := UndoStateOf(e, a)
	if st != UndoSafe {
		return nil, st, nil
	}
	ch, err := Restore(e, a, false, dry)
	return ch, st, err
}

// revertKeys puts each recorded key back in cur; nil means the file was
// Paddock's alone and is empty again, so it goes.
func revertKeys(f FileRecord, cur []byte) ([]byte, error) {
	if cur == nil {
		return nil, nil
	}
	d, err := edit.Open(f.Format, cur)
	if err != nil {
		return nil, err
	}
	for i := len(f.Keys) - 1; i >= 0; i-- {
		k := f.Keys[i]
		if !k.Existed {
			err = d.Delete(k.Path...)
		} else if k.Raw != "" || f.Format != edit.TOML {
			err = d.Set(edit.Raw(k.Raw), k.Path...)
		}
		if err != nil {
			return nil, err
		}
	}
	out := d.Bytes()
	if t := strings.TrimSpace(string(out)); !f.Existed && (t == "" || t == "{}") {
		return nil, nil
	}
	return out, nil
}

// Status is an agent as `paddock agents` shows it.
type Status struct {
	Agent    *Agent
	Detected Detection
	State    State
	Wired    *Manifest // Paddock's record, nil when not wired by Paddock
}

// StatusOf reads one agent's install and wiring; base is the gateway's URL.
func StatusOf(e Env, a *Agent, base string) Status {
	s := Status{Agent: a, Detected: Detect(e, a)}
	if a.state != nil {
		s.State = a.state(e, base)
	}
	s.Wired, _ = LoadManifest(e, a.ID)
	return s
}

// Wireable reports whether Paddock can point a's own config at the gateway.
func (a *Agent) Wireable() bool { return a.wire != nil }
