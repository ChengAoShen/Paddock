package agentd

import (
	"errors"
	"fmt"

	"paddock/internal/worktree"
)

func (m *Manager) repoDir(id string) (string, error) {
	meta, err := m.Session(id)
	if err != nil {
		return "", err
	}
	if !worktree.IsRepo(meta.Dir) {
		return "", fmt.Errorf("%s is not a git repository; no checkpoints", meta.Dir)
	}
	return meta.Dir, nil
}

// Checkpoints lists a session's checkpoints (one before each turn that
// changed something).
func (m *Manager) Checkpoints(id string) ([]worktree.Checkpoint, error) {
	if r := m.remote(id); r != nil {
		return r.Checkpoints(id)
	}
	dir, err := m.repoDir(id)
	if err != nil {
		return nil, err
	}
	return worktree.Checkpoints(dir, id)
}

// Diff is the patch from checkpoint n to the working tree now.
func (m *Manager) Diff(id string, n int) (string, error) {
	if r := m.remote(id); r != nil {
		return r.Diff(id, n)
	}
	dir, err := m.repoDir(id)
	if err != nil {
		return "", err
	}
	return worktree.Diff(dir, id, n)
}

// PreviewRestore describes what restoring checkpoint n would change.
func (m *Manager) PreviewRestore(id string, n int) (worktree.RewindPreview, error) {
	if r := m.remote(id); r != nil {
		return r.PreviewRestore(id, n)
	}
	dir, err := m.repoDir(id)
	if err != nil {
		return worktree.RewindPreview{}, err
	}
	return worktree.PreviewRestore(dir, id, n)
}

// Restore puts the working tree back to checkpoint n. Not while a turn
// is running.
func (m *Manager) Restore(id string, n int) (worktree.Checkpoint, error) {
	if r := m.remote(id); r != nil {
		return r.Restore(id, n)
	}
	dir, err := m.repoDir(id)
	if err != nil {
		return worktree.Checkpoint{}, err
	}
	s := m.get(id)
	if s != nil {
		if st := s.Meta().Status; st == StatusRunning || st == StatusWaiting {
			return worktree.Checkpoint{}, errors.New("a turn is running; cancel it first")
		}
	}
	backup, err := worktree.Restore(dir, id, n)
	if err != nil {
		return backup, err
	}
	if s != nil {
		s.publish(EventCheckpoint, map[string]any{"restored": n, "backup": backup})
	}
	return backup, nil
}
