package agentd

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
)

// Prompt sends a user message: it runs now, or, while a turn runs, is
// delivered as req.Delivery says (queued by default). Pasted images are
// stored as attachments first.
func (m *Manager) Prompt(ctx context.Context, id string, req PromptRequest) error {
	_, err := m.PromptAck(ctx, id, req)
	return err
}

// PromptAck is Prompt, saying what became of the prompt: sent (nothing
// is ahead of it) or queued (it waits for the running turn, the prompts
// before it, or a hold). An error is a refusal: nothing was taken. A
// prompt with the ID of one already taken is not taken again (a client
// retrying a send whose answer it did not get): its ack says duplicate.
func (m *Manager) PromptAck(ctx context.Context, id string, req PromptRequest) (PromptAck, error) {
	if req.ID != "" && !validID(req.ID) {
		return PromptAck{}, fmt.Errorf("bad prompt id %q", req.ID)
	}
	if err := m.refusedClosed(id); err != nil {
		return PromptAck{}, err
	}
	if r := m.remote(id); r != nil {
		if err := r.Prompt(ctx, id, req); err != nil {
			return PromptAck{}, err
		}
		return PromptAck{OK: true, ID: req.ID}, nil
	}
	s, err := m.mustLive(id)
	if err != nil {
		return PromptAck{}, err
	}
	if req.ID == "" {
		req.ID = newID() // the answer still names it
	} else if s.tookPrompt(req.ID) {
		return PromptAck{OK: true, ID: req.ID, State: PromptDuplicate}, nil
	}
	if err := m.prompt(ctx, s, req); err != nil {
		s.forgetPrompt(req.ID)
		return PromptAck{}, err
	}
	return PromptAck{OK: true, ID: req.ID, State: s.promptState(req.ID)}, nil
}

func (m *Manager) prompt(ctx context.Context, s *Session, req PromptRequest) error {
	id := s.Meta().ID
	var err error
	if g, ok := goalCommand(req.Text); ok && len(req.Images)+len(req.Files)+len(req.Uploads) == 0 {
		return m.Goal(ctx, id, g) // "/goal …" typed is the goal, whoever runs it
	}
	if hp := m.promptHook.Load(); hp != nil {
		req.Text = (*hp)(id, req.Text)
	}
	rec := PromptRecord{Text: req.Text, Files: req.Files, Origin: req.Origin}
	if req.ID != "" {
		rec.ID, rec.Queued = req.ID, time.Now().UTC() // the client's: its event and queue entry carry it
	}
	for _, u := range req.Uploads {
		rel, err := saveUpload(s.Meta().Dir, u)
		if err != nil {
			return fmt.Errorf("file %s: %w", u.Name, err)
		}
		rec.Files = append(rec.Files, rel)
	}
	if rec.Images, err = m.attachImages(req.Images); err != nil {
		return err
	}
	if strings.TrimSpace(rec.Text) == "" && len(rec.Images) == 0 && len(rec.Files) == 0 {
		return errors.New("empty prompt")
	}
	if req.IfIdle {
		return s.enqueueIfIdle(rec)
	}
	return s.deliver(rec, req.Delivery)
}

// attachImages stores a prompt's images (or finds them by hash) as its
// attachments.
func (m *Manager) attachImages(imgs []ImageInput) ([]Attachment, error) {
	var out []Attachment
	for _, img := range imgs {
		var a Attachment
		var err error
		if img.Hash != "" {
			a, _, err = m.att.Get(img.Hash)
		} else {
			var data []byte
			data, err = base64.StdEncoding.DecodeString(img.Data)
			if err == nil {
				a, err = m.att.Save(data, img.MimeType)
			}
		}
		if err != nil {
			return nil, fmt.Errorf("image: %w", err)
		}
		if !strings.HasPrefix(a.Mime, "image/") {
			return nil, fmt.Errorf("attachment %s is %s, not an image", a.Hash, a.Mime)
		}
		a.Path = "" // not shown to clients
		out = append(out, a)
	}
	return out, nil
}

// Cancel stops the session's current turn and drops queued prompts: for
// one who gives the turn up with all that was to follow (a workflow, the
// CLI). StopTurn keeps them.
func (m *Manager) Cancel(ctx context.Context, id string) error {
	if r := m.remote(id); r != nil {
		return r.Cancel(ctx, id)
	}
	if m.dropKeptWait(id) {
		return nil
	}
	s, err := m.mustLive(id)
	if err != nil {
		return err
	}
	return s.cancel(cancelDrop)
}

