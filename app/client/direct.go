package client

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// Direct conversations and their accounts (0.0.22). A conversation of
// Claude Code, Codex or Antigravity on its program's own models runs
// direct, on one account of the vendor; the gateway says which one a new
// conversation takes (GET /paddock/status "direct"), and a conversation
// that runs out moves to the next by itself.

// DirectAccount is one account of a vendor as a direct conversation sees it
// (internal/gateway.DirectAccount).
type DirectAccount struct {
	Provider string    `json:"provider"`
	ID       string    `json:"id"`
	Label    string    `json:"label"`
	Own      bool      `json:"own,omitempty"`
	Priority string    `json:"priority,omitempty"`
	Used     float64   `json:"used"`
	Reset    time.Time `json:"reset,omitzero"`
	Usable   bool      `json:"usable"`
	Until    time.Time `json:"until,omitzero"`
	Why      string    `json:"why,omitempty"`
	Reason   string    `json:"reason,omitempty"`
}

// Key is the account's "provider/account" id.
func (a DirectAccount) Key() string { return a.Provider + "/" + a.ID }

// DirectPick is a vendor's accounts in the order a new direct conversation
// takes them (internal/gateway.DirectPick): Next the one it takes ("" none
// can now; Until when the first is back); AutoSwitch: one that runs out
// moves to the next (the Quotas page's 用完自动换下一个).
type DirectPick struct {
	Kind       string          `json:"kind"`
	Strategy   string          `json:"strategy,omitempty"`
	Accounts   []DirectAccount `json:"accounts"`
	Next       string          `json:"next,omitempty"`
	Until      time.Time       `json:"until,omitzero"`
	AutoSwitch bool            `json:"auto_switch"`
}

// NextAccount is the account a new direct conversation of kind takes.
func (p DirectPick) NextAccount() (DirectAccount, bool) {
	for _, a := range p.Accounts {
		if a.Key() == p.Next {
			return a, true
		}
	}
	return DirectAccount{}, false
}

// DirectFor is w's pick of kind's accounts.
func DirectFor(w *Workspace, kind string) (DirectPick, bool) {
	if w == nil {
		return DirectPick{}, false
	}
	for _, d := range w.Direct {
		if d.Kind == kind {
			return d, true
		}
	}
	return DirectPick{}, false
}

// AccountChooser moves a direct conversation to another account of its
// vendor from its next turn on ("provider/account"), or back to the
// automatic choice ("auto").
type AccountChooser interface {
	SetSessionAccount(ctx context.Context, session, account string) error
}

// DirectSwitcher turns moving to the next account on or off for a
// vendor's direct conversations.
type DirectSwitcher interface {
	SetDirectSwitch(ctx context.Context, kind string, on bool) error
}

// SetSessionAccount implements AccountChooser.
func (l *Live) SetSessionAccount(ctx context.Context, session, account string) error {
	if err := l.agentd.do(ctx, "POST", "/v1/sessions/"+url.PathEscape(session)+"/account", map[string]string{"account": account}, nil); err != nil {
		return err
	}
	l.notify(Change{Kind: "workspace"})
	return nil
}

// SetDirectSwitch implements DirectSwitcher.
func (l *Live) SetDirectSwitch(ctx context.Context, kind string, on bool) error {
	b, _ := json.Marshal(map[string]bool{"on": on})
	req, err := http.NewRequestWithContext(ctx, http.MethodPut, strings.TrimRight(l.gateway.Base, "/")+"/paddock/direct/"+url.PathEscape(kind)+"/switch",
		strings.NewReader(string(b)))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	res, err := httpClient(l.gateway.HTTP).Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return &gatewayError{"gateway: " + res.Status}
	}
	l.notify(Change{Kind: "workspace"})
	return nil
}
