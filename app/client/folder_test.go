package client

import (
	"encoding/json"
	"time"

	"paddock/internal/convfold"
)

// folder feeds a conversation events, a second apart (the fold's own
// tests are in internal/convfold).
type folder struct {
	c   *conversation
	seq int64
}

func newFolder() *folder { return &folder{c: newConversation()} }

func (f *folder) event(kind string, data any) {
	f.seq++
	d, _ := json.Marshal(data)
	t := time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC).Add(time.Duration(f.seq) * time.Second)
	f.c.Apply(AgentdEvent{Seq: f.seq, Time: t, Kind: kind, Data: d}, func(h string) string { return "att:" + h })
}

func (f *folder) update(v map[string]any) { f.event("update", map[string]any{"update": v}) }

func (f *folder) view() convfold.View { return f.c.View() }
