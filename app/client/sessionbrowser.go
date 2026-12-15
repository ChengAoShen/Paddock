package client

import (
	"context"
	"net/http"
)

// A conversation's browser (Agent.Browser): its tools are added when its
// agent first uses it, or by the person's hand.
const (
	BrowserReady = "ready"
	BrowserOn    = "on"
)

// AttachBrowser is POST /v1/sessions/{id}/browser.
func (a *Agentd) AttachBrowser(ctx context.Context, id string) error {
	return a.do(ctx, http.MethodPost, "/v1/sessions/"+id+"/browser", struct{}{}, nil)
}

func (l *Live) AttachBrowser(ctx context.Context, id string) error {
	if err := l.agentd.AttachBrowser(ctx, id); err != nil {
		return err
	}
	l.wake()
	return nil
}
