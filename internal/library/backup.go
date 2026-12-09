package library

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"time"

	"paddock/internal/agentcfg"
	"paddock/internal/agentcfg/edit"
)

// A sync changes the programs' own files (their MCP config, their
// instructions file). Before it changes one, the file as it was is copied
// to <Paddock>/backups/library/<time>/, and manifest.json there says which
// file each copy is of: the same safety a wiring has (agentcfg's backups
// and manifest), so a sync, a removal included, can be undone by hand.
// The newest keepBackups folders are kept.

const keepBackups = 20

// BackupEntry is one file a sync changed.
type BackupEntry struct {
	Agent   string `json:"agent"`
	Path    string `json:"path"`           // the program's file
	Existed bool   `json:"existed"`        // false: the sync created it
	Copy    string `json:"copy,omitempty"` // the copy, in the backup folder
}

type backup struct {
	root, dir string
	entries   []BackupEntry
	seen      map[string]bool
}

func backupRoot(e agentcfg.Env) string { return filepath.Join(e.Paddock, "backups", "library") }

func newBackup(e agentcfg.Env) *backup {
	return &backup{root: backupRoot(e), dir: filepath.Join(backupRoot(e), time.Now().UTC().Format("20060102-150405.000")), seen: map[string]bool{}}
}

// keep copies path's content as it is now (orig; nil when it does not
// exist) before the sync changes it, once per sync.
func (b *backup) keep(agent, path string, orig []byte) error {
	if b == nil || b.seen[path] {
		return nil
	}
	b.seen[path] = true
	en := BackupEntry{Agent: agent, Path: path, Existed: orig != nil}
	if orig != nil {
		if err := os.MkdirAll(b.dir, 0o700); err != nil {
			return err
		}
		en.Copy = fmt.Sprintf("%02d-%s-%s", len(b.entries)+1, agent, filepath.Base(path))
		if err := os.WriteFile(filepath.Join(b.dir, en.Copy), orig, 0o600); err != nil {
			return err
		}
	}
	b.entries = append(b.entries, en)
	return nil
}

// finish writes the manifest and drops the oldest backups.
func (b *backup) finish() error {
	if b == nil || len(b.entries) == 0 {
		return nil
	}
	if err := os.MkdirAll(b.dir, 0o700); err != nil {
		return err
	}
	j, _ := json.MarshalIndent(b.entries, "", "  ")
	if err := edit.WriteAtomic(filepath.Join(b.dir, "manifest.json"), append(j, '\n')); err != nil {
		return err
	}
	ents, err := os.ReadDir(b.root)
	if err != nil {
		return err
	}
	var names []string
	for _, e := range ents {
		if e.IsDir() {
			names = append(names, e.Name())
		}
	}
	sort.Strings(names)
	for len(names) > keepBackups {
		_ = os.RemoveAll(filepath.Join(b.root, names[0]))
		names = names[1:]
	}
	return nil
}

// used is the backup folder when the sync changed anything.
func (b *backup) used() string {
	if b == nil || len(b.entries) == 0 {
		return ""
	}
	return b.dir
}