// StopTurn stops the session's current turn and keeps the queued prompts,
// paused: they run after ResumeQueue or behind the next prompt sent (the
// user's Stop).
func (m *Manager) StopTurn(ctx context.Context, id string) error {
	if r := m.remote(id); r != nil {
		return r.SessionDo(ctx, id, "POST", "cancel", CancelRequest{KeepQueue: true})
	}
	if m.dropKeptWait(id) {
		return nil
	}
	s, err := m.mustLive(id)
	if err != nil {
		return err
	}
	return s.cancel(cancelPause)
}

// CancelRequest is POST /v1/sessions/{id}/cancel's body; an empty one is
// Cancel, KeepQueue is StopTurn.
type CancelRequest struct {
	KeepQueue bool `json:"keep_queue,omitempty"`
}

// SendQueued sends a waiting prompt now: DeliverSteer hands it to the
// running turn, DeliverInterrupt stops that turn and runs it next, and an
// empty delivery steers when the agent can and interrupts otherwise.
func (m *Manager) SendQueued(ctx context.Context, id, qid, delivery string) error {
	if r := m.remote(id); r != nil {
		return r.SessionDo(ctx, id, "POST", "queue/"+qid+"/send", QueueSendRequest{Delivery: delivery})
	}
	if m.hasKept(id) {
		// kept by a start that failed: it goes with the next one, first
		if _, err := m.editKept(id, func(q []PromptRecord) ([]PromptRecord, error) { return moveKept(q, qid, 0) }); err != nil {
			return err
		}
		_, err := m.Resume(ctx, id)
		return err
	}
	s, err := m.mustLive(id)
	if err != nil {
		return err
	}
	return s.sendQueued(qid, delivery)
}

// QueueSendRequest is POST /v1/sessions/{id}/queue/{qid}/send's body.
type QueueSendRequest struct {
	Delivery string `json:"delivery,omitempty"`
}

// MoveQueued moves a waiting prompt to position to of the queue (0 runs
// next).
func (m *Manager) MoveQueued(ctx context.Context, id, qid string, to int) error {
	if r := m.remote(id); r != nil {
		return r.SessionDo(ctx, id, "POST", "queue/"+qid+"/move", QueueMoveRequest{To: to})
	}
	if ok, err := m.editKept(id, func(q []PromptRecord) ([]PromptRecord, error) { return moveKept(q, qid, to) }); ok {
		return err
	}
	s, err := m.mustLive(id)
	if err != nil {
		return err
	}
	return s.moveQueued(qid, to)
}

// QueueMoveRequest is POST /v1/sessions/{id}/queue/{qid}/move's body.
type QueueMoveRequest struct {
	To int `json:"to"`
}

// ResumeQueue lets a queue that a StopTurn paused go on.
func (m *Manager) ResumeQueue(ctx context.Context, id string) error {
	if r := m.remote(id); r != nil {
		return r.SessionDo(ctx, id, "POST", "queue/resume", struct{}{})
	}
	if m.hasKept(id) {
		_, err := m.Resume(ctx, id)
		return err
	}
	s, err := m.mustLive(id)
	if err != nil {
		return err
	}
	s.resumeQueue()
	return nil
}

// Unqueue takes one waiting prompt back; the running turn goes on.
func (m *Manager) Unqueue(ctx context.Context, id, qid string) error {
	if r := m.remote(id); r != nil {
		return r.Unqueue(ctx, id, qid)
	}
	if ok, err := m.editKept(id, func(q []PromptRecord) ([]PromptRecord, error) {
		i := keptIndex(q, qid)
		if i < 0 {
			return nil, fmt.Errorf("no queued prompt %s", qid)
		}
		return slices.Delete(q, i, i+1), nil
	}); ok {
		return err
	}
	s, err := m.mustLive(id)
	if err != nil {
		return err
	}
	return s.unqueue(qid)
}

// SetPromptHook sets a function that may rewrite the text of a prompt to a
// local session just before it is delivered.
func (m *Manager) SetPromptHook(f func(id, text string) string) { m.promptHook.Store(&f) }
