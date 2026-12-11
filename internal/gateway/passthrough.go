package gateway

import (
	"bytes"
	"encoding/json"
	"net/http"
	"strings"

	"paddock/internal/providers"
	"paddock/internal/translate"
)

// Claude sign-in passthrough.

// OwnSignIn is the account a passed-through request is logged under: the
// agent's own Claude sign-in (the user's login), not one of the pool's.
const OwnSignIn = "your own sign-in"

// passthrough relays an Anthropic request carrying the agent's own Claude
// credential to Anthropic, counting nothing against the pool: unchanged,
// but for privacy masking (its secrets go as placeholders and come back
// as they were). It returns the status Anthropic answered and the usage
// the answer reported.
func (g *Gateway) passthrough(w http.ResponseWriter, r *http.Request, raw []byte, session string) (int, translate.Usage) {
	var usage translate.Usage
	raw, m, err := g.mask(raw, session)
	if err != nil {
		writeError(w, providers.Anthropic, http.StatusServiceUnavailable, "api_error", err.Error())
		return http.StatusServiceUnavailable, usage
	}
	path := r.URL.Path
	if !strings.HasPrefix(path, "/v1/") {
		path = "/v1" + path
	}
	req, err := http.NewRequestWithContext(r.Context(), r.Method, g.AnthropicBase+path+queryOf(r), strings.NewReader(string(raw)))
	if err != nil {
		writeError(w, providers.Anthropic, 500, "api_error", err.Error())
		return 500, usage
	}
	for k, vs := range r.Header {
		switch strings.ToLower(k) {
		case "host", "content-length", "accept-encoding", "connection", "x-paddock-session", "x-paddock-agent":
			continue
		}
		req.Header[k] = vs
	}
	resp, err := providers.HTTPClient.Do(req)
	if err != nil {
		writeError(w, providers.Anthropic, 502, "api_error", err.Error())
		return 502, usage
	}
	defer resp.Body.Close()
	for k, vs := range resp.Header {
		switch strings.ToLower(k) {
		case "content-length", "content-encoding", "connection", "transfer-encoding":
			continue
		}
		w.Header()[k] = vs
	}
	sse := strings.HasPrefix(resp.Header.Get("Content-Type"), "text/event-stream")
	if m != nil && resp.StatusCode == http.StatusOK {
		w.Header().Del("Content-Length")
		if !sse {
			w.WriteHeader(resp.StatusCode)
		}
		return resp.StatusCode, restoreBody(w, resp, m, sse)
	}
	w.WriteHeader(resp.StatusCode)
	fl, _ := w.(http.Flusher)
	var held []byte // the part of the answer not yet read for usage
	buf := make([]byte, 32<<10)
	for {
		n, rerr := resp.Body.Read(buf)
		if n > 0 {
			if _, werr := w.Write(buf[:n]); werr != nil {
				return resp.StatusCode, usage
			}
			if fl != nil {
				fl.Flush()
			}
			if resp.StatusCode == http.StatusOK {
				held = append(held, buf[:n]...)
				if sse {
					held = peekSSEUsage(held, &usage)
				} else if len(held) > 4<<20 {
					held = nil // too big to be an answer worth reading
				}
			}
		}
		if rerr != nil {
			break
		}
	}
	if !sse && len(held) > 0 {
		var m struct {
			Usage translate.Usage `json:"usage"`
		}
		if json.Unmarshal(held, &m) == nil {
			usage = m.Usage
		}
	}
	return resp.StatusCode, usage
}

// peekSSEUsage reads the usage of the whole lines of an Anthropic stream
// in b into u, returning what is left of b (an unfinished line).
func peekSSEUsage(b []byte, u *translate.Usage) []byte {
	for {
		i := bytes.IndexByte(b, '\n')
		if i < 0 {
			return b
		}
		line := bytes.TrimSpace(b[:i])
		b = b[i+1:]
		if data, ok := bytes.CutPrefix(line, []byte("data:")); ok {
			if got, ok := translate.PeekUsage(string(providers.Anthropic), bytes.TrimSpace(data)); ok {
				mergeUsage(u, got)
			}
		}
	}
}

func queryOf(r *http.Request) string {
	if r.URL.RawQuery == "" {
		return ""
	}
	return "?" + r.URL.RawQuery
}

// countTokens passes Claude credentials through and estimates otherwise.
func (g *Gateway) countTokens(w http.ResponseWriter, r *http.Request) {
	raw, _ := readBody(r)
	var m translate.MsgRequest
	_ = json.Unmarshal(raw, &m)
	if len(g.Resolve(r.Context(), m.Model)) == 0 && hasAnthropicCredential(r) {
		_, _ = g.passthrough(w, r, raw, "")
		return
	}
	// About four characters a token is close enough for context meters.
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]int{"input_tokens": len(raw) / 4})
}
