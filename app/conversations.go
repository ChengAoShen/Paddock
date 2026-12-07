package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"

	"github.com/egoist/mygo"

	"paddock/app/client"
)

// Conversations as independent records (CONCEPTS.md §5.4): the history
// page, split / move / attach on the agent forest, export, import from
// the agents' own histories, archive and delete. The mock source has them
// all; agentd's endpoints are coming (docs/PLAN.md), so until then a live
// source lists what its workspace holds (no full-text search, no archived
// records) and the operations say they are not supported.

func (p *Paddock) convs() (client.Conversations, bool) {
	c, ok := p.source().(client.Conversations)
	return c, ok
}

// ListConversations lists every conversation across projects and agents
// matching the filter and the full-text query, newest first.
func (p *Paddock) ListConversations(ctx context.Context, f client.ConvFilter, query string) ([]client.ConversationRow, error) {
	if c, ok := p.convs(); ok {
		return c.List(ctx, f, query)
	}
	w, err := p.source().Workspace(ctx)
	if err != nil {
		return nil, err
	}
	return client.RowsFromWorkspace(w, f, query), nil
}

// SearchesMessages reports whether ListConversations searches message
// text (else only names and titles).
func (p *Paddock) SearchesMessages() bool {
	_, ok := p.convs()
	return ok
}

// SplitConversation cuts a node and its branch out into an independent
// tree, in projectID ("" keeps its project).
func (p *Paddock) SplitConversation(ctx context.Context, id, projectID string) error {
	if c, ok := p.convs(); ok {
		return c.Split(ctx, id, projectID)
	}
	return client.ErrUnsupported
}

// MoveConversation moves a conversation or a tree to another project.
func (p *Paddock) MoveConversation(ctx context.Context, id, projectID string) error {
	if c, ok := p.convs(); ok {
		return c.Move(ctx, id, projectID)
	}
	return client.ErrUnsupported
}

// AttachConversation hangs a conversation (and its branch) under another
// node.
func (p *Paddock) AttachConversation(ctx context.Context, id, parentID string) error {
	if c, ok := p.convs(); ok {
		return c.Attach(ctx, id, parentID)
	}
	return client.ErrUnsupported
}

// ExportConversation renders a conversation, or it with its branch, as
// markdown or json, or makes a share link ("link").
func (p *Paddock) ExportConversation(ctx context.Context, id, format string, tree bool) (*client.ExportResult, error) {
	if c, ok := p.convs(); ok {
		return c.Export(ctx, id, format, tree)
	}
	return nil, client.ErrUnsupported
}

// SaveExport exports a conversation to a file the person chooses (the save
// dialog on desktops, the system's picker on phones). It returns where it
// went, or "" when canceled.
func (p *Paddock) SaveExport(ctx context.Context, id, format string, tree bool) (string, error) {
	r, err := p.ExportConversation(ctx, id, format, tree)
	if err != nil {
		return "", err
	}
	if r.Link != "" || r.Text == "" {
		return "", errors.New("nothing to save: this export is a link")
	}
	dir, err := os.MkdirTemp("", "paddock-export-")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(dir)
	name := filepath.Base(strings.ReplaceAll(r.Name, string(filepath.Separator), "-"))
	tmp := filepath.Join(dir, name)
	if err := os.WriteFile(tmp, []byte(r.Text), 0o644); err != nil {
		return "", err
	}
	return mygo.Dialog.SaveCopy(tmp, name)
}

// ImportableConversations lists the conversations in the agents' own
// local histories (~/.claude/projects, ~/.codex/sessions…) that can be
// imported.
func (p *Paddock) ImportableConversations(ctx context.Context) ([]client.ImportCandidate, error) {
	if c, ok := p.convs(); ok {
		return c.Importable(ctx)
	}
	return nil, client.ErrUnsupported
}

// ImportConversations imports them as independent conversations and
// returns their session ids.
func (p *Paddock) ImportConversations(ctx context.Context, ids []string) ([]string, error) {
	if c, ok := p.convs(); ok {
		return c.Import(ctx, ids)
	}
	return nil, client.ErrUnsupported
}

// ArchiveConversation takes a conversation and its branch off the board
// (still searchable); archived false restores them.
func (p *Paddock) ArchiveConversation(ctx context.Context, id string, archived bool) error {
	if c, ok := p.convs(); ok {
		return c.Archive(ctx, id, archived)
	}
	return client.ErrUnsupported
}

// DeleteConversation deletes a conversation and its branch, with their
// attachments, deliverables and checkpoint references.
func (p *Paddock) DeleteConversation(ctx context.Context, id string) error {
	if c, ok := p.convs(); ok {
		return c.Delete(ctx, id)
	}
	return client.ErrUnsupported
}

// RenameAgent sets an agent's role name, as the user (CONCEPTS.md §3):
// names are otherwise stable. agentd's PATCH on the agent comes with the
// backend (docs/PLAN.md); until then a live source cannot rename.
func (p *Paddock) RenameAgent(ctx context.Context, id, name string) error {
	if r, ok := p.source().(client.Renamer); ok {
		return r.Rename(ctx, id, name)
	}
	return client.ErrUnsupported
}
