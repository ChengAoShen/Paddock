package client

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"

	"paddock/internal/poolshare"
)

// One pool, on the Hub (internal/poolshare): the agent sign-ins found on
// the network's other machines that the pool does not have are offered,
// never added by themselves. A node's travel to the Hub over the nodes
// link (POST /v1/nodes/{name}/signins/import); this computer's, when it
// is joined to a Hub, over the app's device link (POST
// /paddock/accounts/import). Either needs full permission on the Hub.

// MachineSignIn is an agent sign-in found on a machine of the network.
type MachineSignIn struct {
	Machine string `json:"machine"`        // the machine's name, as shown
	Node    string `json:"node,omitempty"` // the Hub's id of the machine; "" for this computer
	Kind    string `json:"kind"`           // codex | claude | copilot
	Account string `json:"account"`
	Plan    string `json:"plan,omitempty"`
	Key     string `json:"key"` // who, hashed: Account.Key of the same account
	// Copy: its sign-in can be copied to the Hub; otherwise it is signed
	// in to on the Hub.
	Copy bool `json:"copy,omitempty"`
}

// ID names the sign-in on its machine (for what the person chose about
// it): kind, account and machine.
func (s MachineSignIn) ID() string { return s.Kind + "/" + s.Key + "@" + s.Node + "/" + s.Machine }

// PoolOffers are the sign-ins on the network's machines that the pool
// does not have, each account once.
func (w *Workspace) PoolOffers() []MachineSignIn {
	if w == nil {
		return nil
	}
	pooled := map[string]bool{}
	for _, a := range w.Accounts {
		if a.Key != "" {
			pooled[a.Kind+"/"+a.Key] = true
		}
	}
	seen := map[string]bool{}
	var out []MachineSignIn
	for _, s := range w.SignIns {
		k := s.Kind + "/" + s.Key
		if s.Key == "" || pooled[k] || seen[k] {
			continue
		}
		seen[k] = true
		out = append(out, s)
	}
	return out
}

// PoolImport is what adding a sign-in made of it.
type PoolImport struct {
	Account string `json:"account"`
	Added   bool   `json:"added"`
	// Restart: the Hub must restart Paddock to use it (no subscription of
	// its kind ran there yet).
	Restart bool `json:"restart"`
}

// PoolImporter adds a sign-in of another machine to the Hub's pool.
type PoolImporter interface {
	ImportSignIn(ctx context.Context, s MachineSignIn) (*PoolImport, error)
}

// LocalSignIns is this computer's sign-ins, for a desktop joined to a Hub
// (the app sets it; poolshare.Recent and poolshare.Export).
type LocalSignIns struct {
	Name   string // this computer's name
	Find   func() []poolshare.Found
	Export func(kind, key string) (*poolshare.Bundle, error)
}

var _ PoolImporter = (*Live)(nil)

// machineSignIns are the sign-ins of the Hub's other machines, and this
// computer's when it is joined to a Hub.
func (l *Live) machineSignIns(nodes []NodeStatus) []MachineSignIn {
	var out []MachineSignIn
	if l.local != nil && l.local.Find != nil && l.kind == "hub" {
		for _, f := range l.local.Find() {
			out = append(out, MachineSignIn{Machine: l.local.Name, Kind: f.Kind, Account: f.Account, Plan: f.Plan, Key: f.Key, Copy: f.Copy})
		}
	}
	for _, n := range nodes {
		if n.Kind == "hub" || n.Info == nil {
			continue
		}
		shown := nonEmpty(n.Label, n.Name)
		for _, f := range n.Info.SignIns {
			out = append(out, MachineSignIn{Machine: shown, Node: n.Name, Kind: f.Kind, Account: f.Account, Plan: f.Plan, Key: f.Key, Copy: f.Copy})
		}
	}
	return out
}

func (l *Live) ImportSignIn(ctx context.Context, s MachineSignIn) (*PoolImport, error) {
	if !s.Copy {
		return nil, errors.New("this sign-in is signed in to on the Hub, not copied")
	}
	var out PoolImport
	if s.Node != "" {
		err := l.agentd.doNew(ctx, http.MethodPost, "/v1/nodes/"+url.PathEscape(s.Node)+"/signins/import",
			map[string]string{"kind": s.Kind, "key": s.Key}, &out)
		if err == nil {
			l.notify(Change{Kind: "workspace"})
		}
		return &out, err
	}
	if l.local == nil || l.local.Export == nil {
		return nil, errors.New("this computer's sign-ins cannot be read here")
	}
	b, err := l.local.Export(s.Kind, s.Key)
	if err != nil {
		return nil, err
	}
	body, _ := json.Marshal(struct {
		Machine string `json:"machine"`
		poolshare.Bundle
	}{s.Machine, *b})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(l.gateway.Base, "/")+"/paddock/accounts/import", strings.NewReader(string(body)))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	res, err := httpClient(l.gateway.HTTP).Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	ans, _ := io.ReadAll(io.LimitReader(res.Body, 64<<10))
	if res.StatusCode != http.StatusOK {
		return nil, &gatewayError{strings.TrimSpace(string(ans))}
	}
	l.notify(Change{Kind: "workspace"})
	return &out, json.Unmarshal(ans, &out)
}
