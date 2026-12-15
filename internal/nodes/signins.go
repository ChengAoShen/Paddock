package nodes

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"paddock/internal/agentd"
	"paddock/internal/netproxy"
	"paddock/internal/signinimport"
)

// ImportError is a refusal of ImportSignIn, with the HTTP status to
// answer it with.
type ImportError struct {
	Code int
	Msg  string
}

func (e *ImportError) Error() string { return e.Msg }

// ImportSignIn adds a node's agent sign-in to the Hub's pool: the node
// hands over that one sign-in's files (POST /v1/signins/export on its
// agentd, over the nodes link), and the Hub's gateway keeps them as a
// sign-in home of its own (POST /paddock/accounts/import), with the
// device that asked (the X-Paddock-Device headers in hdr) for its log.
// The files go from the node to the gateway only. It returns the
// gateway's answer.
func (h *Hub) ImportSignIn(ctx context.Context, name, kind, key string, hdr http.Header) (json.RawMessage, error) {
	if agentd.IsLocalNode(name) {
		return nil, &ImportError{http.StatusBadRequest, "the Hub's own sign-ins are its pool's already"}
	}
	n := h.node(name)
	if n == nil {
		return nil, &ImportError{http.StatusNotFound, "no machine " + name}
	}
	r, err := h.API(name)
	if err != nil {
		return nil, &ImportError{http.StatusConflict, err.Error()}
	}
	machine := n.status().Label
	if machine == "" {
		machine = name
	}
	var b signinimport.Bundle
	if err := r.Do(ctx, http.MethodPost, "/v1/signins/export", map[string]string{"kind": kind, "key": key}, &b); err != nil {
		if strings.Contains(err.Error(), "404 Not Found") {
			return nil, &ImportError{http.StatusConflict, fmt.Sprintf("Update Paddock on %s to add its sign-ins to the pool", machine)}
		}
		return nil, &ImportError{http.StatusBadRequest, strings.TrimPrefix(err.Error(), "agentd: ")}
	}
	if b.Kind != kind || b.Key != key {
		return nil, &ImportError{http.StatusBadGateway, machine + " sent another sign-in than the one asked for"}
	}
	body, _ := json.Marshal(struct {
		Machine string `json:"machine"`
		signinimport.Bundle
	}{machine, b})
	gw := strings.TrimRight(h.opts.Gateway, "/")
	if gw == "" {
		return nil, &ImportError{http.StatusServiceUnavailable, "the Hub's gateway is not known"}
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, gw+"/paddock/accounts/import", bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	for _, k := range []string{"X-Paddock-Device", "X-Paddock-Device-Name"} {
		if v := hdr.Get(k); v != "" {
			req.Header.Set(k, v)
		}
	}
	res, err := netproxy.Local.Do(req)
	if err != nil {
		return nil, &ImportError{http.StatusServiceUnavailable, "the Hub's gateway does not answer"}
	}
	defer res.Body.Close()
	out, _ := io.ReadAll(io.LimitReader(res.Body, 64<<10))
	if res.StatusCode != http.StatusOK {
		msg := strings.TrimSpace(string(out))
		if msg == "" {
			msg = "gateway: " + res.Status
		}
		return nil, &ImportError{res.StatusCode, msg}
	}
	if !json.Valid(out) {
		return nil, errors.New("the gateway's answer is not JSON")
	}
	return out, nil
}

// serveImportSignIn is POST /v1/nodes/{name}/signins/import {kind, key}.
func (h *Hub) serveImportSignIn(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Kind string `json:"kind"`
		Key  string `json:"key"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<16)).Decode(&req); err != nil || req.Kind == "" || req.Key == "" {
		writeJSON(w, nil, errors.New("want {kind, key}"))
		return
	}
	out, err := h.ImportSignIn(r.Context(), r.PathValue("name"), req.Kind, req.Key, r.Header)
	var ie *ImportError
	if errors.As(err, &ie) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(ie.Code)
		_ = json.NewEncoder(w).Encode(map[string]string{"error": ie.Msg})
		return
	}
	if err != nil {
		writeJSON(w, nil, err)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write(out)
}
