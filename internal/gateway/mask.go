package gateway

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"path/filepath"
	"sync"

	"paddock/internal/config"
	"paddock/internal/masking"
	"paddock/internal/translate"
)

// Privacy masking (Settings › Privacy › Mask secrets, off by default, as in Magpie): the
// secrets in what goes to a vendor become placeholders, and the vendor's
// answer has them put back (restoreSink), so the agent and the tools it
// runs have the real values and the vendor never does. A request with
// nothing to mask goes and comes back untouched (the raw relay); one with
// something masked is answered through the translator, which restores.

// masker is the masker when masking is on, made (its key read, or written
// the first time) on first use; nil when off.
func (g *Gateway) masker() *masking.Masker {
	if !g.maskOn.Load() {
		return nil
	}
	if m := g.maskM.Load(); m != nil {
		return m
	}
	g.maskMu.Lock()
	defer g.maskMu.Unlock()
	if m := g.maskM.Load(); m != nil {
		return m
	}
	key, err := masking.LoadKey(filepath.Join(config.Home(), "mask.key"))
	if err != nil {
		g.log.Warn("masking key not kept: placeholders change when the gateway restarts", "err", err)
	}
	m := masking.New(key, g.maskOpts)
	g.maskM.Store(m)
	return m
}

// putMask turns masking on or off (PUT /paddock/settings {"mask": bool}),
// kept in gateway.json's "mask" with its other choices.
func (g *Gateway) putMask(w http.ResponseWriter, on bool) {
	mc := config.Mask{Enabled: on, Emails: g.maskOpts.Emails, Words: g.maskOpts.Words}
	if p := SettingsPath(); p != "" {
		if err := setJSONKey(p, "mask", mc); err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
	}
	g.maskOn.Store(on)
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]bool{"mask": on})
}

// mask masks body for the vendor when masking is on, noting what it
// masked for session; m is nil when nothing was masked (nothing to put back).
// When masking is on and cannot read the body, err says so: the request is
// held back, never sent as written (as Magpie does).
func (g *Gateway) mask(body []byte, session string) (out []byte, m *masking.Masker, err error) {
	mm := g.masker()
	if mm == nil {
		return body, nil, nil
	}
	mb, _, phs, err := mm.Mask(body)
	if err != nil {
		return nil, nil, fmt.Errorf("privacy masking could not read the request, so it was not sent: %w", err)
	}
	if len(phs) == 0 {
		return body, nil, nil
	}
	g.masked.add(session, phs)
	return mb, mm, nil
}

// maskedSessions are the placeholders each session's requests had, for
// the conversation's "N masked" (the same secret every turn counts once).
type maskedSessions struct {
	mu    sync.Mutex
	by    map[string]map[string]struct{}
	order []string
}

const maskedSessionsMax = 500

func (s *maskedSessions) add(session string, phs []string) {
	if session == "" {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.by == nil {
		s.by = map[string]map[string]struct{}{}
	}
	set := s.by[session]
	if set == nil {
		set = map[string]struct{}{}
		s.by[session] = set
		s.order = append(s.order, session)
		if len(s.order) > maskedSessionsMax {
			delete(s.by, s.order[0])
			s.order = s.order[1:]
		}
	}
	for _, ph := range phs {
		set[ph] = struct{}{}
	}
}

// count is how many secrets session's requests had masked.
func (s *maskedSessions) count(session string) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.by[session])
}

// restoreBody writes an Anthropic answer passed through (the agent's own
// sign-in) with the masked values put back: a stream event by event, a
// whole answer as JSON text. It returns the usage the answer reported.
func restoreBody(w http.ResponseWriter, resp *http.Response, m *masking.Masker, sse bool) translate.Usage {
	var u translate.Usage
	if !sse {
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<20))
		b = []byte(m.Restore(string(b), true))
		_, _ = w.Write(b)
		var v struct {
			Usage translate.Usage `json:"usage"`
		}
		if json.Unmarshal(bytes.TrimSpace(b), &v) == nil {
			u = v.Usage
		}
		return u
	}
	out := translate.NewSSEWriter(w)
	sink := &restoreSink{next: usageSink{next: translate.AnthropicSink{W: out}, u: &u}, st: m.NewStream(), kinds: map[int]string{}}
	_ = translate.DecodeAnthropicStream(resp.Body, sink)
	return u
}

// usageSink notes the usage events report on their way.
type usageSink struct {
	next translate.Sink
	u    *translate.Usage
}

func (s usageSink) Event(e translate.StreamEvent) error {
	if e.Message != nil {
		mergeUsage(s.u, e.Message.Usage)
	}
	if e.Usage != nil {
		mergeUsage(s.u, *e.Usage)
	}
	return s.next.Event(e)
}

// restoreSink puts masked values back into the vendor's answer as it
// streams. It sits between the upstream decoder and the hold sink, so the
// agent's stream and the accumulated whole response both see the real
// values. A placeholder split across deltas is held until whole; what is
// held when a block closes goes out just before its stop.
type restoreSink struct {
	next  translate.Sink
	st    *masking.Stream
	kinds map[int]string // block index -> delta type
}

func (s *restoreSink) Event(e translate.StreamEvent) error {
	switch e.Type {
	case "content_block_delta":
		if e.Delta == nil {
			break
		}
		d := *e.Delta
		switch d.Type {
		case "text_delta", "thinking_delta", "input_json_delta":
			s.kinds[e.Index] = d.Type
		}
		switch d.Type {
		case "text_delta":
			d.Text = s.st.Delta(e.Index, d.Text, false)
			if d.Text == "" {
				return nil
			}
		case "thinking_delta":
			d.Thinking = s.st.Delta(e.Index, d.Thinking, false)
			if d.Thinking == "" {
				return nil
			}
		case "input_json_delta":
			d.PartialJSON = s.st.Delta(e.Index, d.PartialJSON, true)
			if d.PartialJSON == "" {
				return nil
			}
		}
		e.Delta = &d
	case "content_block_stop":
		if typ, ok := s.kinds[e.Index]; ok {
			delete(s.kinds, e.Index)
			if rest := s.st.Flush(e.Index, typ == "input_json_delta"); rest != "" {
				d := translate.Delta{Type: typ}
				switch typ {
				case "text_delta":
					d.Text = rest
				case "thinking_delta":
					d.Thinking = rest
				case "input_json_delta":
					d.PartialJSON = rest
				}
				if err := s.next.Event(translate.StreamEvent{Type: "content_block_delta", Index: e.Index, Delta: &d}); err != nil {
					return err
				}
			}
		}
	}
	return s.next.Event(e)
}
