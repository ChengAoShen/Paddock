package client

import (
	"context"
	"net/http"
	"strings"
	"time"
)

// Side questions ("btw"): a question about a session's running work that
// does not go into its conversation. The Hub answers it in the session's
// side thread (internal/team side.go): a read-only session of the same
// agent that has the main conversation as context, is in no list and
// notifies nothing. Its conversation is items like a session's.

// SideThread is a session's side thread.
type SideThread struct {
	// SessionID is the side thread's own session (its events are its
	// conversation); Parent the session it is about.
	SessionID string `json:"session_id"`
	Parent    string `json:"parent"`
	Status    Status `json:"status"`
	Busy      bool   `json:"busy"` // an answer is being written
	Questions int    `json:"questions"`
	// Truncated: the main conversation was longer than the side thread is
	// given; it started with its latest part.
	Truncated bool      `json:"truncated,omitempty"`
	Items     []Item    `json:"items"`
	Updated   time.Time `json:"updated"`
}

// SideOps are the side questions of sources that have them.
type SideOps interface {
	// AskSide asks the session's side thread (starting it when there is
	// none) and returns the side thread's session id. The session's own
	// conversation is not touched.
	AskSide(ctx context.Context, sessionID string, in PromptInput) (string, error)
	// Side is the session's side thread; nil when it has none.
	Side(ctx context.Context, sessionID string) (*SideThread, error)
	// EndSide ends the side thread (Clear).
	EndSide(ctx context.Context, sessionID string) error
	// ContinueSide makes the side thread a conversation of its own: a fork
	// of the session with the side conversation too. It returns the new
	// session's id; the side thread ends.
	ContinueSide(ctx context.Context, sessionID string) (string, error)
}

// agentdSide is GET /v1/sessions/{id}/side.
type agentdSide struct {
	Session   string    `json:"session"`
	Parent    string    `json:"parent"`
	Status    string    `json:"status"`
	Questions int       `json:"questions"`
	Truncated bool      `json:"truncated,omitempty"`
	Updated   time.Time `json:"updated"`
}

// noSide: the Hub says the session has no side thread (or is too old to
// have any).
func noSide(err error) bool {
	return err != nil && (strings.Contains(err.Error(), "no side thread") || strings.Contains(err.Error(), "404"))
}

func (l *Live) AskSide(ctx context.Context, id string, in PromptInput) (string, error) {
	body := map[string]any{"text": in.Text, "files": in.Paths}
	var imgs []AgentdImage
	for _, im := range in.Images {
		imgs = append(imgs, AgentdImage{Data: im.Data, MimeType: im.Mime})
	}
	if len(imgs) > 0 {
		body["images"] = imgs
	}
	var st agentdSide
	if err := l.agentd.do(ctx, http.MethodPost, "/v1/sessions/"+id+"/side", body, &st); err != nil {
		if strings.Contains(err.Error(), "405") || strings.Contains(err.Error(), "404 Not Found") {
			return "", ErrOldHub
		}
		return "", err
	}
	l.conv(st.Session) // follow it from now
	l.notify(Change{Kind: "session", SessionID: st.Session})
	return st.Session, nil
}

func (l *Live) Side(ctx context.Context, id string) (*SideThread, error) {
	var st agentdSide
	if err := l.agentd.do(ctx, http.MethodGet, "/v1/sessions/"+id+"/side", nil, &st); err != nil {
		if noSide(err) {
			return nil, nil
		}
		return nil, err
	}
	out := &SideThread{SessionID: st.Session, Parent: id, Status: mapStatus(st.Status), Questions: st.Questions, Truncated: st.Truncated, Updated: st.Updated}
	c := l.conv(st.Session)
	// A thread that was asked something has items: wait a moment for the
	// first of them, so that an answer read just as its events come in is
	// not shown as an empty thread until the next change.
	for i := 0; ; i++ {
		l.mu.Lock()
		out.Items = c.window()
		out.Busy = c.busy || out.Status == StatusRunning || out.Status == StatusWaiting
		l.mu.Unlock()
		if len(out.Items) > 0 || st.Questions == 0 || i == 20 {
			return out, nil
		}
		select {
		case <-ctx.Done():
			return out, nil
		case <-time.After(100 * time.Millisecond):
		}
	}
}

func (l *Live) EndSide(ctx context.Context, id string) error {
	return l.agentd.do(ctx, http.MethodDelete, "/v1/sessions/"+id+"/side", nil, nil)
}

func (l *Live) ContinueSide(ctx context.Context, id string) (string, error) {
	var r OpResult
	err := l.agentd.do(ctx, http.MethodPost, "/v1/sessions/"+id+"/side/continue", struct{}{}, &r)
	l.notify(Change{Kind: "workspace"})
	l.wake()
	return r.Session, err
}

var _ SideOps = (*Live)(nil)
