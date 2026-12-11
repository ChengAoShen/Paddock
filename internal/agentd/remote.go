package agentd

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"paddock/internal/netproxy"
)

// Remote talks to an agentd over its API.
type Remote struct {
	Base string // e.g. http://127.0.0.1:3536
	HTTP *http.Client
}

// NewRemote makes a client for the agentd at addr (host:port).
func NewRemote(addr string) *Remote {
	return &Remote{Base: "http://" + addr, HTTP: &http.Client{Transport: netproxy.Local.Transport}} // a node on the local network: never through a proxy
}

// Ping reports whether an agentd answers.
func (r *Remote) Ping(ctx context.Context) bool {
	ctx, cancel := context.WithTimeout(ctx, 500*time.Millisecond)
	defer cancel()
	var list []Agent
	return r.do(ctx, "GET", "/v1/agents", nil, &list) == nil
}

// Do calls the API: body (if any) is sent as JSON and the reply decoded
// into out (if any).
func (r *Remote) Do(ctx context.Context, method, path string, body, out any) error {
	return r.do(ctx, method, path, body, out)
}

func (r *Remote) do(ctx context.Context, method, path string, body, out any) error {
	var rd io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return err
		}
		rd = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, r.Base+path, rd)
	if err != nil {
		return err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	res, err := r.HTTP.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode >= 300 {
		var e struct {
			Error string `json:"error"`
		}
		b, _ := io.ReadAll(io.LimitReader(res.Body, 1<<20))
		if json.Unmarshal(b, &e) == nil && e.Error != "" {
			if res.StatusCode == http.StatusNotFound && strings.HasSuffix(strings.SplitN(path, "?", 2)[0], "/rewind/preview") {
				return notFound(fmt.Errorf("agentd: %s", e.Error))
			}
			if res.StatusCode == http.StatusConflict && e.Error == ErrNotIdle.Error() {
				return ErrNotIdle
			}
			return fmt.Errorf("agentd: %s", e.Error)
		}
		return fmt.Errorf("agentd: %s: %s", res.Status, strings.TrimSpace(string(b)))
	}
	if out != nil {
		return json.NewDecoder(res.Body).Decode(out)
	}
	return nil
}

func (r *Remote) Create(ctx context.Context, req CreateRequest) (Meta, error) {
	var m Meta
	err := r.do(ctx, "POST", "/v1/sessions", req, &m)
	return m, err
}

func (r *Remote) Sessions(ctx context.Context) ([]Meta, error) {
	var list []Meta
	err := r.do(ctx, "GET", "/v1/sessions", nil, &list)
	return list, err
}

func (r *Remote) Prompt(ctx context.Context, id string, req PromptRequest) error {
	return r.do(ctx, "POST", "/v1/sessions/"+id+"/prompt", req, nil)
}

func (r *Remote) Answer(ctx context.Context, approvalID, decision string) error {
	return r.do(ctx, "POST", "/v1/approvals/"+approvalID, map[string]string{"decision": decision}, nil)
}

func (r *Remote) Cancel(ctx context.Context, id string) error {
	return r.do(ctx, "POST", "/v1/sessions/"+id+"/cancel", struct{}{}, nil)
}

// StopTurn cancels the turn and keeps the queued prompts, paused.
func (r *Remote) StopTurn(ctx context.Context, id string) error {
	return r.do(ctx, "POST", "/v1/sessions/"+id+"/cancel", CancelRequest{KeepQueue: true}, nil)
}

func (r *Remote) SendQueued(ctx context.Context, id, qid, delivery string) error {
	return r.do(ctx, "POST", "/v1/sessions/"+id+"/queue/"+qid+"/send", QueueSendRequest{Delivery: delivery}, nil)
}

func (r *Remote) MoveQueued(ctx context.Context, id, qid string, to int) error {
	return r.do(ctx, "POST", "/v1/sessions/"+id+"/queue/"+qid+"/move", QueueMoveRequest{To: to}, nil)
}

func (r *Remote) ResumeQueue(ctx context.Context, id string) error {
	return r.do(ctx, "POST", "/v1/sessions/"+id+"/queue/resume", struct{}{}, nil)
}

func (r *Remote) Unqueue(ctx context.Context, id, qid string) error {
	return r.do(ctx, "DELETE", "/v1/sessions/"+id+"/queue/"+qid, nil, nil)
}

func (r *Remote) Stop(ctx context.Context, id string) error {
	return r.do(ctx, "POST", "/v1/sessions/"+id+"/stop", struct{}{}, nil)
}

// Events reads the SSE stream; the channel closes when the stream ends.
func (r *Remote) Events(ctx context.Context, id string, since int64) (<-chan Event, error) {
	req, err := http.NewRequestWithContext(ctx, "GET", fmt.Sprintf("%s/v1/sessions/%s/events?since=%d", r.Base, id, since), nil)
	if err != nil {
		return nil, err
	}
	res, err := r.HTTP.Do(req)
	if err != nil {
		return nil, err
	}
	if res.StatusCode != http.StatusOK {
		b, _ := io.ReadAll(io.LimitReader(res.Body, 1<<16))
		res.Body.Close()
		return nil, fmt.Errorf("agentd: %s: %s", res.Status, strings.TrimSpace(string(b)))
	}
	out := make(chan Event)
	go func() {
		defer close(out)
		defer res.Body.Close()
		br := bufio.NewReaderSize(res.Body, 1<<16)
		var data []byte
		for {
			line, err := br.ReadBytes('\n')
			line = bytes.TrimRight(line, "\r\n")
			switch {
			case bytes.HasPrefix(line, []byte("data:")):
				data = append(data, bytes.TrimSpace(line[5:])...)
			case len(line) == 0 && len(data) > 0:
				var e Event
				if json.Unmarshal(data, &e) == nil {
					select {
					case out <- e:
					case <-ctx.Done():
						return
					}
				}
				data = data[:0]
			}
			if err != nil {
				return
			}
		}
	}()
	return out, nil
}
