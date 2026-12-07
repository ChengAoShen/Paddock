package convimport

import (
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"paddock/internal/store"
)

// BundleFormat names Paddock's JSON export.
const BundleFormat = "paddock.conversations"

// BundleVersion is the export's version; readers take this one and older.
const BundleVersion = 1

// Bundle is Paddock's lossless JSON export: one conversation, or a tree
// of them (Root first, parents before children), each with every message
// of its tree, branches included.
type Bundle struct {
	Format        string               `json:"format"`
	Version       int                  `json:"version"`
	Exported      time.Time            `json:"exported"`
	Root          string               `json:"root"`
	Masked        bool                 `json:"masked"`
	Conversations []BundleConversation `json:"conversations"`
}

// BundleConversation is one conversation of a bundle.
type BundleConversation struct {
	Session     store.Session   `json:"session"`
	Project     string          `json:"project,omitempty"`
	ProjectName string          `json:"project_name,omitempty"`
	ProjectRepo string          `json:"project_repo,omitempty"`
	Archived    bool            `json:"archived,omitempty"`
	Imported    string          `json:"imported,omitempty"`
	SourceID    string          `json:"source_id,omitempty"`
	Head        string          `json:"head,omitempty"`
	Messages    []store.Message `json:"messages"`
	Usage       *store.Usage    `json:"usage,omitempty"`
}

// ReadBundle reads a Paddock export. Message ids are renamed (the same
// way every time) so a bundle can be imported next to the conversations
// it was exported from.
func ReadBundle(data []byte) ([]Conversation, error) {
	var b Bundle
	if err := json.Unmarshal(data, &b); err != nil {
		return nil, fmt.Errorf("not a Paddock export: %w", err)
	}
	if b.Format != BundleFormat {
		return nil, errors.New("not a Paddock export (format)")
	}
	if b.Version > BundleVersion {
		return nil, fmt.Errorf("export version %d is newer than this Paddock reads (%d)", b.Version, BundleVersion)
	}
	var out []Conversation
	for _, bc := range b.Conversations {
		x := bc.Session
		if x.ID == "" {
			return nil, errors.New("export has a conversation without an id")
		}
		ids := map[string]string{}
		for _, m := range bc.Messages {
			ids[m.ID] = MessageID(Paddock, x.ID, m.ID)
		}
		msgs := make([]store.Message, 0, len(bc.Messages))
		for _, m := range bc.Messages {
			m.ID, m.Parent = ids[m.ID], ids[m.Parent]
			m.Session = ""
			msgs = append(msgs, m)
		}
		c := Conversation{Source: Paddock, ExternalID: x.ID, Agent: x.Agent, Dir: x.Dir, Branch: x.Branch, Title: x.Title,
			Model: x.Model, Created: x.Created, Updated: x.Updated, Messages: msgs, Head: ids[bc.Head], Parent: x.Parent}
		sess := x
		c.Session = &sess
		c.finish()
		if !x.Updated.IsZero() {
			c.Updated = x.Updated
		}
		out = append(out, c)
	}
	if len(out) == 0 {
		return nil, errors.New("export has no conversations")
	}
	return out, nil
}
