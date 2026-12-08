package client

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"
)

// HubStep is how one step of setting a machine up as the Hub goes
// (internal/nodes.HubStep): upload | start | pair, running | done |
// failed.
type HubStep struct {
	Step   string `json:"step"`
	State  string `json:"state"`
	Detail string `json:"detail,omitempty"`
	Error  string `json:"error,omitempty"`
}

// HubMade is what MakeHub made: a pairing link of the new Hub for this
// device, and whether its services start again after it restarts.
type HubMade struct {
	Link       string `json:"link"`
	Platform   string `json:"platform"`
	Persistent bool   `json:"persistent"`
}

// HubMaker sets a machine reached over SSH up as a Hub: this Hub puts
// Paddock there, starts the Hub's services there and asks it for a
// pairing link (POST /v1/nodes/make-hub). Pairing with it, and switching
// to it, are the device's own. An unknown host key returns
// *UnknownHostError and a refused login *PasswordError, as AddNode.
type HubMaker interface {
	MakeHub(ctx context.Context, host, trust, password, name string, step func(HubStep)) (*HubMade, error)
}

var (
	_ HubMaker = (*Live)(nil)
	_ HubMaker = (*Mock)(nil)
)

func (l *Live) MakeHub(ctx context.Context, host, trust, password, name string, step func(HubStep)) (*HubMade, error) {
	if step == nil {
		step = func(HubStep) {}
	}
	b, _ := json.Marshal(map[string]string{"host": host, "trust": trust, "password": password, "name": name})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, l.agentd.url("/v1/nodes/make-hub"), bytes.NewReader(b))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	res, err := httpClient(l.agentd.HTTP).Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	sc := bufio.NewScanner(res.Body)
	sc.Buffer(make([]byte, 64<<10), 1<<20)
	if res.StatusCode >= 300 {
		var body []byte
		for sc.Scan() {
			body = append(body, sc.Bytes()...)
		}
		switch res.StatusCode {
		case http.StatusUnauthorized:
			var pe PasswordError
			if json.Unmarshal(body, &pe) == nil && pe.Message != "" {
				return nil, &pe
			}
		case http.StatusConflict:
			var uh UnknownHostError
			if json.Unmarshal(body, &uh) == nil && uh.Fingerprint != "" {
				return nil, &uh
			}
		case http.StatusNotFound, http.StatusMethodNotAllowed:
			return nil, ErrOldHub
		}
		var e struct {
			Error string `json:"error"`
		}
		if json.Unmarshal(body, &e) == nil && e.Error != "" {
			return nil, errors.New(e.Error)
		}
		return nil, fmt.Errorf("agentd: %s", res.Status)
	}
	for sc.Scan() {
		var last struct {
			Done  bool   `json:"done"`
			Error string `json:"error"`
			HubMade
		}
		if json.Unmarshal(sc.Bytes(), &last) != nil {
			continue
		}
		if !last.Done {
			var s HubStep
			if json.Unmarshal(sc.Bytes(), &s) == nil && s.Step != "" {
				step(s)
			}
			continue
		}
		if last.Error != "" {
			return nil, errors.New(last.Error)
		}
		return &last.HubMade, nil
	}
	if err := sc.Err(); err != nil {
		return nil, err
	}
	return nil, errors.New("agentd: the setup ended without a result")
}

// MakeHub in the sample walks through the steps; a host whose name has
// "fail-<step>" in it (fail-upload, fail-start, fail-pair) fails there.
func (m *Mock) MakeHub(ctx context.Context, host, trust, password, name string, step func(HubStep)) (*HubMade, error) {
	if step == nil {
		step = func(HubStep) {}
	}
	pause := func() error {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(30 * time.Millisecond):
			return nil
		}
	}
	for _, s := range []string{"upload", "start", "pair"} {
		step(HubStep{Step: s, State: "running"})
		if err := pause(); err != nil {
			return nil, err
		}
		if strings.Contains(host, "fail-"+s) {
			msg := map[string]string{"upload": "upload Paddock: mkdir: Permission denied",
				"start": "the Hub did not start on linux/amd64 (port 3537): listen :3537: address already in use",
				"pair":  "paddock pair gave no pairing link"}[s]
			step(HubStep{Step: s, State: "failed", Error: msg})
			return nil, errors.New(msg)
		}
		step(HubStep{Step: s, State: "done"})
	}
	return &HubMade{Link: "paddock://pair?o=SAMPLE-" + strings.ReplaceAll(host, "@", "-"), Platform: "linux/amd64"}, nil
}
