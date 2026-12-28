package agentd

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"time"
)

// What the person wrote to a conversation whose agent never came up. A
// start that failed took the messages waiting for it along: one sent from
// a phone, to a Mac with a system prompt on its screen, was gone without a
// word. They are kept beside the session (kept.json) and shown as its
// queue, paused; the next start takes them up, before what is sent then.

const keptFile = "kept.json" // []PromptRecord

func (s *Store) kept(id string) []PromptRecord {
	var out []PromptRecord
	if b, err := os.ReadFile(filepath.Join(s.Dir(id), keptFile)); err == nil {
		_ = json.Unmarshal(b, &out)
	}
	return out
}

func (s *Store) setKept(id string, q []PromptRecord) error {
	path := filepath.Join(s.Dir(id), keptFile)
	if len(q) == 0 {
		if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
			return err
		}
		return nil
	}
	b, err := json.Marshal(q)
	if err != nil {
		return err
	}
	return writeAtomic(path, b)
}

// keepPromptsLocked keeps the person's waiting messages of a session that
// ends without having started. Paddock's own notes are not kept: what they
// tell is asked anew. The caller (shutdown) holds s.mu.
func (s *Session) keepPromptsLocked() {
	if s.ready || s.meta.Status != StatusError && s.meta.Status != StatusExited {
		return
	}
	q := slices.DeleteFunc(slices.Clone(s.queue), func(p PromptRecord) bool { return p.Origin != "" || paddockNote(p) })
	if len(q) == 0 {
		return
	}
	if err := s.m.store.setKept(s.meta.ID, q); err != nil {
		s.m.log.Warn("messages of a failed start not kept", "session", s.meta.ID, "err", err)
		return
	}
	s.queue, s.paused = q, true
	s.publishQueueLocked()
}

// takeKept gives a session about to start the messages kept for it.
func (s *Session) takeKept() {
	s.queue = s.m.store.kept(s.meta.ID)
	for _, p := range s.queue {
		s.took = append(s.took, p.ID) // a client sending one again is told it is there
	}
}

// editKept changes the messages kept for a session that does not run; false
// when it runs, or keeps none.
func (m *Manager) editKept(id string, edit func(q []PromptRecord) ([]PromptRecord, error)) (bool, error) {
	if m.get(id) != nil || !validID(id) {
		return false, nil
	}
	m.keptMu.Lock()
	defer m.keptMu.Unlock()
	q := m.store.kept(id)
	if len(q) == 0 {
		return false, nil
	}
	q, err := edit(q)
	if err != nil {
		return true, err
	}
	if err := m.store.setKept(id, q); err != nil {
		return true, err
	}
	s := Session{queue: q}
	raw, _ := json.Marshal(struct {
		Queue  []QueuedPrompt `json:"queue"`
		Paused bool           `json:"paused,omitempty"`
	}{s.queuedLocked(), len(q) > 0})
	last, err := m.store.LastSeq(id)
	if err != nil {
		return true, err
	}
	return true, m.store.Append(id, Event{Seq: last + 1, Time: time.Now().UTC(), Session: id, Kind: EventQueue, Data: raw})
}

func keptIndex(q []PromptRecord, qid string) int {
	return slices.IndexFunc(q, func(p PromptRecord) bool { return p.ID == qid })
}

// moveKept moves kept message qid to place to.
func moveKept(q []PromptRecord, qid string, to int) ([]PromptRecord, error) {
	i := keptIndex(q, qid)
	if i < 0 {
		return nil, fmt.Errorf("no queued prompt %s", qid)
	}
	p := q[i]
	q = slices.Delete(q, i, i+1)
	return slices.Insert(q, max(0, min(to, len(q))), p), nil
}

func (m *Manager) hasKept(id string) bool {
	return m.get(id) == nil && validID(id) && len(m.store.kept(id)) > 0
}

// slowStart is how long a start may take before the conversation says what
// may hold it: on a Mac a system prompt ("Paddock would like to access
// files on a removable volume") stops the program until it is answered on
// that Mac's screen, which a person far away never sees.
var slowStart = 15 * time.Second

// macPrompts: this system stops a program with such prompts.
var macPrompts = runtime.GOOS == "darwin"

// NoteSlowStart is the notice's name.
const NoteSlowStart = "slow_start"

// watchStart tells of a start that takes long; the func ends the watch.
func (s *Session) watchStart() (done func()) {
	if !macPrompts {
		return func() {}
	}
	t := time.AfterFunc(slowStart, func() {
		s.mu.Lock()
		over := s.ready || s.stopped
		s.mu.Unlock()
		if !over {
			s.publish(EventNotice, map[string]string{"note": NoteSlowStart,
				"message": "Still starting. A system prompt may be waiting on the screen of the Mac this runs on: click Allow there, over Screen Sharing if you are away"})
		}
	})
	return func() { t.Stop() }
}
