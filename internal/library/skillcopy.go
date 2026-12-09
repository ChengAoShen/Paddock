package library

import (
	"fmt"
	"os"
	"path/filepath"

	"paddock/internal/agentcfg"
)

// On Windows a skill is a copy in each program's skills folder (links need
// privileges there), and a program that holds a file of it open makes a
// removal fail halfway: a half-deleted copy, its mark gone, was then taken
// for the person's own skill. So a copy is made whole beside the folder
// first and swapped in by renaming, and an old one is moved out by
// renaming before it is deleted: what cannot be moved stays as it was,
// and the error says so.

// copyMark marks a skill folder as Paddock's copy.
const copyMark = ".paddock-library"

// rename is os.Rename (a test makes it fail as a held file does).
var rename = os.Rename

// stageOf is where copies are made and old ones put before deleting: a
// folder beside the skills folder of dst (the same disk, so renames work;
// not in it, where a program would take what is there for skills).
func stageOf(dst string) string {
	return filepath.Join(filepath.Dir(filepath.Dir(dst)), ".paddock-swap")
}

// placeCopy puts a fresh copy of src at dst, marked as Paddock's.
func placeCopy(src, dst string) error {
	stage := stageOf(dst)
	_ = os.RemoveAll(stage) // what an earlier swap could not delete
	if err := os.MkdirAll(stage, 0o755); err != nil {
		return err
	}
	tmp, err := os.MkdirTemp(stage, filepath.Base(dst)+"-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp) // there only when the swap failed
	fresh := filepath.Join(tmp, "new")
	if err := os.CopyFS(fresh, os.DirFS(src)); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(fresh, copyMark), nil, 0o644); err != nil {
		return err
	}
	old := filepath.Join(tmp, "old")
	_, err = os.Lstat(dst)
	had := err == nil
	if had {
		if err := rename(dst, old); err != nil {
			return inUse(err)
		}
	}
	if err := rename(fresh, dst); err != nil {
		if had {
			_ = rename(old, dst)
		}
		return err
	}
	return nil
}

// unplace takes Paddock's copy (or link) at dst away.
func unplace(e agentcfg.Env, dst string) error {
	if e.GOOS != "windows" {
		return os.RemoveAll(dst)
	}
	stage := stageOf(dst)
	if err := os.MkdirAll(stage, 0o755); err != nil {
		return err
	}
	tmp, err := os.MkdirTemp(stage, filepath.Base(dst)+"-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)
	if err := rename(dst, filepath.Join(tmp, "old")); err != nil {
		return inUse(err)
	}
	return nil
}

func inUse(err error) error {
	return fmt.Errorf("a program has a file of it open, so it was left as it was; close that program and sync again (%w)", err)
}
